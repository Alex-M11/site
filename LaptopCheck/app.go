package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ManualMark — результат ручної перевірки, позначений користувачем.
type ManualMark struct {
	Status string    `json:"status"` // ok | minor | major | skip
	Note   string    `json:"note"`
	Time   time.Time `json:"time"`
}

// RunningMarker записується на флешку перед навантажувальним тестом.
// Якщо програма стартує й бачить незнятий маркер — тест перервався аварійно.
type RunningMarker struct {
	Test    string    `json:"test"`
	Started time.Time `json:"started"`
}

// Session — усі зібрані дані поточної перевірки. Зберігається у LaptopCheck\session.json.
type Session struct {
	ID         string                     `json:"id"`
	Hostname   string                     `json:"hostname"`
	Started    time.Time                  `json:"started"`
	Updated    time.Time                  `json:"updated"`
	Mode       string                     `json:"mode"` // quick | full
	Consent    bool                       `json:"consent"`
	Data       map[string]json.RawMessage `json:"data"`
	DataTime   map[string]time.Time       `json:"dataTime"`
	Errors     map[string]string          `json:"errors"`
	Manual     map[string]ManualMark      `json:"manual"`
	Declared   map[string]string          `json:"declared"`
	Tests      map[string]json.RawMessage `json:"tests"`
	Running    *RunningMarker             `json:"running,omitempty"`
	Unfinished *RunningMarker             `json:"unfinished,omitempty"`
	Sensors    SensorSummary              `json:"sensors"`
	Reports    []ReportFile               `json:"reports"`
}

type ReportFile struct {
	HTML    string    `json:"html"`
	PDF     string    `json:"pdf,omitempty"`
	Time    time.Time `json:"time"`
	PDFNote string    `json:"pdfNote,omitempty"`
}

func newSession() *Session {
	host, _ := os.Hostname()
	now := time.Now()
	return &Session{
		ID:       now.Format("20060102-150405"),
		Hostname: host,
		Started:  now,
		Updated:  now,
		Mode:     "",
		Data:     map[string]json.RawMessage{},
		DataTime: map[string]time.Time{},
		Errors:   map[string]string{},
		Manual:   map[string]ManualMark{},
		Declared: map[string]string{},
		Tests:    map[string]json.RawMessage{},
	}
}

// App — стан програми.
type App struct {
	paths *Paths
	token string
	port  int
	demo  bool

	mu      sync.Mutex
	sess    *Session
	busy    map[string]bool
	admin   bool
	quit    chan struct{}
	quitOne sync.Once
	keepUI  bool

	sampler *Sampler
	cpu     *CPUTest
	ram     *RAMTest
	disk    *DiskScan
	bat     *BatteryTest
	net     *NetTest
	ctx     context.Context
	cancel  context.CancelFunc
}

func NewApp(paths *Paths, token string, port int) *App {
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{
		paths:  paths,
		token:  token,
		port:   port,
		demo:   isDemo,
		busy:   map[string]bool{},
		quit:   make(chan struct{}),
		ctx:    ctx,
		cancel: cancel,
	}
	a.admin = isAdmin()
	a.sess = a.loadSession()
	a.sampler = NewSampler(a)
	a.cpu = &CPUTest{}
	a.ram = &RAMTest{}
	a.disk = &DiskScan{}
	a.bat = &BatteryTest{}
	a.net = &NetTest{}
	return a
}

func (a *App) sessionPath() string { return filepath.Join(a.paths.Data, "session.json") }

// loadSession відновлює незавершену перевірку цього ж ноутбука (якщо файл свіжий),
// інакше починає нову. Незнятий маркер тесту означає аварійне переривання.
func (a *App) loadSession() *Session {
	b, err := os.ReadFile(a.sessionPath())
	if err != nil {
		return newSession()
	}
	var s Session
	if json.Unmarshal(b, &s) != nil {
		return newSession()
	}
	host, _ := os.Hostname()
	if s.Hostname != host || time.Since(s.Updated) > 12*time.Hour {
		archive := filepath.Join(a.paths.Data, "session-"+s.ID+".old.json")
		_ = os.Rename(a.sessionPath(), archive)
		return newSession()
	}
	if s.Data == nil {
		s.Data = map[string]json.RawMessage{}
	}
	if s.DataTime == nil {
		s.DataTime = map[string]time.Time{}
	}
	if s.Errors == nil {
		s.Errors = map[string]string{}
	}
	if s.Manual == nil {
		s.Manual = map[string]ManualMark{}
	}
	if s.Declared == nil {
		s.Declared = map[string]string{}
	}
	if s.Tests == nil {
		s.Tests = map[string]json.RawMessage{}
	}
	if s.Running != nil {
		s.Unfinished = s.Running
		s.Running = nil
	}
	return &s
}

// saveLocked записує сесію на флешку. Викликати під a.mu.
func (a *App) saveLocked() {
	a.sess.Updated = time.Now()
	b, err := json.MarshalIndent(a.sess, "", " ")
	if err != nil {
		return
	}
	tmp := a.sessionPath() + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return
	}
	_, _ = f.Write(b)
	_ = f.Sync() // важливо: маркер тесту має опинитися на флешці до навантаження
	_ = f.Close()
	_ = os.Rename(tmp, a.sessionPath())
}

func (a *App) setData(module string, raw json.RawMessage, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.sess.Errors[module] = err.Error()
	} else {
		delete(a.sess.Errors, module)
		a.sess.Data[module] = raw
		a.sess.DataTime[module] = time.Now()
	}
	a.saveLocked()
}

func (a *App) setTest(name string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	a.mu.Lock()
	a.sess.Tests[name] = b
	a.saveLocked()
	a.mu.Unlock()
}

func (a *App) markRunning(test string) {
	a.mu.Lock()
	if r := a.sess.Running; r != nil && !hasPart(r.Test, test) {
		r.Test += "+" + test // одночасні тести (наприклад, CPU+GPU)
	} else if r == nil {
		a.sess.Running = &RunningMarker{Test: test, Started: time.Now()}
	}
	a.saveLocked()
	a.mu.Unlock()
}

func (a *App) clearRunning(test string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.sess.Running
	if r == nil || !hasPart(r.Test, test) {
		return
	}
	var rest []string
	for _, p := range strings.Split(r.Test, "+") {
		if p != test {
			rest = append(rest, p)
		}
	}
	if len(rest) == 0 {
		a.sess.Running = nil
	} else {
		r.Test = strings.Join(rest, "+")
	}
	a.saveLocked()
}

func hasPart(s, p string) bool {
	for _, x := range strings.Split(s, "+") {
		if x == p {
			return true
		}
	}
	return false
}

// Модулі автоматичного збору даних.
var quickModules = []string{"system", "storage", "battery", "security", "events", "winhealth"}
var fullModules = []string{"system", "storage", "battery", "security", "events", "winhealth", "peripherals", "network"}

// Collect запускає збір даних для модулів у фоні.
func (a *App) Collect(modules []string) {
	for _, m := range modules {
		a.mu.Lock()
		if a.busy[m] {
			a.mu.Unlock()
			continue
		}
		a.busy[m] = true
		a.mu.Unlock()
		go func(m string) {
			defer func() {
				if r := recover(); r != nil {
					a.setData(m, nil, fmt.Errorf("внутрішня помилка: %v", r))
				}
				a.mu.Lock()
				delete(a.busy, m)
				a.mu.Unlock()
			}()
			raw, err := a.collectModule(m)
			a.setData(m, raw, err)
		}(m)
	}
}

func (a *App) collectModule(m string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	params := map[string]string{"tmp": a.paths.Tmp, "drive": driveLetter(a.paths.ExeDir)}
	switch m {
	case "system", "battery", "security", "peripherals", "network", "winhealth":
		return runScript(ctx, a.paths, m, params)
	case "events":
		params["days"] = "30"
		return runScript(ctx, a.paths, "events", params)
	case "storage":
		raw, err := runScript(ctx, a.paths, "storage", params)
		if err != nil {
			return nil, err
		}
		return attachSMART(raw)
	}
	return nil, fmt.Errorf("невідомий модуль %q", m)
}

// attachSMART доповнює дані дисків SMART-даними, прочитаними напряму (лише читання).
func attachSMART(raw json.RawMessage) (json.RawMessage, error) {
	var st map[string]any
	if err := json.Unmarshal(raw, &st); err != nil {
		return raw, nil
	}
	disks, _ := st["disks"].([]any)
	smart := map[string]any{}
	for _, d := range disks {
		dm, _ := d.(map[string]any)
		if dm == nil {
			continue
		}
		n := int(num(dm["number"]))
		bus := strings.ToLower(str(dm["busType"]))
		smart[fmt.Sprint(n)] = readSMART(n, bus)
	}
	st["smart"] = smart
	return json.Marshal(st)
}

// EventsSince перевіряє системний журнал за час тесту (WHEA, аварійні вимкнення, збої драйвера відео).
func (a *App) EventsSince(t time.Time) map[string]any {
	ctx, cancel := context.WithTimeout(a.ctx, 90*time.Second)
	defer cancel()
	raw, err := runScript(ctx, a.paths, "events", map[string]string{"since": t.Add(-5 * time.Second).Format("2006-01-02T15:04:05")})
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func (a *App) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sess != nil && len(a.sess.Data)+len(a.sess.Manual)+len(a.sess.Tests) > 0 {
		b, _ := json.MarshalIndent(a.sess, "", " ")
		_ = os.WriteFile(filepath.Join(a.paths.Data, "session-"+a.sess.ID+".old.json"), b, 0o644)
	}
	a.sess = newSession()
	a.saveLocked()
}

func (a *App) Quit() { a.quitOne.Do(func() { close(a.quit) }) }

// heavyRunning повідомляє, який навантажувальний тест зараз виконується ("" — жоден).
func (a *App) heavyRunning() string {
	switch {
	case a.cpu.Running():
		return "cpu"
	case a.ram.Running():
		return "ram"
	case a.disk.Running():
		return "disk"
	case a.bat.Running():
		return "battery"
	}
	return ""
}

func (a *App) Shutdown() {
	a.cpu.Stop()
	a.ram.Stop()
	a.disk.Stop()
	a.bat.Stop()
	a.sampler.Stop()
	a.cancel()
	a.mu.Lock()
	a.sess.Running = nil
	a.saveLocked()
	a.mu.Unlock()
}

func (a *App) busyList() []string {
	out := []string{}
	for k := range a.busy {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func driveLetter(dir string) string {
	v := filepath.VolumeName(dir)
	if len(v) == 2 && v[1] == ':' {
		return strings.ToUpper(v[:1])
	}
	return ""
}

// ----- допоміжні функції для роботи з map[string]any з JSON -----

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case bool:
		if x {
			return 1
		}
	case string:
		var f float64
		if _, err := fmt.Sscan(strings.TrimSpace(x), &f); err == nil {
			return f
		}
	}
	return 0
}

// numOK повертає число та ознаку, що значення взагалі присутнє.
func numOK(v any) (float64, bool) {
	switch v.(type) {
	case nil:
		return 0, false
	case string:
		s := strings.TrimSpace(v.(string))
		if s == "" {
			return 0, false
		}
		var f float64
		if _, err := fmt.Sscan(s, &f); err != nil {
			return 0, false
		}
		return f, true
	}
	return num(v), true
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprint(int64(x))
		}
		return fmt.Sprint(x)
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func arr(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case map[string]any:
		return []any{x} // PowerShell іноді «розгортає» масив з одного елемента
	}
	return nil
}

func boolv(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "true" || s == "yes" || s == "1"
	}
	return false
}

func path(m map[string]any, keys ...string) any {
	var cur any = m
	for _, k := range keys {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[k]
	}
	return cur
}
