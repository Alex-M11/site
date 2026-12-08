package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed web
var webFS embed.FS

var allowedTests = map[string]bool{
	"keyboard": true, "touchpad": true, "screen": true, "camera": true,
	"mic": true, "speakers": true, "bluetoothScan": true, "refresh": true, "vram": true, "auto": true,
}

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web")
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("/", a.handleIndex)
	mux.HandleFunc("/reports/", a.handleReportFile)

	api := map[string]http.HandlerFunc{
		"/api/state":         a.handleState,
		"/api/start":         a.handleStart,
		"/api/collect":       a.handleCollect,
		"/api/manual":        a.handleManual,
		"/api/declared":      a.handleDeclared,
		"/api/cpu/start":     a.handleCPUStart,
		"/api/cpu/stop":      a.handleCPUStop,
		"/api/cpu/status":    a.handleCPUStatus,
		"/api/gpu/begin":     a.handleGPUBegin,
		"/api/gpu/end":       a.handleGPUEnd,
		"/api/test":          a.handleTest,
		"/api/ram/start":     a.handleRAMStart,
		"/api/ram/stop":      func(w http.ResponseWriter, r *http.Request) { a.ram.Stop(); writeJSON(w, map[string]any{"ok": true}) },
		"/api/disk/start":    a.handleDiskStart,
		"/api/disk/stop":     func(w http.ResponseWriter, r *http.Request) { a.disk.Stop(); writeJSON(w, map[string]any{"ok": true}) },
		"/api/battery/start": a.handleBatteryStart,
		"/api/battery/stop":  func(w http.ResponseWriter, r *http.Request) { a.bat.Stop(); writeJSON(w, map[string]any{"ok": true}) },
		"/api/net/start":     a.handleNetStart,
		"/api/sensors":       a.handleSensors,
		"/api/ports":         a.handlePorts,
		"/api/report":        a.handleReport,
		"/api/elevate":       a.handleElevate,
		"/api/quit":          a.handleQuit,
		"/api/reset":         a.handleReset,
	}
	for p, h := range api {
		mux.HandleFunc(p, a.guard(h))
	}
	return a.hostCheck(mux)
}

// hostCheck захищає від DNS-rebinding: приймаються лише запити на 127.0.0.1 / localhost.
func (a *App) hostCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if i := strings.LastIndex(host, ":"); i >= 0 {
			host = host[:i]
		}
		if host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func (a *App) tokenOK(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(a.token)) == 1
}

// guard: API доступне лише сторінці програми (секретний токен у заголовку).
func (a *App) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.tokenOK(r.Header.Get("X-Token")) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20)).Decode(v)
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if !a.tokenOK(r.URL.Query().Get("t")) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `<meta charset="utf-8"><p style="font:16px sans-serif;padding:2em">Відкрийте LaptopCheck через файл LaptopCheck.exe — адреса з ключем доступу показана у вікні програми.</p>`)
		return
	}
	b, _ := webFS.ReadFile("web/index.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(b)
}

func (a *App) handleReportFile(w http.ResponseWriter, r *http.Request) {
	if !a.tokenOK(r.URL.Query().Get("t")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	name := filepath.Base(strings.TrimPrefix(r.URL.Path, "/reports/"))
	if name == "." || name == "/" || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(a.paths.Reports, name)
	if _, err := os.Stat(full); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, full)
}

// ------------------------------------------------------------------ стан

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	known := loadKnownModels(a.paths)
	running := map[string]any{
		"cpu": a.cpu.Status(), "ram": a.ram.Status(), "disk": a.disk.Status(),
		"battery": a.bat.Status(), "net": a.net.Status(), "heavy": a.heavyRunning(),
	}
	history := a.History()
	a.mu.Lock()
	s := a.sess
	findings := Analyze(s, known, history...)
	sum := Summarize(s, findings)
	var manufacturer, serial string
	if raw, ok := s.Data["security"]; ok {
		var d map[string]any
		_ = json.Unmarshal(raw, &d)
		ids := obj(d["ids"])
		manufacturer = str(ids["manufacturer"])
		serial = primarySerial(ids)
	} else if raw, ok := s.Data["system"]; ok {
		var d map[string]any
		_ = json.Unmarshal(raw, &d)
		manufacturer = str(path(d, "computer", "manufacturer"))
	}
	wName, wURL := warrantyPage(manufacturer)
	state := map[string]any{
		"version":   appVersion,
		"demo":      a.demo,
		"admin":     a.admin,
		"paths":     map[string]any{"data": a.paths.Data, "reports": a.paths.Reports, "fallback": a.paths.Fallback},
		"session":   s,
		"findings":  findings,
		"summary":   sum,
		"busy":      a.busyList(),
		"cpu":       running["cpu"],
		"running":   running,
		"history":   history,
		"catalog":   manualCatalog,
		"warranty":  map[string]string{"name": wName, "url": wURL, "manufacturer": manufacturer},
		"serial":    serial,
		"knownFile": len(known) > 0,
	}
	a.mu.Unlock()
	writeJSON(w, state)
}

func (a *App) handleStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode    string `json:"mode"`
		Consent bool   `json:"consent"`
	}
	if readJSON(r, &req) != nil || !req.Consent {
		http.Error(w, "потрібна згода", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	a.sess.Consent = true
	if req.Mode == "full" || a.sess.Mode == "" {
		a.sess.Mode = req.Mode
	}
	a.saveLocked()
	a.mu.Unlock()
	if req.Mode == "full" {
		a.Collect(fullModules)
	} else {
		a.Collect(quickModules)
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleCollect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Modules []string `json:"modules"`
	}
	if readJSON(r, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var ok []string
	for _, m := range req.Modules {
		for _, k := range fullModules {
			if m == k {
				ok = append(ok, m)
			}
		}
	}
	a.Collect(ok)
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleManual(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key    string `json:"key"`
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if readJSON(r, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	valid := false
	for _, m := range manualCatalog {
		if m.Key == req.Key {
			valid = true
		}
	}
	if !valid {
		http.Error(w, "unknown key", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	if req.Status == "" {
		delete(a.sess.Manual, req.Key)
	} else {
		a.sess.Manual[req.Key] = ManualMark{Status: req.Status, Note: limit(req.Note, 500), Time: time.Now()}
	}
	a.saveLocked()
	a.mu.Unlock()
	writeJSON(w, map[string]any{"ok": true})
}

func limit(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

func (a *App) handleDeclared(w http.ResponseWriter, r *http.Request) {
	var req map[string]string
	if readJSON(r, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	a.sess.Declared = map[string]string{}
	for _, k := range []string{"model", "cpu", "gpu", "ram", "storage", "screen"} {
		if v := limit(req[k], 120); v != "" {
			a.sess.Declared[k] = v
		}
	}
	a.saveLocked()
	a.mu.Unlock()
	writeJSON(w, map[string]any{"ok": true})
}

// ------------------------------------------------------------------ тести CPU / GPU

func (a *App) consentGiven() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sess.Consent
}

func (a *App) handleCPUStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Seconds  int  `json:"seconds"`
		Combined bool `json:"combined"`
	}
	_ = readJSON(r, &req)
	if !a.consentGiven() {
		http.Error(w, "спершу підтвердьте правила перевірки", http.StatusBadRequest)
		return
	}
	if req.Seconds < 10 || req.Seconds > 3600 {
		req.Seconds = 120
	}
	if h := a.heavyRunning(); h != "" {
		http.Error(w, "зараз виконується інший тест ("+testName(h)+")", http.StatusConflict)
		return
	}
	release := a.sampler.Hold()
	a.markRunning("cpu")
	started := a.cpu.Start(a.ctx, req.Seconds, func(res map[string]any) {
		release()
		res["combined"] = req.Combined
		st, _ := res["started"].(time.Time)
		res["thermal"] = thermalStats(a.sampler.Window(st, time.Now()))
		a.clearRunning("cpu")
		res["events"] = a.EventsSince(st)
		a.setTest("cpu", res)
	})
	if !started {
		release()
		http.Error(w, "тест уже виконується", http.StatusConflict)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleCPUStop(w http.ResponseWriter, r *http.Request) {
	a.cpu.Stop()
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleCPUStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, a.cpu.Status())
}

var gpuState struct {
	started time.Time
	release func()
}

func (a *App) handleGPUBegin(w http.ResponseWriter, r *http.Request) {
	if !a.consentGiven() {
		http.Error(w, "спершу підтвердьте правила перевірки", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	if gpuState.release != nil {
		gpuState.release()
	}
	a.mu.Unlock()
	rel := a.sampler.Hold()
	a.markRunning("gpu")
	a.mu.Lock()
	gpuState.started = time.Now()
	gpuState.release = rel
	a.mu.Unlock()
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleGPUEnd(w http.ResponseWriter, r *http.Request) {
	var res map[string]any
	if readJSON(r, &res) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	st := gpuState.started
	if gpuState.release != nil {
		gpuState.release()
		gpuState.release = nil
	}
	a.mu.Unlock()
	a.clearRunning("gpu")
	if !st.IsZero() {
		res["thermal"] = thermalStats(a.sampler.Window(st, time.Now()))
	}
	a.setTest("gpu", res)
	if !st.IsZero() {
		// Журнал подій за час тесту перевіряємо у фоні (кілька секунд).
		go func() {
			res["events"] = a.EventsSince(st)
			a.setTest("gpu", res)
		}()
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string         `json:"name"`
		Result map[string]any `json:"result"`
	}
	if readJSON(r, &req) != nil || !allowedTests[req.Name] {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	req.Result["time"] = time.Now()
	a.setTest(req.Name, req.Result)
	writeJSON(w, map[string]any{"ok": true})
}

// ------------------------------------------------------------------ датчики та порти

func (a *App) handleSensors(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	writeJSON(w, map[string]any{"samples": a.sampler.Since(since), "now": time.Now().UnixMilli()})
}

func (a *App) handlePorts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(a.ctx, 40*time.Second)
	defer cancel()
	raw, err := runScript(ctx, a.paths, "ports", nil)
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(raw)
}

// ------------------------------------------------------------------ звіт, адміністратор, вихід

func (a *App) handleReport(w http.ResponseWriter, r *http.Request) {
	rf, err := a.GenerateReport()
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, rf)
}

func (a *App) handleElevate(w http.ResponseWriter, r *http.Request) {
	if err := elevate(a.paths); err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true})
	go func() {
		time.Sleep(700 * time.Millisecond)
		a.Quit()
	}()
}

func (a *App) handleQuit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true})
	go func() {
		time.Sleep(500 * time.Millisecond)
		a.Quit()
	}()
}

func (a *App) handleReset(w http.ResponseWriter, r *http.Request) {
	if a.heavyRunning() != "" {
		http.Error(w, "дочекайтеся завершення тесту", http.StatusConflict)
		return
	}
	a.Reset()
	writeJSON(w, map[string]any{"ok": true})
}

// ------------------------------------------------------------------ пам'ять, диск, батарея, мережа

func testName(t string) string {
	if n, ok := map[string]string{"cpu": "процесор", "gpu": "відеокарта", "ram": "оперативна пам'ять",
		"disk": "сканування диска", "battery": "розряд батареї"}[t]; ok {
		return n
	}
	return t
}

func (a *App) handleRAMStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Passes  int `json:"passes"`
		Minutes int `json:"minutes"`
	}
	_ = readJSON(r, &req)
	if !a.consentGiven() {
		http.Error(w, "спершу підтвердьте правила перевірки", http.StatusBadRequest)
		return
	}
	if h := a.heavyRunning(); h != "" {
		http.Error(w, "зараз виконується інший тест ("+testName(h)+")", http.StatusConflict)
		return
	}
	if req.Passes < 0 || req.Passes > 20 {
		req.Passes = 1
	}
	if req.Minutes < 1 || req.Minutes > 240 {
		req.Minutes = 60
	}
	a.markRunning("ram")
	err := a.ram.Start(a.ctx, req.Passes, time.Duration(req.Minutes)*time.Minute, func(res map[string]any) {
		a.clearRunning("ram")
		if st, ok := res["started"].(time.Time); ok {
			res["events"] = a.EventsSince(st)
		}
		a.setTest("ram", res)
	})
	if err != nil {
		a.clearRunning("ram")
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleDiskStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Disk int    `json:"disk"`
		Mode string `json:"mode"`
	}
	if readJSON(r, &req) != nil || req.Disk < 0 || req.Disk > 63 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !a.consentGiven() {
		http.Error(w, "спершу підтвердьте правила перевірки", http.StatusBadRequest)
		return
	}
	if h := a.heavyRunning(); h != "" {
		http.Error(w, "зараз виконується інший тест ("+testName(h)+")", http.StatusConflict)
		return
	}
	a.markRunning("disk")
	err := a.disk.Start(a.ctx, req.Disk, req.Mode, func(res map[string]any) {
		a.clearRunning("disk")
		if st, ok := res["started"].(time.Time); ok {
			res["events"] = a.EventsSince(st)
		}
		a.setTest(fmt.Sprintf("disk%d", req.Disk), res)
	})
	if err != nil {
		a.clearRunning("disk")
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleBatteryStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Minutes int `json:"minutes"`
	}
	_ = readJSON(r, &req)
	if !a.consentGiven() {
		http.Error(w, "спершу підтвердьте правила перевірки", http.StatusBadRequest)
		return
	}
	if h := a.heavyRunning(); h != "" {
		http.Error(w, "зараз виконується інший тест ("+testName(h)+")", http.StatusConflict)
		return
	}
	if req.Minutes < 3 || req.Minutes > 60 {
		req.Minutes = 10
	}
	err := a.bat.Start(a, req.Minutes, func(res map[string]any) {
		a.clearRunning("battery")
		full, design := a.batteryCapacity()
		batteryAnalysis(res, full, design)
		a.setTest("battery", res)
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// batteryCapacity бере повну та паспортну ємність з даних модуля батареї.
func (a *App) batteryCapacity() (full, design float64) {
	a.mu.Lock()
	raw := a.sess.Data["battery"]
	a.mu.Unlock()
	var d map[string]any
	if json.Unmarshal(raw, &d) != nil {
		return 0, 0
	}
	for _, b := range arr(d["wmi"]) {
		m := obj(b)
		if f := num(m["full"]); f > 0 {
			return f, num(m["design"])
		}
	}
	for _, b := range arr(path(d, "report", "batteries")) {
		m := obj(b)
		if f := num(m["full"]); f > 0 {
			return f, num(m["design"])
		}
	}
	return 0, 0
}

func (a *App) handleNetStart(w http.ResponseWriter, r *http.Request) {
	if !a.net.Start(a.ctx, func(res map[string]any) { a.setTest("net", res) }) {
		http.Error(w, "тест уже виконується", http.StatusConflict)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
