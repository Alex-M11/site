package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

//go:embed templates/report.html
var reportTemplate string

var moduleTitles = []struct{ Key, Title string }{
	{"auto", "Автоматична перевірка"},
	{"system", "Характеристики"},
	{"cpu", "Процесор"},
	{"ram", "Оперативна пам'ять"},
	{"gpu", "Відеокарта"},
	{"stability", "Стабільність (журнал Windows)"},
	{"storage", "SSD / HDD"},
	{"battery", "Акумулятор"},
	{"temps", "Температури"},
	{"screen", "Екран"},
	{"periph", "Клавіатура та периферія"},
	{"security", "Безпека й ідентифікація"},
	{"windows", "Windows і програмне забезпечення"},
	{"history", "Історія попередніх перевірок"},
	{"case", "Корпус (ручний огляд)"},
}

type kv struct{ K, V string }

type reportModule struct {
	Title    string
	Findings []Finding
}

type reportData struct {
	Generated   string
	Version     string
	Mode        string
	Title       string
	Summary     Summary
	Crit, Warn  []Finding
	Ident       []kv
	Specs       []kv
	Modules     []reportModule
	Manual      []manualRow
	Declared    []kv
	Warranty    kv
	Demo        bool
	Admin       bool
	SessionFrom string
}

type manualRow struct {
	Title, Status, Note, Cls string
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N}._-]+`)

// GenerateReport формує HTML-звіт і (за можливості) PDF у LaptopCheck\Reports.
func (a *App) GenerateReport() (*ReportFile, error) {
	known := loadKnownModels(a.paths)
	a.mu.Lock()
	sessCopy, _ := json.Marshal(a.sess)
	a.mu.Unlock()
	var s Session
	_ = json.Unmarshal(sessCopy, &s)

	findings := Analyze(&s, known, a.History()...)
	sum := Summarize(&s, findings)
	rd := reportData{
		Generated:   time.Now().Format("02.01.2006 15:04"),
		Version:     appVersion,
		Mode:        map[string]string{"full": "повна", "quick": "швидка"}[s.Mode],
		Summary:     sum,
		Demo:        a.demo,
		Admin:       a.admin,
		SessionFrom: s.Started.Format("02.01.2006 15:04"),
	}
	if rd.Mode == "" {
		rd.Mode = "—"
	}
	for _, f := range findings {
		switch f.Sev {
		case "crit":
			rd.Crit = append(rd.Crit, f)
		case "warn":
			rd.Warn = append(rd.Warn, f)
		}
	}
	for _, m := range moduleTitles {
		var fs []Finding
		for _, f := range findings {
			if f.Module == m.Key {
				fs = append(fs, f)
			}
		}
		if len(fs) > 0 {
			rd.Modules = append(rd.Modules, reportModule{m.Title, fs})
		}
	}
	statusText := map[string]string{"ok": "Справно", "minor": "Незначна проблема", "major": "Серйозна проблема", "skip": "Не перевірялось"}
	for _, item := range manualCatalog {
		row := manualRow{Title: item.Title, Status: "Не перевірялось", Cls: "na"}
		if m, ok := s.Manual[item.Key]; ok {
			row.Status = statusText[m.Status]
			row.Note = m.Note
			row.Cls = m.Status
		}
		rd.Manual = append(rd.Manual, row)
	}
	labels := map[string]string{"model": "Модель", "cpu": "Процесор", "gpu": "Відеокарта", "ram": "Оперативна пам'ять", "storage": "Накопичувач", "screen": "Екран"}
	for _, k := range []string{"model", "cpu", "gpu", "ram", "storage", "screen"} {
		if v := s.Declared[k]; v != "" {
			rd.Declared = append(rd.Declared, kv{labels[k], v})
		}
	}
	rd.Title, rd.Ident, rd.Specs = describe(&s)
	var manufacturer string
	for _, x := range rd.Ident {
		if x.K == "Виробник" {
			manufacturer = x.V
		}
	}
	if n, u := warrantyPage(manufacturer); u != "" {
		rd.Warranty = kv{n, u}
	}

	tpl, err := template.New("report").Funcs(template.FuncMap{
		"sevLabel": func(s string) string {
			return map[string]string{"ok": "Норма", "info": "Інформація", "warn": "Попередження", "crit": "Критично"}[s]
		},
		"srcLabel": func(s string) string {
			return map[string]string{"auto": "авто", "test": "тест", "manual": "ручна оцінка"}[s]
		},
	}).Parse(reportTemplate)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, rd); err != nil {
		return nil, err
	}

	base := "LaptopCheck_" + strings.Trim(unsafeName.ReplaceAllString(rd.Title, "_"), "_")
	if len(base) > 80 {
		base = base[:80]
	}
	base += "_" + time.Now().Format("2006-01-02_15-04-05")
	htmlName := base + ".html"
	if err := os.WriteFile(filepath.Join(a.paths.Reports, htmlName), buf.Bytes(), 0o644); err != nil {
		return nil, fmt.Errorf("не вдалося зберегти звіт: %v", err)
	}
	rf := &ReportFile{HTML: htmlName, Time: time.Now()}

	pdfName := base + ".pdf"
	ctx, cancel := context.WithTimeout(a.ctx, 90*time.Second)
	defer cancel()
	url := fmt.Sprintf("http://127.0.0.1:%d/reports/%s?t=%s", a.port, htmlName, a.token)
	if err := printPDF(ctx, a.paths, url, filepath.Join(a.paths.Reports, pdfName)); err != nil {
		rf.PDFNote = "PDF не створено автоматично (" + err.Error() + "). Відкрийте HTML-звіт і виберіть «Друк → Зберегти як PDF»."
	} else {
		rf.PDF = pdfName
	}
	_ = os.RemoveAll(filepath.Join(a.paths.Tmp, "pdf-profile"))

	a.mu.Lock()
	a.sess.Reports = append(a.sess.Reports, *rf)
	a.saveLocked()
	a.mu.Unlock()
	return rf, nil
}

// describe формує назву ноутбука, ідентифікаційні дані та основні характеристики для звіту.
func describe(s *Session) (string, []kv, []kv) {
	var sys, sec, st map[string]any
	if raw, ok := s.Data["system"]; ok {
		_ = json.Unmarshal(raw, &sys)
	}
	if raw, ok := s.Data["security"]; ok {
		_ = json.Unmarshal(raw, &sec)
	}
	if raw, ok := s.Data["storage"]; ok {
		_ = json.Unmarshal(raw, &st)
	}
	comp := obj(sys["computer"])
	ids := obj(sec["ids"])
	manufacturer := firstNonEmpty(str(comp["manufacturer"]), str(ids["manufacturer"]))
	model := firstNonEmpty(str(comp["model"]), str(ids["model"]))
	product := firstNonEmpty(str(comp["productName"]), str(ids["productName"]))
	family := firstNonEmpty(str(comp["family"]), str(ids["family"]))
	title := strings.TrimSpace(manufacturer + " " + model)
	if title == "" {
		title = "Ноутбук"
	}
	var ident []kv
	addKV := func(list *[]kv, k, v string) {
		if strings.TrimSpace(v) != "" {
			*list = append(*list, kv{k, v})
		}
	}
	addKV(&ident, "Виробник", manufacturer)
	addKV(&ident, "Модель", model)
	if product != model {
		addKV(&ident, "Назва продукту", product)
	}
	addKV(&ident, "Серія", family)
	addKV(&ident, "SKU / Part number", firstNonEmpty(str(comp["sku"]), str(ids["sku"])))
	if serial := primarySerial(ids); serial != "" {
		addKV(&ident, "Серійний номер", serial)
	} else if ids != nil {
		addKV(&ident, "Серійний номер", "не визначено")
	}
	addKV(&ident, "UUID", str(ids["uuid"]))
	addKV(&ident, "Материнська плата", strings.TrimSpace(str(path(sys, "board", "manufacturer"))+" "+str(path(sys, "board", "product"))))
	if b := obj(sys["bios"]); b != nil {
		addKV(&ident, "BIOS/UEFI", strings.TrimSpace(str(b["vendor"])+" "+str(b["version"])+ifs(str(b["releaseDate"]) != "", " від "+strings.Split(str(b["releaseDate"]), "T")[0])))
	}

	var specs []kv
	for _, c := range arr(sys["cpu"]) {
		cm := obj(c)
		addKV(&specs, "Процесор", fmt.Sprintf("%s — %.0f ядер / %.0f потоків", str(cm["name"]), num(cm["cores"]), num(cm["threads"])))
	}
	for _, g := range arr(sys["gpu"]) {
		gm := obj(g)
		v := str(gm["name"])
		vr := num(gm["vram"])
		if vr == 0 {
			vr = num(gm["adapterRAM"])
		}
		if vr > 0 {
			v += " — " + gb(vr)
		}
		addKV(&specs, "Відеокарта", v)
	}
	mem := 0.0
	var parts []string
	for _, m := range arr(sys["memory"]) {
		mm := obj(m)
		mem += num(mm["capacity"])
		p := gb(num(mm["capacity"]))
		if sp := num(mm["configuredSpeed"]); sp > 0 {
			p += fmt.Sprintf(" %.0f МГц", sp)
		}
		parts = append(parts, p)
	}
	if mem > 0 {
		addKV(&specs, "Оперативна пам'ять", fmt.Sprintf("%s (%d %s: %s)", gb(mem), len(parts), plural(len(parts), "модуль", "модулі", "модулів"), strings.Join(parts, " + ")))
	}
	for _, x := range arr(st["disks"]) {
		dk := obj(x)
		if boolv(dk["isLaunchDisk"]) {
			continue
		}
		addKV(&specs, "Накопичувач", fmt.Sprintf("%s — %s, %s %s", str(dk["model"]), diskGB(num(dk["size"])), str(dk["busType"]), str(dk["mediaType"])))
	}
	for _, g := range arr(sys["gpu"]) {
		gm := obj(g)
		if num(gm["hRes"]) > 0 {
			addKV(&specs, "Дисплей (поточний режим)", fmt.Sprintf("%.0f×%.0f, %.0f Гц", num(gm["hRes"]), num(gm["vRes"]), num(gm["refresh"])))
		}
	}
	if o := obj(sys["os"]); o != nil {
		addKV(&specs, "Windows", strings.TrimSpace(str(o["caption"])+" ("+str(o["version"])+")"))
	}
	return title, ident, specs
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
