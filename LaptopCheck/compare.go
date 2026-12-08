package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func parseLocalTime(s string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02T15:04:05", s, time.Local)
}

func daysSince(t time.Time) float64 { return time.Since(t).Hours() / 24 }

var tokenRe = regexp.MustCompile(`[a-zа-яіїєґ0-9]+(?:-[a-z0-9]+)*`)

func normalize(s string) string {
	s = strings.ToLower(s)
	for _, junk := range []string{"(r)", "(tm)", "®", "™"} {
		s = strings.ReplaceAll(s, junk, " ")
	}
	return s
}

// keyTokens — характерні частини назви з цифрами (i7-12700h, 5800h, 3060, rtx4060 тощо).
func keyTokens(s string) []string {
	var out []string
	for _, t := range tokenRe.FindAllString(normalize(s), -1) {
		if len(t) >= 3 && strings.ContainsAny(t, "0123456789") && !regexp.MustCompile(`^\d+(gb|гб|tb|тб|hz|гц|mhz|ghz)$`).MatchString(t) {
			out = append(out, t)
		}
	}
	return out
}

// matchesName: усі ключові токени заявленої назви присутні у фактичній.
func matchesName(declared, actual string) (bool, bool) {
	toks := keyTokens(declared)
	if len(toks) == 0 {
		return false, false // нема з чим порівнювати
	}
	a := strings.ReplaceAll(normalize(actual), " ", "")
	for _, t := range toks {
		if !strings.Contains(a, strings.ReplaceAll(t, " ", "")) {
			return false, true
		}
	}
	return true, true
}

var numRe = regexp.MustCompile(`\d+(?:[.,]\d+)?`)

func firstNumber(s string) (float64, bool) {
	m := numRe.FindString(s)
	if m == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(m, ",", "."), 64)
	return f, err == nil
}

var resRe = regexp.MustCompile(`(\d{3,4})\s*[xх×*]\s*(\d{3,4})`)
var hzRe = regexp.MustCompile(`(?i)(\d{2,3})\s*(hz|гц)`)

// compareDeclared порівнює фактичні дані з характеристиками з оголошення продавця.
func (z *analyzer) compareDeclared(d map[string]any) {
	dec := z.s.Declared
	if len(dec) == 0 {
		return
	}
	comp := obj(d["computer"])
	modelStr := strings.Join([]string{str(comp["manufacturer"]), str(comp["model"]), str(comp["productName"]), str(comp["family"]), str(comp["sku"])}, " ")
	check := func(field, title, declared, actual string) {
		if strings.TrimSpace(declared) == "" {
			return
		}
		ok, comparable := matchesName(declared, actual)
		switch {
		case !comparable:
			z.add("system", "info", "auto", title+": заявлено «"+declared+"»", "Фактично: "+actual+". Порівняйте вручну.")
		case ok:
			z.add("system", "ok", "auto", title+" відповідає оголошенню", "Заявлено: «"+declared+"», фактично: "+actual)
		default:
			z.add("system", "warn", "auto", title+" не відповідає оголошенню", "Заявлено: «"+declared+"», фактично: "+actual)
		}
	}
	check("model", "Модель", dec["model"], modelStr)
	var cpus []string
	for _, c := range arr(d["cpu"]) {
		cpus = append(cpus, str(obj(c)["name"]))
	}
	check("cpu", "Процесор", dec["cpu"], strings.Join(cpus, "; "))

	if g := strings.TrimSpace(dec["gpu"]); g != "" {
		var names []string
		maxVram := 0.0
		for _, x := range arr(d["gpu"]) {
			names = append(names, str(obj(x)["name"]))
			v := num(obj(x)["vram"])
			if v == 0 {
				v = num(obj(x)["adapterRAM"])
			}
			maxVram = math.Max(maxVram, v)
		}
		check("gpu", "Відеокарта", g, strings.Join(names, "; "))
		if m := regexp.MustCompile(`(?i)(\d+)\s*(gb|гб)`).FindStringSubmatch(g); m != nil && maxVram > 0 {
			want, _ := strconv.ParseFloat(m[1], 64)
			have := maxVram / (1 << 30)
			if math.Abs(have-want) > 0.6 {
				z.add("system", "warn", "auto", fmt.Sprintf("Відеопам'ять: заявлено %.0f ГБ, виявлено %.1f ГБ", want, have), "Значення з драйвера; для вбудованої графіки воно умовне.")
			}
		}
	}
	if r := strings.TrimSpace(dec["ram"]); r != "" {
		if want, ok := firstNumber(r); ok {
			have := 0.0
			for _, m := range arr(d["memory"]) {
				have += num(obj(m)["capacity"])
			}
			have /= 1 << 30
			if have == 0 {
				have = num(comp["totalPhysicalMemory"]) / (1 << 30)
			}
			if math.Abs(have-want) <= 0.6 {
				z.add("system", "ok", "auto", fmt.Sprintf("Оперативна пам'ять відповідає оголошенню (%.0f ГБ)", have), "")
			} else {
				z.add("system", "warn", "auto", fmt.Sprintf("Оперативна пам'ять: заявлено %s ГБ, встановлено %.0f ГБ", trimNum(want), have), "")
			}
		}
	}
	if s := strings.TrimSpace(dec["storage"]); s != "" {
		if want, ok := firstNumber(s); ok {
			if regexp.MustCompile(`(?i)tb|тб`).MatchString(s) {
				want *= 1000
			}
			var sizes []float64
			total := 0.0
			st := z.data("storage")
			for _, x := range arr(st["disks"]) {
				dk := obj(x)
				if boolv(dk["isLaunchDisk"]) || strings.EqualFold(str(dk["busType"]), "usb") {
					continue
				}
				g := num(dk["size"]) / 1e9
				sizes = append(sizes, g)
				total += g
			}
			if st == nil {
				z.add("system", "info", "auto", "Обсяг накопичувача: заявлено «"+s+"»", "Запустіть перевірку SSD/HDD, щоб порівняти.")
			} else {
				match := within(total, want, 0.08)
				for _, g := range sizes {
					match = match || within(g, want, 0.08)
				}
				if match {
					z.add("system", "ok", "auto", "Обсяг накопичувача відповідає оголошенню", fmt.Sprintf("Заявлено «%s», фактично ≈%.0f ГБ", s, total))
				} else {
					z.add("system", "warn", "auto", "Обсяг накопичувача не відповідає оголошенню", fmt.Sprintf("Заявлено «%s», фактично ≈%.0f ГБ", s, total))
				}
			}
		}
	}
	if s := strings.TrimSpace(dec["screen"]); s != "" {
		hRes, vRes, refresh := 0.0, 0.0, 0.0
		for _, x := range arr(d["gpu"]) {
			g := obj(x)
			if num(g["hRes"]) > hRes {
				hRes, vRes, refresh = num(g["hRes"]), num(g["vRes"]), math.Max(num(g["refresh"]), num(g["maxRefresh"]))
			}
		}
		if m := resRe.FindStringSubmatch(s); m != nil && hRes > 0 {
			w, _ := strconv.ParseFloat(m[1], 64)
			h, _ := strconv.ParseFloat(m[2], 64)
			if w == hRes && h == vRes {
				z.add("system", "ok", "auto", fmt.Sprintf("Роздільна здатність екрана відповідає оголошенню (%.0f×%.0f)", w, h), "")
			} else {
				z.add("system", "info", "auto", fmt.Sprintf("Поточна роздільна здатність %.0f×%.0f, заявлено %.0f×%.0f", hRes, vRes, w, h),
					"Windows може бути налаштована на неосновну роздільну здатність. Перевірте «Параметри → Дисплей»: рекомендоване значення відповідає матриці.")
			}
		}
		if m := hzRe.FindStringSubmatch(s); m != nil && refresh > 0 {
			want, _ := strconv.ParseFloat(m[1], 64)
			if refresh+1 < want {
				z.add("system", "info", "auto", fmt.Sprintf("Поточна частота оновлення %.0f Гц, заявлено %.0f Гц", refresh, want),
					"Частоту могли знизити для економії енергії. Перевірте «Параметри → Дисплей → Розширені параметри»: якщо максимальна частота нижча за заявлену — характеристики не відповідають.")
			} else {
				z.add("system", "ok", "auto", fmt.Sprintf("Частота оновлення екрана: %.0f Гц", refresh), "")
			}
		}
	}
}

func within(a, b, tol float64) bool { return b > 0 && math.Abs(a-b)/b <= tol }

func trimNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// KnownModel — відома конфігурація моделі з файлу known_models.json (необов'язковий).
type KnownModel struct {
	Match    string   `json:"match"`
	CPU      []string `json:"cpu"`
	GPU      []string `json:"gpu"`
	MaxRAMGB float64  `json:"maxRamGB"`
	Displays []string `json:"displays"`
	Note     string   `json:"note"`
}

func loadKnownModels(p *Paths) []KnownModel {
	for _, f := range []string{filepath.Join(p.Data, "known_models.json"), filepath.Join(p.ExeDir, "known_models.json")} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var list []KnownModel
		if json.Unmarshal(b, &list) == nil {
			return list
		}
	}
	return nil
}

func anyContains(list []string, actual string) bool {
	a := strings.ReplaceAll(normalize(actual), " ", "")
	for _, x := range list {
		if strings.Contains(a, strings.ReplaceAll(normalize(x), " ", "")) {
			return true
		}
	}
	return false
}

// compareKnown зіставляє фактичну конфігурацію з відомими конфігураціями моделі.
func (z *analyzer) compareKnown(d map[string]any) {
	if len(z.known) == 0 {
		return
	}
	comp := obj(d["computer"])
	modelStr := normalize(strings.Join([]string{str(comp["manufacturer"]), str(comp["model"]), str(comp["productName"]), str(comp["family"]), str(comp["sku"])}, " "))
	for _, k := range z.known {
		if k.Match == "" || !strings.Contains(modelStr, normalize(k.Match)) {
			continue
		}
		var cpus, gpus []string
		for _, c := range arr(d["cpu"]) {
			cpus = append(cpus, str(obj(c)["name"]))
		}
		for _, g := range arr(d["gpu"]) {
			gpus = append(gpus, str(obj(g)["name"]))
		}
		var bad []string
		if len(k.CPU) > 0 && !anyContains(k.CPU, strings.Join(cpus, " ")) {
			bad = append(bad, "процесор ("+strings.Join(cpus, ", ")+") не входить до відомих: "+strings.Join(k.CPU, ", "))
		}
		if len(k.GPU) > 0 && !anyContains(k.GPU, strings.Join(gpus, " ")) {
			bad = append(bad, "відеокарта ("+strings.Join(gpus, ", ")+") не входить до відомих: "+strings.Join(k.GPU, ", "))
		}
		if k.MaxRAMGB > 0 {
			total := 0.0
			for _, m := range arr(d["memory"]) {
				total += num(obj(m)["capacity"])
			}
			if total/(1<<30) > k.MaxRAMGB+0.5 {
				bad = append(bad, fmt.Sprintf("обсяг пам'яті %.0f ГБ перевищує відомий максимум %.0f ГБ", total/(1<<30), k.MaxRAMGB))
			}
		}
		if len(bad) > 0 {
			z.add("system", "warn", "auto", "Конфігурація відрізняється від відомих для моделі «"+k.Match+"»", strings.Join(bad, "; ")+". Можлива заміна компонентів — уточніть у продавця.")
		} else {
			z.add("system", "ok", "auto", "Конфігурація відповідає відомим для моделі «"+k.Match+"»", k.Note)
		}
		return
	}
}
