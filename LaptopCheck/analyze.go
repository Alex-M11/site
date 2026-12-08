package main

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// Finding — один висновок: модуль, серйозність, пояснення, джерело (авто / тест / ручна оцінка).
type Finding struct {
	Module string `json:"module"`
	Sev    string `json:"sev"` // ok | info | warn | crit
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Source string `json:"source"` // auto | test | manual
}

var sevRank = map[string]int{"ok": 0, "info": 1, "warn": 2, "crit": 3}

type analyzer struct {
	s     *Session
	known []KnownModel
	hist  []HistoryEntry
	out   []Finding
}

func (z *analyzer) add(module, sev, source, title, detail string) {
	z.out = append(z.out, Finding{Module: module, Sev: sev, Title: title, Detail: detail, Source: source})
}

func (z *analyzer) data(m string) map[string]any {
	raw, ok := z.s.Data[m]
	if !ok {
		return nil
	}
	var v map[string]any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return v
}

func (z *analyzer) test(name string) map[string]any {
	raw, ok := z.s.Tests[name]
	if !ok {
		return nil
	}
	var v map[string]any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return v
}

// Analyze перетворює зібрані дані та ручні позначки на список висновків.
func Analyze(s *Session, known []KnownModel, hist ...HistoryEntry) []Finding {
	z := &analyzer{s: s, known: known, hist: hist}
	z.system()
	z.stability()
	z.cpuTest()
	z.gpuTest()
	z.storage()
	z.battery()
	z.security()
	z.temps()
	z.peripherals()
	z.browserTests()
	z.extra()
	z.manual()
	sort.SliceStable(z.out, func(i, j int) bool { return sevRank[z.out[i].Sev] > sevRank[z.out[j].Sev] })
	if z.out == nil {
		return []Finding{}
	}
	return z.out
}

// ---------------------------------------------------------------- форматування

func gb(bytes float64) string {
	g := bytes / (1 << 30)
	if g >= 10 {
		return fmt.Sprintf("%.0f ГБ", g)
	}
	return fmt.Sprintf("%.1f ГБ", g)
}

func diskGB(bytes float64) string { // виробники дисків рахують десяткові ГБ
	g := bytes / 1e9
	if g >= 1000 {
		return fmt.Sprintf("%.1f ТБ", g/1000)
	}
	return fmt.Sprintf("%.0f ГБ", g)
}

func tb(bytes float64) string {
	if bytes >= 1e12 {
		return fmt.Sprintf("%.1f ТБ", bytes/1e12)
	}
	return fmt.Sprintf("%.0f ГБ", bytes/1e9)
}

func plural(n int, one, few, many string) string {
	n = int(math.Abs(float64(n)))
	if n%10 == 1 && n%100 != 11 {
		return one
	}
	if n%10 >= 2 && n%10 <= 4 && (n%100 < 10 || n%100 >= 20) {
		return few
	}
	return many
}

// ---------------------------------------------------------------- система

func (z *analyzer) system() {
	d := z.data("system")
	if d == nil {
		return
	}
	comp := obj(d["computer"])
	installed := 0.0
	mods := arr(d["memory"])
	for _, m := range mods {
		installed += num(obj(m)["capacity"])
	}
	visible := num(comp["totalPhysicalMemory"])
	if installed > 0 && visible > 0 {
		ratio := visible / installed
		switch {
		case ratio < 0.7:
			z.add("system", "warn", "auto", fmt.Sprintf("Windows бачить лише %s з %s оперативної пам'яті", gb(visible), gb(installed)),
				"Значна частина пам'яті недоступна системі. Можливі причини: великий резерв для вбудованої графіки, обмеження 32-бітної системи або несправний модуль.")
		case ratio < 0.9:
			z.add("system", "info", "auto", fmt.Sprintf("Доступно %s з %s оперативної пам'яті", gb(visible), gb(installed)),
				"Частина пам'яті зарезервована (зазвичай для вбудованої графіки). Для ноутбуків це типово.")
		}
	}
	for _, m := range mods {
		mm := obj(m)
		sp, cs := num(mm["speed"]), num(mm["configuredSpeed"])
		if sp > 0 && cs > 0 && cs < sp*0.9 {
			z.add("system", "info", "auto", fmt.Sprintf("Пам'ять працює на %.0f МГц замість заявлених модулем %.0f МГц", cs, sp),
				"Часто це обмеження процесора або платформи; на справність не вказує.")
			break
		}
	}
	for _, g := range arr(d["gpu"]) {
		gm := obj(g)
		name := str(gm["name"])
		if strings.Contains(strings.ToLower(name), "basic display") || strings.Contains(strings.ToLower(name), "базовий") {
			z.add("system", "warn", "auto", "Відеоадаптер працює без драйвера ("+name+")",
				"Без драйвера неможливо коректно перевірити відеокарту, а дискретна відеокарта може бути не видна. Уточніть у продавця.")
		} else if code := num(gm["errorCode"]); code != 0 {
			z.add("system", "warn", "auto", fmt.Sprintf("Відеоадаптер «%s» повідомляє про помилку (код %.0f)", name, code),
				"Код 43 часто означає апаратну несправність або вимкнений пристрій; 22 — пристрій вимкнено вручну.")
		}
	}
	if osm := obj(d["os"]); osm != nil {
		if inst := str(osm["installDate"]); inst != "" {
			if t, err := parseLocalTime(inst); err == nil && daysSince(t) < 7 {
				z.add("system", "info", "auto", "Windows встановлено нещодавно ("+t.Format("02.01.2006")+")",
					"Журнал збоїв і статистика роботи можуть бути неповними: історія попередньої системи не збереглася.")
			}
		}
	}
	z.compareDeclared(d)
	z.compareKnown(d)
}

// ---------------------------------------------------------------- стабільність (журнал Windows)

func (z *analyzer) stability() {
	if u := z.s.Unfinished; u != nil {
		names := map[string]string{"cpu": "CPU", "gpu": "GPU", "ram": "оперативної пам'яті", "disk": "поверхні диска", "battery": "розряду батареї"}
		var parts []string
		for _, p := range strings.Split(u.Test, "+") {
			if n := names[p]; n != "" {
				parts = append(parts, n)
			} else {
				parts = append(parts, p)
			}
		}
		name := strings.Join(parts, " + ")
		detail := "Тест почався " + u.Started.Format("02.01 15:04") + ". Якщо ви не закривали програму вручну — ноутбук міг раптово вимкнутися або перезавантажитися під навантаженням. Це серйозна ознака проблем з охолодженням або живленням."
		if u.Test == "battery" {
			detail = "Тест почався " + u.Started.Format("02.01 15:04") + ". Якщо ноутбук вимкнувся від батареї при помітному залишку заряду — батарея не тримає навантаження (зношені елементи) або несправний контролер живлення."
		}
		z.add("stability", "crit", "test", "Попередній тест ("+name+") не завершився: програма була перервана", detail)
	}
	e := z.data("events")
	if e == nil {
		return
	}
	period := "за 30 днів"
	cnt := func(k string) int { return int(num(obj(e[k])["count"])) }
	errs := func(k string) int { return int(num(obj(e[k])["errors"])) }
	issues := 0
	if n := cnt("kernelPower41"); n > 0 {
		issues++
		z.add("stability", "warn", "auto", fmt.Sprintf("%d %s %s (Kernel-Power 41)", n, plural(n, "неочікуване вимкнення", "неочікувані вимкнення", "неочікуваних вимкнень"), period),
			"Система вимикалася без коректного завершення роботи. Причиною може бути збій живлення, перегрів, зависання — або примусове вимкнення кнопкою. Розпитайте продавця.")
	}
	if n := cnt("bugcheck"); n > 0 {
		issues++
		sev := "warn"
		if n >= 3 {
			sev = "crit"
		}
		z.add("stability", sev, "auto", fmt.Sprintf("%d %s «синього екрана» (BSOD) %s", n, plural(n, "випадок", "випадки", "випадків"), period),
			"Критичні збої Windows. Повторювані BSOD часто пов'язані з пам'яттю, накопичувачем або драйверами.")
	}
	if n := errs("whea"); n > 0 {
		issues++
		z.add("stability", "crit", "auto", fmt.Sprintf("%d %s WHEA %s", n, plural(n, "фатальна апаратна помилка", "фатальні апаратні помилки", "фатальних апаратних помилок"), period),
			"Windows Hardware Error Architecture зафіксувала невиправні апаратні помилки (процесор, пам'ять, шина PCIe).")
	} else if n := cnt("whea"); n > 0 {
		issues++
		z.add("stability", "warn", "auto", fmt.Sprintf("%d %s WHEA %s", n, plural(n, "виправлена апаратна помилка", "виправлені апаратні помилки", "виправлених апаратних помилок"), period),
			"Апаратні помилки, які вдалося виправити (часто PCIe). Поодинокі випадки бувають і на справних пристроях, часті — привід для додаткової перевірки.")
	}
	if n := cnt("displayTdr"); n > 0 {
		issues++
		z.add("gpu", "warn", "auto", fmt.Sprintf("Драйвер відеокарти %d %s перезапускався %s", n, plural(n, "раз", "рази", "разів"), period),
			"Подія Display 4101: відеодрайвер перестав відповідати й був відновлений. Можлива нестабільність GPU або проблеми драйвера.")
	}
	if n := cnt("diskBadBlock"); n > 0 {
		issues++
		z.add("storage", "crit", "auto", fmt.Sprintf("Журнал: %d %s про пошкоджені блоки диска %s", n, plural(n, "запис", "записи", "записів"), period),
			"Подія disk 7 («bad block») — ознака фізичних пошкоджень накопичувача.")
	}
	if n := cnt("diskIo") + cnt("nvme"); n > 0 {
		issues++
		z.add("storage", "warn", "auto", fmt.Sprintf("Журнал: %d %s введення-виведення накопичувача %s", n, plural(n, "помилка", "помилки", "помилок"), period),
			"Події disk 51/153/154 або stornvme 11. Можуть свідчити про проблеми диска, контролера або живлення.")
	}
	if n := cnt("ntfs"); n > 0 {
		issues++
		z.add("storage", "warn", "auto", fmt.Sprintf("Журнал: %d %s пошкодження файлової системи %s", n, plural(n, "повідомлення", "повідомлення", "повідомлень"), period), "")
	}
	if issues == 0 {
		z.add("stability", "ok", "auto", "Критичних подій у журналі Windows "+period+" не знайдено",
			"Перевірено: неочікувані вимкнення, BSOD, апаратні помилки WHEA, помилки диска та відеодрайвера.")
	}
}

// ---------------------------------------------------------------- тест CPU

func (z *analyzer) cpuTest() {
	t := z.test("cpu")
	if t == nil {
		return
	}
	secs := num(t["seconds"])
	errs := num(t["errors"])
	switch {
	case errs > 0:
		z.add("cpu", "crit", "test", fmt.Sprintf("Тест CPU: %.0f обчислювальних помилок", errs),
			"Процесор повертав неправильні результати під навантаженням. Це ознака нестабільності (перегрів, живлення, розгін, дефект).")
	case !boolv(t["completed"]) && secs < 30:
		z.add("cpu", "info", "test", fmt.Sprintf("Тест CPU зупинено через %.0f с — замало для висновку", secs), "")
	default:
		z.add("cpu", "ok", "test", fmt.Sprintf("Тест CPU пройдено: %.0f с, %.0f потоків, помилок немає", secs, num(t["workers"])), "")
	}
	if drop, ok := numOK(t["dropPct"]); ok {
		switch {
		case drop >= 30:
			z.add("cpu", "warn", "test", fmt.Sprintf("Продуктивність CPU знизилась на %.0f%% під час тесту", drop),
				"Ймовірний тротлінг через перегрів або обмеження живлення. Перевірте систему охолодження (пил, термопаста, вентилятор).")
		case drop >= 15:
			z.add("cpu", "info", "test", fmt.Sprintf("Продуктивність CPU знизилась на %.0f%% під час тесту", drop),
				"Помірне зниження частоти під тривалим навантаженням типове для тонких ноутбуків.")
		}
	}
	th := obj(t["thermal"])
	if c, ok := numOK(th["maxZoneC"]); ok && c >= 95 {
		z.add("cpu", "warn", "test", fmt.Sprintf("Під час тесту CPU температура досягала %.0f °C", c), "Дуже висока температура: ймовірно, потрібне обслуговування системи охолодження.")
	}
	if l, ok := numOK(th["maxLimitPct"]); ok && l >= 50 {
		z.add("cpu", "info", "test", fmt.Sprintf("Windows фіксувала обмеження продуктивності до %.0f%%", l), "Лічильник «% Performance Limit»: частоту обмежували тепло, живлення або схема енергоживлення.")
	}
	z.testEvents("cpu", t)
}

func (z *analyzer) testEvents(module string, t map[string]any) {
	ev := obj(t["events"])
	if ev == nil {
		return
	}
	name := strings.ToUpper(module)
	if n := num(obj(ev["whea"])["count"]); n > 0 {
		z.add(module, "crit", "test", fmt.Sprintf("Під час тесту %s зафіксовано %.0f апаратних помилок WHEA", name, n), "")
	}
	if n := num(obj(ev["displayTdr"])["count"]); n > 0 {
		z.add(module, "crit", "test", fmt.Sprintf("Під час тесту %s відеодрайвер перезапускався (%.0f)", name, n), "")
	}
}

// ---------------------------------------------------------------- тест GPU (виконується в браузері через WebGL)

func (z *analyzer) gpuTest() {
	t := z.test("gpu")
	if t == nil {
		return
	}
	if boolv(t["unsupported"]) {
		z.add("gpu", "info", "test", "Тест GPU недоступний: браузер не підтримує WebGL2", str(t["error"]))
		return
	}
	renderer := str(t["renderer"])
	secs := num(t["seconds"])
	bad := false
	if boolv(t["contextLost"]) {
		bad = true
		z.add("gpu", "crit", "test", "Під час тесту GPU відеодрайвер скинувся (втрата WebGL-контексту)",
			"Ознака збою відеокарти або драйвера під навантаженням.")
	}
	if n := num(t["mismatches"]); n > 0 {
		bad = true
		z.add("gpu", "crit", "test", fmt.Sprintf("Тест GPU: %.0f перевірок цілісності виявили розбіжності", n),
			"Однакові обчислення дали різний результат — можливі артефакти через несправність відеопам'яті або перегрів.")
	}
	if drop, ok := numOK(t["dropPct"]); ok && drop >= 35 {
		z.add("gpu", "warn", "test", fmt.Sprintf("Частота кадрів знизилась на %.0f%% під час тесту", drop), "Можливий перегрів або тротлінг відеокарти.")
	}
	if !bad {
		if !boolv(t["completed"]) && secs < 30 {
			z.add("gpu", "info", "test", fmt.Sprintf("Тест GPU зупинено через %.0f с — замало для висновку", secs), renderer)
		} else {
			z.add("gpu", "ok", "test", fmt.Sprintf("Тест GPU пройдено: %.0f с, у середньому %.0f кадр/с", secs, num(t["avgFps"])), "Відеоадаптер: "+renderer)
		}
	}
	z.testEvents("gpu", t)
}

// ---------------------------------------------------------------- накопичувачі

var nvmeWarnBits = []string{
	"резервна область нижче порогу",
	"температура поза допустимими межами",
	"надійність знижена через помилки носія",
	"накопичувач переведено в режим лише читання",
	"збій резервного живлення пам'яті",
	"постійна пам'ять перейшла в режим лише читання",
}

func (z *analyzer) storage() {
	d := z.data("storage")
	if d == nil {
		return
	}
	smart := obj(d["smart"])
	admin := boolv(d["isAdmin"])
	anyPredict := false
	for _, p := range arr(d["predictFailure"]) {
		if boolv(obj(p)["predictFailure"]) {
			anyPredict = true
		}
	}
	if anyPredict {
		z.add("storage", "crit", "auto", "Windows прогнозує відмову накопичувача (SMART: поріг перевищено)", "")
	}
	internal := 0
	for _, x := range arr(d["disks"]) {
		dk := obj(x)
		bus := strings.ToLower(str(dk["busType"]))
		name := str(dk["model"])
		if name == "" {
			name = str(dk["name"])
		}
		label := fmt.Sprintf("%s (%s)", name, diskGB(num(dk["size"])))
		if boolv(dk["isLaunchDisk"]) {
			continue // флешка з програмою
		}
		if bus == "usb" {
			z.add("storage", "info", "auto", "Зовнішній USB-накопичувач: "+label, "Не входить в оцінку ноутбука.")
			continue
		}
		internal++
		before := len(z.out)
		switch strings.ToLower(str(dk["health"])) {
		case "warning":
			z.add("storage", "warn", "auto", label+": Windows позначає стан як «Попередження»", "")
		case "unhealthy":
			z.add("storage", "crit", "auto", label+": Windows позначає стан як «Несправний»", "")
		}
		if strings.ToLower(str(dk["mediaType"])) == "hdd" {
			z.add("storage", "info", "auto", label+": механічний жорсткий диск (HDD)", "Повільніший за SSD і чутливий до ударів.")
		}
		sm := obj(smart[str(dk["number"])])
		hasSmart := sm != nil && boolv(sm["ok"])
		if hasSmart && str(sm["type"]) == "nvme" {
			z.nvme(label, sm)
		} else if hasSmart {
			z.ata(label, sm)
		} else if rel := obj(dk["reliability"]); rel != nil {
			z.reliability(label, rel)
		} else {
			why := "детальні показники SMART недоступні"
			if !admin {
				why += " — запустіть програму з правами адміністратора"
			}
			z.add("storage", "info", "auto", label+": "+why, "")
		}
		bad := false
		for _, f := range z.out[before:] {
			if f.Sev == "warn" || f.Sev == "crit" {
				bad = true
			}
		}
		if !bad && (hasSmart || obj(dk["reliability"]) != nil) {
			z.add("storage", "ok", "auto", label+": стан у нормі", "")
		}
	}
	if internal == 0 && len(arr(d["disks"])) > 0 {
		z.add("storage", "warn", "auto", "Внутрішній накопичувач не знайдено", "Видно лише зовнішні пристрої.")
	}
}

func (z *analyzer) nvme(label string, sm map[string]any) {
	cw := int(num(sm["criticalWarning"]))
	if cw != 0 {
		var parts []string
		for i, t := range nvmeWarnBits {
			if cw&(1<<i) != 0 {
				parts = append(parts, t)
			}
		}
		z.add("storage", "crit", "auto", label+": критичне попередження NVMe", strings.Join(parts, "; "))
	}
	used := num(sm["percentageUsed"])
	switch {
	case used >= 90:
		z.add("storage", "crit", "auto", fmt.Sprintf("%s: ресурс використано на %.0f%%", label, used), "Накопичувач близький до межі заявленого виробником ресурсу запису.")
	case used >= 70:
		z.add("storage", "warn", "auto", fmt.Sprintf("%s: ресурс використано на %.0f%%", label, used), "")
	default:
		z.add("storage", "info", "auto", fmt.Sprintf("%s: знос %.0f%%, записано %s, напрацювання %.0f год", label, used, tb(num(sm["bytesWritten"])), num(sm["powerOnHours"])),
			fmt.Sprintf("Увімкнень: %.0f, некоректних вимкнень: %.0f. Показники ресурсу можуть відрізнятися залежно від виробника.", num(sm["powerCycles"]), num(sm["unsafeShutdowns"])))
	}
	if sp, th := num(sm["availableSpare"]), num(sm["spareThreshold"]); th > 0 && sp < th {
		z.add("storage", "crit", "auto", fmt.Sprintf("%s: резервна область %.0f%% (поріг %.0f%%)", label, sp, th), "")
	}
	if me := num(sm["mediaErrors"]); me > 0 {
		z.add("storage", "warn", "auto", fmt.Sprintf("%s: %.0f помилок носія та цілісності даних", label, me), "Лічильник Media and Data Integrity Errors.")
	}
	if t, ok := numOK(sm["temperature"]); ok && t >= 70 {
		z.add("storage", "warn", "auto", fmt.Sprintf("%s: висока температура %.0f °C", label, t), "")
	}
}

func (z *analyzer) ata(label string, sm map[string]any) {
	get := func(k string) (float64, bool) { return numOK(sm[k]) }
	if v, ok := get("reallocated"); ok && v > 0 {
		sev := "warn"
		if v > 50 {
			sev = "crit"
		}
		z.add("storage", sev, "auto", fmt.Sprintf("%s: %.0f перепризначених секторів", label, v), "SMART 5 — пошкоджені ділянки замінено резервними.")
	}
	if v, ok := get("pending"); ok && v > 0 {
		z.add("storage", "crit", "auto", fmt.Sprintf("%s: %.0f нестабільних секторів", label, v), "SMART 197 — сектори, які не вдалося прочитати.")
	}
	if v, ok := get("offlineUncorrectable"); ok && v > 0 {
		z.add("storage", "crit", "auto", fmt.Sprintf("%s: %.0f невиправних секторів", label, v), "SMART 198.")
	}
	if v, ok := get("reportedUncorrectable"); ok && v > 0 {
		z.add("storage", "warn", "auto", fmt.Sprintf("%s: %.0f невиправних помилок читання", label, v), "SMART 187.")
	}
	if v, ok := get("crcErrors"); ok && v > 0 {
		z.add("storage", "info", "auto", fmt.Sprintf("%s: %.0f помилок передачі (CRC)", label, v), "SMART 199 — зазвичай проблема шлейфа або контакту, а не самого диска.")
	}
	if v, ok := sm["lifeLeftPct"]; ok {
		left := num(v)
		switch {
		case left <= 10:
			z.add("storage", "crit", "auto", fmt.Sprintf("%s: залишок ресурсу %.0f%%", label, left), "")
		case left <= 30:
			z.add("storage", "warn", "auto", fmt.Sprintf("%s: залишок ресурсу %.0f%%", label, left), "")
		}
	}
	if v, ok := get("temperature"); ok && v >= 60 {
		z.add("storage", "warn", "auto", fmt.Sprintf("%s: висока температура %.0f °C", label, v), "")
	}
	info := []string{}
	if v, ok := get("powerOnHours"); ok {
		info = append(info, fmt.Sprintf("напрацювання %.0f год", v))
	}
	if v, ok := get("lbasWritten"); ok && v > 0 {
		info = append(info, "записано ≈"+tb(v*512))
	}
	if left, ok := sm["lifeLeftPct"]; ok {
		info = append(info, fmt.Sprintf("залишок ресурсу %.0f%%", num(left)))
	}
	if len(info) > 0 {
		z.add("storage", "info", "auto", label+": "+strings.Join(info, ", "), "Формат лічильників SATA залежить від виробника; значення орієнтовні.")
	}
}

func (z *analyzer) reliability(label string, rel map[string]any) {
	if w, ok := numOK(rel["wear"]); ok {
		switch {
		case w >= 90:
			z.add("storage", "crit", "auto", fmt.Sprintf("%s: знос %.0f%%", label, w), "")
		case w >= 70:
			z.add("storage", "warn", "auto", fmt.Sprintf("%s: знос %.0f%%", label, w), "")
		}
	}
	if v, ok := numOK(rel["readErrorsUncorrected"]); ok && v > 0 {
		z.add("storage", "warn", "auto", fmt.Sprintf("%s: %.0f невиправних помилок читання", label, v), "")
	}
	if v, ok := numOK(rel["writeErrorsUncorrected"]); ok && v > 0 {
		z.add("storage", "warn", "auto", fmt.Sprintf("%s: %.0f невиправних помилок запису", label, v), "")
	}
	if v, ok := numOK(rel["temperature"]); ok && v >= 70 {
		z.add("storage", "warn", "auto", fmt.Sprintf("%s: висока температура %.0f °C", label, v), "")
	}
	parts := []string{}
	if v, ok := numOK(rel["powerOnHours"]); ok {
		parts = append(parts, fmt.Sprintf("напрацювання %.0f год", v))
	}
	if v, ok := numOK(rel["wear"]); ok {
		parts = append(parts, fmt.Sprintf("знос %.0f%%", v))
	}
	if len(parts) > 0 {
		z.add("storage", "info", "auto", label+": "+strings.Join(parts, ", "), "Дані Windows Storage Reliability Counter.")
	}
}

// ---------------------------------------------------------------- акумулятор

type batteryInfo struct {
	Design, Full, Cycles float64
	Source               string
}

func batteryFromData(d map[string]any) []batteryInfo {
	var out []batteryInfo
	if rep := obj(d["report"]); rep != nil {
		for _, b := range arr(rep["batteries"]) {
			bm := obj(b)
			if num(bm["design"]) > 0 {
				out = append(out, batteryInfo{num(bm["design"]), num(bm["full"]), num(bm["cycles"]), "powercfg"})
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, b := range arr(d["wmi"]) {
		bm := obj(b)
		if num(bm["design"]) > 0 {
			out = append(out, batteryInfo{num(bm["design"]), num(bm["full"]), num(bm["cycles"]), "WMI"})
		}
	}
	return out
}

func batteryWear(b batteryInfo) float64 {
	if b.Design <= 0 {
		return 0
	}
	return math.Round((1 - b.Full/b.Design) * 100)
}

func (z *analyzer) battery() {
	d := z.data("battery")
	if d == nil {
		return
	}
	bats := batteryFromData(d)
	if len(bats) == 0 && len(arr(d["win32"])) == 0 && len(arr(d["wmi"])) == 0 {
		z.add("battery", "warn", "auto", "Акумулятор не виявлено", "Батарея відсутня, від'єднана або несправний контролер. Перевірте, чи працює ноутбук без адаптера.")
		return
	}
	if len(bats) == 0 {
		z.add("battery", "info", "auto", "Дані про ємність акумулятора недоступні", "Контролер батареї не повідомляє проєктну ємність.")
	}
	for i, b := range bats {
		name := "Акумулятор"
		if len(bats) > 1 {
			name = fmt.Sprintf("Акумулятор %d", i+1)
		}
		wear := batteryWear(b)
		detail := fmt.Sprintf("Проєктна ємність %.0f mWh, поточна %.0f mWh. Це орієнтовний показник, а не гарантія часу автономної роботи.", b.Design, b.Full)
		switch {
		case b.Full > b.Design*1.03:
			z.add("battery", "info", "auto", fmt.Sprintf("%s: поточна ємність більша за проєктну (%.0f / %.0f mWh)", name, b.Full, b.Design),
				"Батарея нова або замінена, або дані контролера некоректні.")
		case wear >= 45:
			z.add("battery", "crit", "auto", fmt.Sprintf("%s: знос %.0f%%", name, wear), detail+" Батарею, ймовірно, доведеться замінити.")
		case wear >= 20:
			z.add("battery", "warn", "auto", fmt.Sprintf("%s: знос %.0f%%", name, wear), detail)
		default:
			z.add("battery", "ok", "auto", fmt.Sprintf("%s: знос %.0f%%", name, math.Max(wear, 0)), detail)
		}
		if b.Cycles > 0 {
			sev := "info"
			if b.Cycles >= 800 {
				sev = "warn"
			}
			z.add("battery", sev, "auto", fmt.Sprintf("%s: %.0f %s заряджання", name, b.Cycles, plural(int(b.Cycles), "цикл", "цикли", "циклів")), "")
		}
	}
	for _, w := range arr(d["wmi"]) {
		st := obj(obj(w)["status"])
		if st == nil {
			continue
		}
		pct := -1.0
		if ws := arr(d["win32"]); len(ws) > 0 {
			if v, ok := numOK(obj(ws[0])["charge"]); ok {
				pct = v
			}
		}
		if boolv(st["powerOnline"]) {
			if !boolv(st["charging"]) && pct >= 0 && pct < 95 {
				z.add("battery", "info", "auto", fmt.Sprintf("Адаптер підключено, але батарея (%.0f%%) не заряджається", pct),
					"Можливо, увімкнено режим збереження ресурсу (обмеження заряду до 60–80%) у фірмовій утиліті виробника. Якщо ні — це ознака проблеми з батареєю, адаптером або роз'ємом.")
			} else if boolv(st["charging"]) {
				z.add("battery", "ok", "auto", "Адаптер підключено, батарея заряджається", "")
			} else {
				z.add("battery", "ok", "auto", "Адаптер живлення підключено", "")
			}
		} else {
			z.add("battery", "info", "auto", "Адаптер живлення не підключено", "Підключіть адаптер, щоб перевірити заряджання.")
		}
		break
	}
}

// ---------------------------------------------------------------- безпека та походження

var badSerial = regexp.MustCompile(`(?i)^(to be filled.*|default string|system serial number|not applicable|none|n/?a|o\.?e\.?m\.?|serial|0+|1234567890?|0123456789|x+|chassis serial number|invalid)$`)

func validSerial(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 4 || badSerial.MatchString(s) {
		return false
	}
	same := true
	for i := 1; i < len(s); i++ {
		if s[i] != s[0] {
			same = false
			break
		}
	}
	return !same
}

// primarySerial повертає серійний номер пристрою, як його бачить програма.
func primarySerial(ids map[string]any) string {
	for _, k := range []string{"productSerial", "biosSerial", "enclosureSerial"} {
		if v := str(ids[k]); validSerial(v) {
			return v
		}
	}
	return ""
}

func (z *analyzer) security() {
	d := z.data("security")
	if d == nil {
		return
	}
	ids := obj(d["ids"])
	sources := map[string]string{"BIOS": str(ids["biosSerial"]), "SMBIOS (продукт)": str(ids["productSerial"]), "корпус": str(ids["enclosureSerial"])}
	valid := map[string][]string{}
	invalid := []string{}
	for src, v := range sources {
		if validSerial(v) {
			valid[strings.ToUpper(v)] = append(valid[strings.ToUpper(v)], src)
		} else if v != "" {
			invalid = append(invalid, fmt.Sprintf("%s: «%s»", src, v))
		}
	}
	switch {
	case len(valid) == 0:
		z.add("security", "warn", "auto", "Серійний номер у BIOS/UEFI відсутній або має шаблонне значення",
			"Таке буває після заміни материнської плати без прошивки серійного номера або після втручання в BIOS. Звірте з наклейкою на корпусі. "+strings.Join(invalid, "; "))
	case len(valid) > 1:
		var parts []string
		for v, srcs := range valid {
			parts = append(parts, fmt.Sprintf("%s → %s", strings.Join(srcs, ", "), v))
		}
		sort.Strings(parts)
		z.add("security", "warn", "auto", "Серійні номери з різних системних джерел не збігаються", strings.Join(parts, "; "))
	default:
		for v, srcs := range valid {
			z.add("security", "ok", "auto", "Серійний номер: "+v, "Однаковий у джерелах: "+strings.Join(srcs, ", ")+". Звірте його з наклейкою на корпусі та документами.")
		}
	}
	if u := strings.ToUpper(str(ids["uuid"])); u == "" || strings.Trim(u, "0-") == "" || strings.Trim(u, "F-") == "" || u == "03000200-0400-0500-0006-000700080009" {
		z.add("security", "info", "auto", "UUID системи відсутній або шаблонний", "Характерно для деяких плат після ремонту або для недорогих моделей.")
	}

	// Паролі BIOS/UEFI
	pw := obj(d["passwords"])
	if num(pw["admin"]) == 1 {
		z.add("security", "warn", "auto", "Встановлено пароль адміністратора BIOS/UEFI", "Без пароля не вдасться змінити налаштування BIOS. Попросіть продавця зняти пароль при вас.")
	}
	if num(pw["powerOn"]) == 1 {
		z.add("security", "warn", "auto", "Встановлено пароль увімкнення (power-on)", "")
	}
	vp := obj(d["vendorPasswords"])
	if v, ok := numOK(vp["lenovoPasswordState"]); ok && v != 0 {
		z.add("security", "warn", "auto", fmt.Sprintf("Lenovo: у BIOS встановлено пароль (код стану %.0f)", v),
			"Пароль супервізора на ThinkPad без документів зняти дуже складно. Попросіть продавця зняти його при вас.")
	}
	for _, key := range []string{"hp", "dell"} {
		for _, p := range arr(vp[key]) {
			pm := obj(p)
			if num(pm["isSet"]) == 1 {
				z.add("security", "warn", "auto", "У BIOS встановлено пароль: "+str(pm["name"]), "Попросіть продавця зняти пароль при вас.")
			}
		}
	}

	// TPM
	tpm := obj(d["tpm"])
	switch {
	case boolv(tpm["present"]):
		ver := str(tpm["specVersion"])
		if i := strings.Index(ver, ","); i > 0 {
			ver = ver[:i]
		}
		if boolv(tpm["enabled"]) {
			z.add("security", "ok", "auto", "TPM "+ver+" присутній і увімкнений", str(tpm["manufacturer"]))
		} else {
			z.add("security", "info", "auto", "TPM присутній, але вимкнений", "")
		}
	case len(arr(tpm["devices"])) > 0:
		z.add("security", "ok", "auto", "TPM присутній: "+str(obj(arr(tpm["devices"])[0])["name"]), "Деталі стану доступні лише з правами адміністратора.")
	default:
		z.add("security", "warn", "auto", "TPM не виявлено", "TPM вимкнено в BIOS або він відсутній. Windows 11 вимагає TPM 2.0.")
	}

	// Secure Boot
	sb := obj(d["secureBoot"])
	fw := strings.ToLower(str(sb["firmwareType"]))
	if c, ok := sb["confirm"]; ok {
		if boolv(c) {
			z.add("security", "ok", "auto", "Secure Boot увімкнено", "")
		} else {
			z.add("security", "info", "auto", "Secure Boot вимкнено", "Його могли вимкнути для встановлення іншої ОС. Варто уточнити у продавця.")
		}
	} else if r, ok := numOK(sb["registry"]); ok {
		if r == 1 {
			z.add("security", "ok", "auto", "Secure Boot увімкнено", "")
		} else {
			z.add("security", "info", "auto", "Secure Boot вимкнено", "Його могли вимкнути для встановлення іншої ОС. Варто уточнити у продавця.")
		}
	}
	if fw == "legacy" {
		z.add("security", "info", "auto", "Система завантажена в режимі Legacy BIOS (не UEFI)", "")
	}

	// Корпоративне керування
	m := obj(d["management"])
	if ap := obj(m["autopilot"]); ap != nil && str(ap["tenantDomain"]) != "" {
		z.add("security", "crit", "auto", "Ноутбук зареєстровано в Windows Autopilot організації «"+str(ap["tenantDomain"])+"»",
			"Після скидання або перевстановлення Windows пристрій може вимагати вхід у корпоративний обліковий запис цієї організації. Попросіть продавця підтвердити, що пристрій видалено з Autopilot (це робить адміністратор організації).")
	}
	enr := []string{}
	for _, e := range arr(m["enrollments"]) {
		em := obj(e)
		p := str(em["provider"])
		if p == "" {
			continue
		}
		if dom := str(em["upnDomain"]); dom != "" {
			p += " " + dom
		}
		enr = append(enr, p)
	}
	if len(enr) > 0 {
		z.add("security", "warn", "auto", "Пристрій зареєстровано в системі керування (MDM)", strings.Join(enr, "; ")+". Організація може віддалено керувати, блокувати або стирати пристрій.")
	}
	if strings.EqualFold(str(m["AzureAdJoined"]), "YES") {
		t := str(m["TenantName"])
		z.add("security", "warn", "auto", "Ноутбук приєднано до Microsoft Entra ID (Azure AD)"+ifs(t != "", " організації «"+t+"»"), "Це корпоративний пристрій. Уточніть, чи його законно списано та від'єднано від організації.")
	}
	if boolv(m["partOfDomain"]) || strings.EqualFold(str(m["DomainJoined"]), "YES") {
		z.add("security", "warn", "auto", "Ноутбук приєднано до домену «"+str(m["domain"])+"»", "Ознака корпоративного пристрою.")
	}
	if strings.EqualFold(str(m["WorkplaceJoined"]), "YES") {
		z.add("security", "info", "auto", "У Windows зареєстровано робочий обліковий запис", "")
	}

	// Служби-агенти
	var anti, mgmt, remote []string
	amt := false
	for _, s := range arr(d["services"]) {
		sm := obj(s)
		n := str(sm["name"]) + " " + str(sm["display"])
		ln := strings.ToLower(n)
		disp := str(sm["display"])
		if disp == "" {
			disp = str(sm["name"])
		}
		switch {
		case regexp.MustCompile(`rpcnet|absolute|computrace|ctes`).MatchString(ln):
			anti = append(anti, disp)
		case regexp.MustCompile(`intune|ccmexec|configuration manager|manageengine|kaseya|ninjarmm`).MatchString(ln):
			mgmt = append(mgmt, disp)
		case regexp.MustCompile(`teamviewer|anydesk|logmein|screenconnect|rustdesk|splashtop|radmin`).MatchString(ln):
			remote = append(remote, disp)
		case strings.EqualFold(str(sm["name"]), "LMS") || strings.Contains(ln, "management and security"):
			amt = true
		}
	}
	if len(anti) > 0 {
		z.add("security", "warn", "auto", "Виявлено агент захисту від крадіжки (Absolute / Computrace)", strings.Join(anti, ", ")+". Такий агент дозволяє власнику або організації відстежувати й блокувати пристрій. Уточніть у продавця.")
	}
	if len(mgmt) > 0 {
		z.add("security", "warn", "auto", "Встановлено агенти корпоративного керування", strings.Join(mgmt, ", "))
	}
	if len(remote) > 0 {
		z.add("security", "info", "auto", "Встановлено програми віддаленого доступу", strings.Join(remote, ", ")+". Після купівлі рекомендовано перевстановити Windows.")
	}
	if amt {
		z.add("security", "info", "auto", "Наявна служба Intel Management Engine (LMS)", "На моделях з vPro можливе віддалене керування, якщо його налаштувала організація.")
	}

	// BitLocker
	var enc []string
	for _, b := range arr(d["bitlocker"]) {
		bm := obj(b)
		drv := str(bm["drive"])
		if str(bm["source"]) == "cmdlet" {
			if strings.EqualFold(str(bm["protection"]), "On") || strings.Contains(strings.ToLower(str(bm["volumeStatus"])), "encrypted") && !strings.Contains(strings.ToLower(str(bm["volumeStatus"])), "decrypted") {
				enc = append(enc, drv)
			}
		} else if v, ok := numOK(bm["shellValue"]); ok && (v == 1 || v == 3 || v == 5 || v == 6) {
			enc = append(enc, drv)
		}
	}
	if len(enc) > 0 {
		z.add("security", "info", "auto", "Увімкнено шифрування BitLocker: "+strings.Join(enc, ", "),
			"Після купівлі переконайтеся, що продавець вимкнув шифрування або що ви перевстановлюєте Windows з повним очищенням диска.")
	}

	// Ліцензія Windows
	lic := obj(d["license"])
	if st, ok := numOK(lic["status"]); ok {
		if st == 1 {
			z.add("security", "ok", "auto", "Windows активовано"+ifs(str(lic["channel"]) != "", " ("+str(lic["channel"])+")"), "")
		} else {
			z.add("security", "warn", "auto", "Windows не активовано", "Може знадобитися придбати ліцензію.")
		}
		if strings.Contains(strings.ToLower(str(lic["channel"])), "volume") {
			z.add("security", "info", "auto", "Корпоративна (Volume) ліцензія Windows", "Така активація належить організації. Після купівлі може знадобитися власна ліцензія.")
		}
	}
	if boolv(lic["oemKeyInFirmware"]) {
		z.add("security", "info", "auto", "У UEFI вшито OEM-ключ Windows", "Після перевстановлення Windows відповідної редакції активується автоматично.")
	}
}

func ifs(c bool, s string) string {
	if c {
		return s
	}
	return ""
}

// warrantyPage підбирає офіційну сторінку перевірки гарантії для виробника.
func warrantyPage(manufacturer string) (string, string) {
	lm := strings.ToLower(manufacturer)
	for _, w := range warrantyPages {
		if len(w.Match) <= 3 {
			for _, tok := range regexp.MustCompile(`[a-z0-9-]+`).FindAllString(lm, -1) {
				if tok == w.Match {
					return w.Name, w.URL
				}
			}
			continue
		}
		if strings.Contains(lm, w.Match) {
			return w.Name, w.URL
		}
	}
	return "", ""
}

// ---------------------------------------------------------------- температури

func (z *analyzer) temps() {
	s := z.s.Sensors
	if s.Samples == 0 {
		return
	}
	if !s.HasZones {
		z.add("temps", "info", "auto", "Температурні датчики недоступні через стандартні інтерфейси Windows",
			"Програма не встановлює драйверів, тому температура ядер CPU/GPU на багатьох моделях не видна. Орієнтуйтеся на зниження продуктивності в тестах і нагрівання корпусу на дотик.")
	} else if s.MaxZoneC >= 95 {
		z.add("temps", "warn", "auto", fmt.Sprintf("Максимальна зафіксована температура %.0f °C (%s)", s.MaxZoneC, s.MaxZoneName), "Дуже високе значення: ймовірно, потрібне чищення системи охолодження.")
	} else {
		z.add("temps", "ok", "auto", fmt.Sprintf("Максимальна зафіксована температура %.0f °C (%s)", s.MaxZoneC, s.MaxZoneName),
			"Це температура ACPI-зони; вона може відрізнятися від температури ядер процесора.")
	}
	if s.PowerTransitions > 0 {
		z.add("periph", "info", "auto", fmt.Sprintf("Під час перевірки живлення від адаптера перемикалося %d %s", s.PowerTransitions, plural(s.PowerTransitions, "раз", "рази", "разів")),
			"Якщо ви не від'єднували адаптер навмисно — можливий поганий контакт у роз'ємі живлення або несправний кабель.")
	}
}

// ---------------------------------------------------------------- периферія (наявність пристроїв)

func (z *analyzer) peripherals() {
	d := z.data("peripherals")
	if d == nil {
		return
	}
	for _, p := range arr(d["problemDevices"]) {
		pm := obj(p)
		code := num(pm["code"])
		name := str(pm["name"])
		if name == "" {
			name = "Невідомий пристрій"
		}
		switch code {
		case 22:
			z.add("periph", "info", "auto", "Пристрій вимкнено вручну: "+name, "Увімкніть його в диспетчері пристроїв, щоб перевірити роботу (за згодою власника).")
		case 28:
			z.add("periph", "warn", "auto", "Не встановлено драйвер: "+name, "Без драйвера пристрій не можна перевірити.")
		default:
			z.add("periph", "warn", "auto", fmt.Sprintf("Помилка пристрою (код %.0f): %s", code, name), "Код 43 часто означає апаратну несправність, 10 — пристрій не вдається запустити.")
		}
	}
	if len(arr(d["camera"])) == 0 {
		z.add("periph", "warn", "auto", "Вебкамеру не виявлено", "Можливо, камеру вимкнено клавішею, шторкою-перемикачем або в BIOS. Перевірте вручну.")
	}
	if len(arr(d["wifiAdapters"])) == 0 {
		z.add("periph", "warn", "auto", "Wi-Fi адаптер не виявлено", "Можливо, увімкнено режим «у літаку», адаптер вимкнено або він несправний.")
	} else if n := num(d["wifiNetworkCount"]); n > 0 {
		z.add("periph", "ok", "auto", fmt.Sprintf("Wi-Fi адаптер бачить %.0f %s", n, plural(int(n), "мережу", "мережі", "мереж")), "")
	}
	if len(arr(d["bluetooth"])) == 0 && num(d["bluetoothAll"]) == 0 {
		z.add("periph", "info", "auto", "Bluetooth-адаптер не виявлено", "Модель може бути без Bluetooth, або адаптер вимкнено.")
	}
	if len(arr(d["audioEndpoints"])) == 0 {
		z.add("periph", "warn", "auto", "Аудіопристрої (динаміки/мікрофон) не виявлено", "")
	}
}

// ---------------------------------------------------------------- тести в браузері (клавіатура, тачпад, екран)

func (z *analyzer) browserTests() {
	if t := z.test("keyboard"); t != nil {
		pressed, total := num(t["pressed"]), num(t["total"])
		if total > 0 {
			sev := "info"
			if pressed >= total {
				sev = "ok"
			}
			detail := ""
			if miss := arr(t["missing"]); len(miss) > 0 && len(miss) <= 25 {
				var ms []string
				for _, m := range miss {
					ms = append(ms, str(m))
				}
				detail = "Не натиснуто: " + strings.Join(ms, ", ")
			}
			z.add("periph", sev, "test", fmt.Sprintf("Тест клавіатури: зареєстровано %.0f з %.0f клавіш", pressed, total), detail)
		}
	}
	if t := z.test("touchpad"); t != nil {
		z.add("periph", "info", "test", fmt.Sprintf("Тест тачпада: покрито %.0f%% площі, кліків ліворуч %.0f, праворуч %.0f, прокруток %.0f",
			num(t["coverage"]), num(t["left"]), num(t["right"]), num(t["scroll"])), "")
	}
	if t := z.test("screen"); t != nil {
		z.add("screen", "info", "test", fmt.Sprintf("Тест кольорів екрана виконано (%.0f екранів)", num(t["shown"])), "Результат огляду позначте нижче.")
	}
	if t := z.test("bluetoothScan"); t != nil && str(t["device"]) != "" {
		z.add("periph", "ok", "test", "Bluetooth знайшов пристрій поруч: "+str(t["device"]), "")
	}
}

// ---------------------------------------------------------------- ручні позначки

func (z *analyzer) manual() {
	for _, item := range manualCatalog {
		m, ok := z.s.Manual[item.Key]
		if !ok {
			continue
		}
		module := item.Module
		note := m.Note
		switch m.Status {
		case "ok":
			z.add(module, "ok", "manual", item.Title+": справно", note)
		case "minor":
			z.add(module, "warn", "manual", item.Title+": незначна проблема", note)
		case "major":
			z.add(module, "crit", "manual", item.Title+": серйозна проблема", note)
		}
	}
}

// ---------------------------------------------------------------- підсумок

type Summary struct {
	Risk       string            `json:"risk"` // high | medium | low | none
	RiskLabel  string            `json:"riskLabel"`
	Score      int               `json:"score"`
	Crit       int               `json:"crit"`
	Warn       int               `json:"warn"`
	Conclusion string            `json:"conclusion"`
	Coverage   []CoverageView    `json:"coverage"`
	CoveredPct int               `json:"coveredPct"`
	Modules    map[string]string `json:"modules"`
}

type CoverageView struct {
	Title string `json:"title"`
	Kind  string `json:"kind"`
	Done  bool   `json:"done"`
}

func Summarize(s *Session, f []Finding) Summary {
	sum := Summary{Modules: map[string]string{}}
	for _, x := range f {
		switch x.Sev {
		case "crit":
			sum.Crit++
		case "warn":
			sum.Warn++
		}
		if cur, ok := sum.Modules[x.Module]; !ok || sevRank[x.Sev] > sevRank[cur] {
			sum.Modules[x.Module] = x.Sev
		}
	}
	done := 0
	for _, c := range coverageCatalog {
		var ok bool
		if strings.HasPrefix(c.Key, "data.") {
			_, ok = s.Data[strings.TrimPrefix(c.Key, "data.")]
		} else if k := strings.TrimPrefix(c.Key, "test."); strings.HasSuffix(k, "*") {
			for t := range s.Tests {
				if strings.HasPrefix(t, strings.TrimSuffix(k, "*")) {
					ok = true
				}
			}
		} else {
			_, ok = s.Tests[k]
		}
		sum.Coverage = append(sum.Coverage, CoverageView{c.Title, c.Kind, ok})
		if ok {
			done++
		}
	}
	for _, m := range manualCatalog {
		mk, ok := s.Manual[m.Key]
		d := ok && mk.Status != "" && mk.Status != "skip"
		sum.Coverage = append(sum.Coverage, CoverageView{m.Title, "manual", d})
		if d {
			done++
		}
	}
	if n := len(sum.Coverage); n > 0 {
		sum.CoveredPct = done * 100 / n
	}
	score := 100 - 20*sum.Crit - 5*sum.Warn
	if sum.Crit > 0 && score > 59 {
		score = 59
	}
	if score < 0 {
		score = 0
	}
	sum.Score = score

	var crits []string
	for _, x := range f {
		if x.Sev == "crit" {
			crits = append(crits, x.Title)
		}
	}
	switch {
	case len(s.Data) == 0 && len(s.Tests) == 0 && len(s.Manual) == 0:
		sum.Risk, sum.RiskLabel = "none", "Перевірку ще не проведено"
		sum.Conclusion = "Запустіть швидку або повну перевірку."
	case sum.Crit > 0:
		sum.Risk, sum.RiskLabel = "high", "Високий ризик"
		sum.Conclusion = "Виявлено критичні проблеми: " + strings.Join(crits, "; ") + ". Купувати ноутбук без їх усунення або суттєвої знижки не рекомендовано."
	case sum.Warn > 0:
		sum.Risk, sum.RiskLabel = "medium", "Помірний ризик"
		sum.Conclusion = fmt.Sprintf("Критичних проблем не виявлено, але є %d %s. Врахуйте їх під час обговорення ціни і за потреби проведіть додаткову перевірку.", sum.Warn, plural(sum.Warn, "попередження", "попередження", "попереджень"))
	default:
		sum.Risk, sum.RiskLabel = "low", "Низький ризик"
		sum.Conclusion = "У межах проведених перевірок проблем не виявлено."
	}
	if sum.Risk != "none" && sum.CoveredPct < 60 {
		sum.Conclusion += fmt.Sprintf(" Увага: виконано лише %d%% запланованих перевірок, тож висновок неповний.", sum.CoveredPct)
	}
	return sum
}
