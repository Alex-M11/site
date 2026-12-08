package main

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// Правила аналізу для додаткових тестів: пам'ять, поверхня диска, розряд батареї,
// стан Windows і ПЗ, мережа, екран (частота оновлення, відеопам'ять), ознаки заміни компонентів.

func (z *analyzer) extra() {
	z.autoRun()
	z.ramTest()
	z.diskScans()
	z.batteryTest()
	z.winHealth()
	z.network()
	z.screenTests()
	z.replacements()
	z.combinedTest()
	z.history()
}

// ---------------------------------------------------------------- оперативна пам'ять

func (z *analyzer) ramTest() {
	t := z.test("ram")
	if t == nil {
		return
	}
	if e := str(t["error"]); e != "" {
		z.add("ram", "info", "test", "Тест пам'яті не виконано: "+e, "")
		return
	}
	errs := num(t["errors"])
	tested := num(t["testedBytes"])
	cov := num(t["coveragePct"])
	passes := num(t["passesCompleted"])
	detail := fmt.Sprintf("Перевірено %s (%.0f%% фізичної пам'яті), проходів: %.0f, тривалість %s.", gb(tested), cov, passes, dur(num(t["seconds"])))
	if !boolv(t["locked"]) {
		detail += " Частина пам'яті могла тимчасово вивантажуватися у файл підкачки — це не впливає на виявлення помилок, але сповільнює тест."
	}
	switch {
	case errs > 0:
		z.add("ram", "crit", "test", fmt.Sprintf("Тест пам'яті: %.0f %s", errs, plural(int(errs), "помилка", "помилки", "помилок")),
			"Записані дані прочитано з розбіжностями (маска бітів "+str(t["bitMask"])+"). Це ознака несправного модуля пам'яті або нестабільної роботи контролера. "+detail)
	case passes < 1:
		z.add("ram", "info", "test", "Тест пам'яті зупинено до завершення першого проходу", detail)
	default:
		z.add("ram", "ok", "test", fmt.Sprintf("Тест пам'яті пройдено: %s, помилок немає", gb(tested)), detail)
		if cov < 50 {
			z.add("ram", "info", "test", fmt.Sprintf("Тестом охоплено лише %.0f%% пам'яті", cov),
				"Решту займає Windows і програми. Для повнішої перевірки закрийте інші програми або запустіть Windows Memory Diagnostic (mdsched.exe) — він перевіряє всю пам'ять до завантаження системи.")
		}
	}
	z.testEvents("ram", t)
}

// ---------------------------------------------------------------- поверхня диска

func (z *analyzer) diskScans() {
	var keys []string
	for k := range z.s.Tests {
		if strings.HasPrefix(k, "disk") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		t := z.test(k)
		if t == nil {
			continue
		}
		label := fmt.Sprintf("Диск %.0f", num(t["disk"]))
		mode := "швидке"
		if str(t["mode"]) == "full" {
			mode = "повне"
		}
		errs, slow, vslow := num(t["errors"]), num(t["slow"]), num(t["verySlow"])
		detail := fmt.Sprintf("%s сканування (лише читання): прочитано %s за %s, %.0f%% запланованих блоків, середня швидкість %.0f МБ/с, 99%% блоків швидше за %.0f мс.",
			strings.ToUpper(mode[:2])+mode[2:], tb(num(t["readBytes"])), dur(num(t["seconds"])), num(t["coverage"]), num(t["avgMBs"]), num(t["p99ms"]))
		switch {
		case errs > 0:
			var pos []string
			for _, e := range arr(t["errorList"]) {
				if len(pos) >= 5 {
					break
				}
				pos = append(pos, fmt.Sprintf("%.2f ГБ", num(obj(e)["offsetGB"])))
			}
			z.add("storage", "crit", "test", fmt.Sprintf("%s: %.0f %s читання поверхні", label, errs, plural(int(errs), "помилка", "помилки", "помилок")),
				"Частину даних неможливо прочитати (позиції: "+strings.Join(pos, ", ")+"). Це ознака пошкоджених секторів або несправного накопичувача. "+detail)
		case vslow >= 5:
			z.add("storage", "warn", "test", fmt.Sprintf("%s: %.0f блоків читалися понад 2 с", label, vslow),
				"Дуже повільні ділянки часто передують появі нечитаних секторів (для HDD) або свідчать про деградацію пам'яті SSD. "+detail)
		case vslow > 0 || slow >= 20:
			z.add("storage", "info", "test", fmt.Sprintf("%s: є повільні ділянки (%.0f понад 0,5 с, %.0f понад 2 с)", label, slow, vslow),
				"Поодинокі затримки можуть бути спричинені фоновою роботою Windows. "+detail)
		case !boolv(t["completed"]) && num(t["coverage"]) < 90:
			z.add("storage", "info", "test", fmt.Sprintf("%s: сканування зупинено на %.0f%%", label, num(t["coverage"])), detail)
		default:
			z.add("storage", "ok", "test", fmt.Sprintf("%s: %s сканування поверхні без помилок", label, mode), detail)
		}
		// Різкий провал швидкості в окремих зонах (не стосується природного падіння швидкості HDD до кінця диска).
		zones := arr(t["zones"])
		var vals []float64
		for _, v := range zones {
			if x := num(v); x > 0 {
				vals = append(vals, x)
			}
		}
		if len(vals) >= 20 {
			med := percentile(vals, 50)
			low := 0
			for _, v := range vals {
				if v < med*0.3 {
					low++
				}
			}
			if low >= 3 {
				z.add("storage", "warn", "test", fmt.Sprintf("%s: у %d зонах швидкість читання впала нижче 30%% від типової", label, low),
					fmt.Sprintf("Типова швидкість %.0f МБ/с. Різкі провали в окремих ділянках можуть свідчити про проблемні сектори або перегрів накопичувача.", med))
			}
		}
		z.testEvents("storage", t)
	}
}

// ---------------------------------------------------------------- розряд батареї

func (z *analyzer) batteryTest() {
	t := z.test("battery")
	if t == nil {
		return
	}
	if boolv(t["notUnplugged"]) {
		z.add("battery", "info", "test", "Тест розряду не розпочато: зарядний пристрій не від'єднували", "")
		return
	}
	secs := num(t["seconds"])
	if boolv(t["reconnect"]) && secs < 60 {
		z.add("battery", "info", "test", fmt.Sprintf("Тест розряду перервано через %s: живлення підключилося знову", dur(secs)),
			"Якщо адаптер не підключали — можливий поганий контакт у роз'ємі.")
		return
	}
	detail := fmt.Sprintf("Розряд %s: заряд %.0f%% → %.0f%%, витрачено %.0f mWh, середнє споживання %.1f Вт.",
		dur(secs), num(t["startPct"]), num(t["endPct"]), num(t["mwhDrop"]), num(t["avgW"]))
	if est, ok := numOK(t["estRuntimeMin"]); ok {
		detail += fmt.Sprintf(" За такого навантаження повного заряду вистачить приблизно на %s.", dur(est*60))
		sev := "ok"
		if est < 60 {
			sev = "warn"
		} else if est < 120 {
			sev = "info"
		}
		z.add("battery", sev, "test", fmt.Sprintf("Тест розряду: орієнтовна автономність ≈ %s при %.1f Вт", dur(est*60), num(t["avgW"])), detail)
	} else {
		z.add("battery", "info", "test", "Тест розряду виконано", detail)
	}
	for _, j := range arr(t["jumps"]) {
		jm := obj(j)
		z.add("battery", "warn", "test", fmt.Sprintf("Різкий стрибок заряду: %.0f%% → %.0f%% за кілька секунд", num(jm["from"]), num(jm["to"])),
			"Ознака зношених або розбалансованих елементів батареї: під навантаженням напруга «просідає», і контролер перераховує заряд.")
		break
	}
	if mm, ok := numOK(t["mismatch"]); ok && num(t["pctDrop"]) >= 3 && mm >= 5 {
		z.add("battery", "info", "test", fmt.Sprintf("Відсоток заряду змінився на %.0f%%, а за ємністю — на %.0f%%", num(t["pctDrop"]), num(t["pctByCapacity"])),
			"Контролер батареї некалібрований: показники відсотка й ємності не узгоджуються. Часто виправляється повним циклом заряд–розряд, але може бути ознакою зносу.")
	}
	if boolv(t["lowStop"]) {
		z.add("battery", "info", "test", "Тест розряду зупинено через низький заряд", "")
	}
}

// ---------------------------------------------------------------- Windows та програмне забезпечення

var (
	reMiner     = regexp.MustCompile(`(?i)\b(xmrig|nicehash|nbminer|t-?rex|phoenixminer|lolminer|gminer|teamredminer|ethminer|cgminer|bfgminer|claymore|nanominer|minergate|cpuminer|srbminer|xmr-stak)\b`)
	reActivator = regexp.MustCompile(`(?i)(kmsauto|autokms|kmspico|kms_?vl_?all|kmseldi|aact|re-?loader|windows ?loader|microsoft toolkit|secoh-qad|kms ?tools|kms ?activator|w10 ?digital|hwidgen|massgrave|mas_aio)`)
	reOverclock = regexp.MustCompile(`(?i)(throttlestop|msi afterburner|intel.*extreme tuning|\bxtu\b|ryzen master|evga precision|undervolt|quicklimit|limits ?remover)`)
	reRemote    = regexp.MustCompile(`(?i)(anydesk|teamviewer|rustdesk|ammyy|radmin|ultravnc|tightvnc|realvnc|splashtop|supremo|aeroadmin|getscreen|litemanager)`)
)

func (z *analyzer) winHealth() {
	d := z.data("winhealth")
	if d == nil {
		return
	}
	switch strings.ToLower(str(d["imageHealth"])) {
	case "healthy":
		z.add("windows", "ok", "auto", "Образ Windows без позначок пошкодження (DISM CheckHealth)", "")
	case "repairable":
		z.add("windows", "warn", "auto", "Windows має пошкоджені системні файли (DISM: можна відновити)",
			"Може бути наслідком збоїв диска, аварійних вимкнень або втручання в систему. Сама по собі проблема програмна, але варто з'ясувати причину.")
	case "nonrepairable":
		z.add("windows", "warn", "auto", "Образ Windows пошкоджено без можливості відновлення (DISM)", "Потрібне перевстановлення Windows. З'ясуйте причину: перевірте журнал збоїв і стан накопичувача.")
	case "":
		if !boolv(d["isAdmin"]) {
			z.add("windows", "info", "auto", "Цілісність образу Windows не перевірено", "Потрібні права адміністратора.")
		}
	}
	if df := obj(d["defender"]); df != nil {
		if !boolv(df["realtime"]) && len(arr(d["avProducts"])) <= 1 {
			z.add("windows", "info", "auto", "Захист у реальному часі Microsoft Defender вимкнено", "Якщо інший антивірус не встановлено, систему могли навмисно залишити без захисту.")
		}
	}
	var threats []string
	failed := 0
	for _, t := range arr(d["threats"]) {
		tm := obj(t)
		if len(threats) < 5 {
			threats = append(threats, str(tm["name"]))
		}
		if !boolv(tm["success"]) {
			failed++
		}
	}
	if len(threats) > 0 {
		sev := "info"
		if failed > 0 {
			sev = "warn"
		}
		z.add("windows", sev, "auto", fmt.Sprintf("Microsoft Defender виявляв загрози: %d (не знешкоджено: %d)", len(arr(d["threats"])), failed),
			strings.Join(threats, ", ")+". Перед покупкою рекомендовано перевстановити Windows з офіційного образу.")
	}

	// Майнери, засоби неофіційної активації, утиліти розгону та віддаленого доступу.
	var corpus []string
	for _, k := range []string{"software", "processes", "autorun", "tasks", "services"} {
		for _, it := range arr(d[k]) {
			m := obj(it)
			corpus = append(corpus, strings.Join([]string{str(m["name"]), str(m["display"]), str(m["path"]), str(m["cmd"]), str(m["exec"])}, " | "))
		}
	}
	find := func(re *regexp.Regexp) []string {
		seen := map[string]bool{}
		var out []string
		for _, c := range corpus {
			if m := re.FindString(c); m != "" {
				k := strings.ToLower(m)
				if !seen[k] {
					seen[k] = true
					out = append(out, m)
				}
			}
		}
		return out
	}
	if m := find(reMiner); len(m) > 0 {
		z.add("windows", "crit", "auto", "Виявлено ознаки програм для майнінгу: "+strings.Join(m, ", "),
			"Ноутбук, імовірно, тривалий час працював під максимальним навантаженням. Це прискорює знос батареї, системи охолодження, відеокарти й накопичувача.")
	}
	acts := find(reActivator)
	if kms := str(d["kmsHost"]); kms != "" {
		acts = append(acts, "KMS-сервер "+kms)
	}
	for _, f := range arr(d["activatorFiles"]) {
		acts = append(acts, str(f))
	}
	if len(acts) > 0 {
		z.add("windows", "warn", "auto", "Ознаки неофіційної активації Windows/Office",
			strings.Join(acts, ", ")+". Такі засоби часто містять шкідливе ПЗ. Ліцензія Windows, найімовірніше, не легальна — врахуйте це в ціні або перевстановіть систему.")
	}
	if oc := find(reOverclock); len(oc) > 0 {
		z.add("windows", "info", "auto", "Встановлено утиліти розгону/андервольтингу: "+strings.Join(oc, ", "),
			"Розгін або зміна напруги могли застосовуватися. Андервольтинг безпечний, а розгін — додаткове навантаження. Результати тестів стабільності отримано з поточними налаштуваннями.")
	}
	if rr := find(reRemote); len(rr) > 0 {
		z.add("windows", "info", "auto", "Встановлено засоби віддаленого доступу: "+strings.Join(rr, ", "),
			"Після покупки видаліть їх або перевстановіть Windows, щоб попередній власник не мав доступу до ноутбука.")
	}
	if n := len(arr(d["profiles"])); n > 1 {
		z.add("windows", "info", "auto", fmt.Sprintf("У системі %d профілі користувачів", n), "Ноутбук використовувався кількома людьми або в організації. Після покупки рекомендовано чисте встановлення Windows.")
	}
	if lh := str(d["lastHotfix"]); lh != "" {
		if t, err := parseLocalTime(lh); err == nil && daysSince(t) > 180 {
			z.add("windows", "info", "auto", "Оновлення Windows не встановлювалися понад пів року (останнє — "+t.Format("02.01.2006")+")", "Систему могли навмисно відключити від оновлень.")
		}
	}
	if us := obj(d["updateService"]); us != nil && strings.EqualFold(str(us["startType"]), "Disabled") {
		z.add("windows", "info", "auto", "Службу Windows Update вимкнено", "")
	}
}

// ---------------------------------------------------------------- мережа

func (z *analyzer) network() {
	if d := z.data("network"); d != nil {
		for _, a := range arr(d["adapters"]) {
			am := obj(a)
			if str(am["kind"]) == "ethernet" && !boolv(am["usb"]) {
				if strings.EqualFold(str(am["status"]), "Up") {
					z.add("periph", "ok", "auto", "Ethernet підключено: "+str(am["linkSpeed"]), str(am["description"]))
				}
			}
		}
		if w := obj(d["wifi"]); w != nil && boolv(w["connected"]) {
			sig := num(w["signalPct"])
			sev, detail := "ok", ""
			if sig < 40 {
				sev = "info"
				detail = "Якщо роутер поруч — слабкий сигнал може свідчити про пошкоджені або від'єднані антени (часто після розбирання дисплея)."
			}
			z.add("periph", sev, "auto", strings.TrimSuffix(fmt.Sprintf("Wi-Fi підключено: сигнал %.0f%%, %s", sig, str(w["radio"])), ", "), detail)
		}
	}
	if t := z.test("net"); t != nil {
		if !boolv(t["ok"]) {
			z.add("periph", "info", "test", "Тест швидкості інтернету не вдався", str(t["error"]))
		} else {
			z.add("periph", "info", "test", fmt.Sprintf("Інтернет: завантаження %.0f Мбіт/с, вивантаження %.0f Мбіт/с, затримка %.0f мс",
				num(t["downMbps"]), num(t["upMbps"]), num(t["latencyMs"])),
				"Швидкість залежить насамперед від мережі, де виконано тест. Різко нижча, ніж на інших пристроях у тій самій мережі, — привід перевірити Wi-Fi адаптер/антени.")
		}
	}
}

// ---------------------------------------------------------------- екран: частота, відеопам'ять

func (z *analyzer) screenTests() {
	if t := z.test("refresh"); t != nil {
		meas := num(t["measuredHz"])
		decl := num(t["declaredHz"])
		if meas > 0 {
			sev, title := "ok", fmt.Sprintf("Виміряна частота оновлення екрана: %.0f Гц", meas)
			detail := ""
			if decl > 0 && meas < decl*0.85 {
				sev = "warn"
				title = fmt.Sprintf("Екран працює на %.0f Гц, хоча заявлено %.0f Гц", meas, decl)
				detail = "Перевірте налаштування дисплея Windows і режим живлення. Якщо вищу частоту неможливо вибрати — матрицю могли замінити на дешевшу."
			}
			if drop := num(t["droppedPct"]); drop > 5 {
				detail += fmt.Sprintf(" Пропущено %.0f%% кадрів під час вимірювання.", drop)
			}
			z.add("screen", sev, "test", title, strings.TrimSpace(detail))
		}
	}
	if t := z.test("vram"); t != nil {
		if boolv(t["unsupported"]) {
			z.add("gpu", "info", "test", "Тест відеопам'яті недоступний", str(t["error"]))
		} else if n := num(t["mismatches"]); n > 0 {
			z.add("gpu", "crit", "test", fmt.Sprintf("Тест відеопам'яті: %.0f розбіжностей", n),
				"Дані, записані у відеопам'ять, прочиталися з помилками. Ознака несправної відеопам'яті (артефакти, вильоти в іграх).")
		} else if boolv(t["contextLost"]) {
			z.add("gpu", "warn", "test", "Під час тесту відеопам'яті відеодрайвер скинувся", "")
		} else {
			z.add("gpu", "ok", "test", fmt.Sprintf("Тест відеопам'яті пройдено: %.0f МБ, %.0f проходів, помилок немає", num(t["mb"]), num(t["passes"])), str(t["renderer"]))
		}
	}
}

// ---------------------------------------------------------------- комбінований тест CPU+GPU

func (z *analyzer) combinedTest() {
	c := z.test("cpu")
	if c == nil || !boolv(c["combined"]) {
		return
	}
	if num(c["seconds"]) >= 1200 && num(c["errors"]) == 0 {
		z.add("cpu", "ok", "test", fmt.Sprintf("Тривале комбіноване навантаження CPU+GPU (%s) витримано", dur(num(c["seconds"]))),
			"Ноутбук не вимкнувся і не видав обчислювальних помилок під максимальним тепловим навантаженням.")
	}
}

// ---------------------------------------------------------------- ознаки заміни компонентів

func (z *analyzer) replacements() {
	sys := z.data("system")
	if sys == nil {
		return
	}
	// Вік платформи: рік виробництва панелі (EDID) або дата BIOS.
	year := 0
	for _, m := range arr(sys["monitors"]) {
		if y := int(num(obj(m)["year"])); y > 1990 && (year == 0 || y < year) {
			year = y
		}
	}
	if year == 0 {
		if t, err := parseLocalTime(str(path(sys, "bios", "releaseDate"))); err == nil {
			year = t.Year()
		}
	}
	mods := arr(sys["memory"])
	if len(mods) > 1 {
		makers := map[string]bool{}
		parts := map[string]bool{}
		for _, m := range mods {
			mm := obj(m)
			makers[strings.ToLower(str(mm["manufacturer"]))] = true
			parts[strings.ToLower(str(mm["part"]))] = true
		}
		if len(makers) > 1 || len(parts) > 1 {
			var desc []string
			for _, m := range mods {
				mm := obj(m)
				desc = append(desc, fmt.Sprintf("%s: %s %s %s", str(mm["slot"]), gb(num(mm["capacity"])), str(mm["manufacturer"]), str(mm["part"])))
			}
			z.add("system", "info", "auto", "Встановлено модулі пам'яті різних виробників/моделей",
				"Пам'ять докуповували або замінювали. Це не дефект, але варто запустити тест пам'яті. "+strings.Join(desc, "; "))
		}
	}
	if year == 0 {
		return
	}
	age := currentYear() - year
	if age < 2 {
		return
	}
	if st := z.data("storage"); st != nil {
		smart := obj(st["smart"])
		for _, d := range arr(st["disks"]) {
			dm := obj(d)
			if boolv(dm["isLaunchDisk"]) || strings.EqualFold(str(dm["busType"]), "USB") {
				continue
			}
			sm := obj(smart[str(dm["number"])])
			if h, ok := numOK(sm["powerOnHours"]); ok && h < 300 {
				z.add("storage", "info", "auto", fmt.Sprintf("Накопичувач «%s» майже новий (%.0f год роботи), хоча ноутбуку ≈%d р.", str(dm["model"]), h, age),
					"Диск, імовірно, замінено. Це не мінус, але уточніть причину заміни і чи зберігся оригінальний диск.")
			}
		}
	}
	if bd := z.data("battery"); bd != nil {
		for _, b := range batteryFromData(bd) {
			if b.Cycles > 0 && b.Cycles < 30 && b.Design > 0 && b.Full >= b.Design*0.95 {
				z.add("battery", "info", "auto", fmt.Sprintf("Батарея, схоже, нова (%.0f циклів), хоча ноутбуку ≈%d р.", b.Cycles, age),
					"Батарею, імовірно, замінено. Переконайтеся, що вона оригінальна або якісна: неоригінальні батареї часто мають завищену заявлену ємність.")
			}
		}
	}
}

// ---------------------------------------------------------------- історія попередніх перевірок

func (z *analyzer) history() {
	if len(z.hist) == 0 {
		return
	}
	cur := snapshot(z.s)
	var dates []string
	for _, h := range z.hist {
		dates = append(dates, h.Date.Format("02.01.2006"))
	}
	z.add("history", "info", "auto", fmt.Sprintf("Цей ноутбук уже перевірявся раніше (%d): %s", len(z.hist), strings.Join(dates, ", ")),
		"Знайдено архів попередніх перевірок з тим самим серійним номером на цій флешці.")
	prev := z.hist[len(z.hist)-1]
	when := " (перевірка " + prev.Date.Format("02.01.2006") + ")"
	if prev.BatteryCycles > 0 && cur.BatteryCycles > 0 && cur.BatteryCycles+5 < prev.BatteryCycles {
		z.add("history", "warn", "auto", fmt.Sprintf("Лічильник циклів батареї зменшився: %.0f → %.0f", prev.BatteryCycles, cur.BatteryCycles),
			"Батарею замінили або дані контролера скинуто"+when+".")
	}
	if prev.BatteryFull > 0 && cur.BatteryFull > 0 && cur.BatteryFull < prev.BatteryFull*0.9 {
		z.add("history", "info", "auto", fmt.Sprintf("Ємність батареї зменшилась: %.0f → %.0f mWh", prev.BatteryFull, cur.BatteryFull), "З моменту минулої перевірки"+when+".")
	}
	prevDisks := map[string]HistDisk{}
	for _, d := range prev.Disks {
		prevDisks[d.Serial] = d
	}
	changed := false
	for _, d := range cur.Disks {
		p, ok := prevDisks[d.Serial]
		if !ok {
			changed = true
			continue
		}
		if p.PowerOnHours > 0 && d.PowerOnHours > 0 && d.PowerOnHours+24 < p.PowerOnHours {
			z.add("history", "crit", "auto", fmt.Sprintf("Напрацювання диска «%s» зменшилось: %.0f → %.0f год", d.Model, p.PowerOnHours, d.PowerOnHours),
				"SMART-лічильники не можуть зменшуватися. Ймовірне втручання в прошивку накопичувача, щоб приховати знос.")
		}
		if p.Written > 0 && d.Written > 0 && d.Written < p.Written*0.98 {
			z.add("history", "crit", "auto", fmt.Sprintf("Обсяг записаних даних на диск «%s» зменшився", d.Model),
				"SMART-лічильники не можуть зменшуватися. Ймовірне втручання в прошивку накопичувача.")
		}
	}
	if changed && len(prev.Disks) > 0 && len(cur.Disks) > 0 {
		z.add("history", "info", "auto", "Склад накопичувачів змінився з моменту минулої перевірки"+when, "")
	}
	if prev.RAMBytes > 0 && cur.RAMBytes > 0 && math.Abs(prev.RAMBytes-cur.RAMBytes) > 1<<28 {
		z.add("history", "info", "auto", fmt.Sprintf("Обсяг пам'яті змінився: %s → %s", gb(prev.RAMBytes), gb(cur.RAMBytes)), when)
	}
	if prev.CPU != "" && cur.CPU != "" && prev.CPU != cur.CPU {
		z.add("history", "warn", "auto", "Процесор відрізняється від минулої перевірки", prev.CPU+" → "+cur.CPU+". У ноутбуках процесор зазвичай розпаяний — можлива заміна материнської плати.")
	}
	if prev.Crit+prev.Warn > 0 {
		z.add("history", "info", "auto", fmt.Sprintf("Попередня перевірка від %s: критичних %d, попереджень %d", prev.Date.Format("02.01.2006"), prev.Crit, prev.Warn), "")
	}
}

// ---------------------------------------------------------------- автоматична перевірка

func (z *analyzer) autoRun() {
	t := z.test("auto")
	if t == nil {
		return
	}
	steps := arr(t["steps"])
	done := 0
	var missed []string
	for _, s := range steps {
		sm := obj(s)
		switch str(sm["status"]) {
		case "done":
			done++
		default:
			n := str(sm["title"])
			if note := str(sm["note"]); note != "" {
				n += " — " + note
			}
			missed = append(missed, n+" ("+map[string]string{"skipped": "пропущено", "failed": "помилка", "stopped": "зупинено", "pending": "не виконувалось"}[str(sm["status"])]+")")
		}
	}
	prof := strings.ToLower(str(t["profileTitle"]))
	switch {
	case boolv(t["stopped"]):
		z.add("auto", "info", "test", fmt.Sprintf("Автоматичну перевірку (%s) зупинено: виконано %d з %d кроків", prof, done, len(steps)), strings.Join(missed, "; "))
	case len(missed) > 0:
		z.add("auto", "info", "test", fmt.Sprintf("Автоматична перевірка (%s): виконано %d з %d кроків за %s", prof, done, len(steps), dur(num(t["seconds"]))), "Не виконано: "+strings.Join(missed, "; ")+".")
	default:
		z.add("auto", "ok", "test", fmt.Sprintf("Автоматична перевірка (%s) виконана повністю: %d кроків за %s", prof, len(steps), dur(num(t["seconds"]))),
			"Результати кожного тесту наведено у відповідних розділах. Ручні перевірки (екран, клавіатура, порти, корпус) див. у розділі «Ручні перевірки».")
	}
}

// dur форматує тривалість у секундах.
func dur(secs float64) string {
	s := int(math.Round(secs))
	switch {
	case s >= 3600:
		return fmt.Sprintf("%d год %d хв", s/3600, s%3600/60)
	case s >= 60:
		return fmt.Sprintf("%d хв %d с", s/60, s%60)
	}
	return fmt.Sprintf("%d с", s)
}
