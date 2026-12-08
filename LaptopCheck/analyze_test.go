package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sessionWith(data map[string]string) *Session {
	s := newSession()
	for k, v := range data {
		s.Data[k] = json.RawMessage(v)
	}
	return s
}

func has(f []Finding, sev, substr string) bool {
	for _, x := range f {
		if x.Sev == sev && strings.Contains(x.Title, substr) {
			return true
		}
	}
	return false
}

func TestNVMeParse(t *testing.T) {
	b := make([]byte, 512)
	b[0] = 0x04 // надійність знижена
	binary.LittleEndian.PutUint16(b[1:], 273+45)
	b[3], b[4], b[5] = 100, 10, 93
	binary.LittleEndian.PutUint64(b[48:], 2_000_000) // 1.024 ТБ записано
	binary.LittleEndian.PutUint64(b[128:], 5000)
	binary.LittleEndian.PutUint64(b[160:], 3)
	r := parseNVMeHealth(b)
	if r["temperature"] != 45 || r["percentageUsed"] != 93 || r["powerOnHours"] != float64(5000) {
		t.Fatalf("bad parse: %v", r)
	}
	if r["bytesWritten"] != float64(2_000_000)*512000 {
		t.Fatalf("bytes written: %v", r["bytesWritten"])
	}
	r["ok"] = true
	raw, _ := json.Marshal(map[string]any{"disks": []any{map[string]any{"number": 0, "model": "X", "size": 512e9, "busType": "NVMe", "health": "Healthy"}}, "smart": map[string]any{"0": r}})
	f := Analyze(sessionWith(map[string]string{"storage": string(raw)}), nil)
	if !has(f, "crit", "критичне попередження NVMe") || !has(f, "crit", "ресурс використано на 93%") || !has(f, "warn", "помилок носія") {
		t.Fatalf("findings: %+v", f)
	}
}

func TestATAParse(t *testing.T) {
	b := make([]byte, 512)
	put := func(i, id int, cur byte, raw uint64) {
		e := b[2+i*12:]
		e[0] = byte(id)
		e[3] = cur
		for k := 0; k < 6; k++ {
			e[5+k] = byte(raw >> (8 * k))
		}
	}
	put(0, 5, 100, 12)
	put(1, 9, 90, 15000)
	put(2, 194, 100, 0x00280033) // 0x33 = 51 °C
	put(3, 197, 100, 2)
	r := parseATASmart(b)
	if r["reallocated"] != float64(12) || r["powerOnHours"] != float64(15000) || r["temperature"] != float64(51) || r["pending"] != float64(2) {
		t.Fatalf("bad parse: %v", r)
	}
}

func TestBatteryAndSerials(t *testing.T) {
	s := sessionWith(map[string]string{
		"battery":  `{"win32":[{"charge":50}],"wmi":[{"design":60000,"full":48000,"cycles":900,"status":{"powerOnline":true,"charging":false}}]}`,
		"security": `{"ids":{"biosSerial":"To be filled by O.E.M.","productSerial":"","enclosureSerial":"Default string"},"tpm":{"devices":[]},"management":{"autopilot":{"tenantDomain":"contoso.com"}}}`,
	})
	f := Analyze(s, nil)
	if !has(f, "warn", "знос 20%") {
		t.Errorf("battery wear 20%% expected: %+v", f)
	}
	if !has(f, "warn", "900 циклів") {
		t.Errorf("cycles warning expected")
	}
	if !has(f, "info", "не заряджається") {
		t.Errorf("not charging info expected")
	}
	if !has(f, "warn", "Серійний номер у BIOS/UEFI відсутній") {
		t.Errorf("serial warning expected")
	}
	if !has(f, "crit", "Autopilot") {
		t.Errorf("autopilot crit expected")
	}
	sum := Summarize(s, f)
	if sum.Risk != "high" || sum.Score > 59 {
		t.Errorf("summary: %+v", sum)
	}
}

func TestDeclaredComparison(t *testing.T) {
	s := sessionWith(map[string]string{
		"system": `{"computer":{"manufacturer":"ASUSTeK","model":"TUF Gaming F15 FX506HC","totalPhysicalMemory":16000000000},
		  "cpu":[{"name":"11th Gen Intel(R) Core(TM) i5-11400H @ 2.70GHz"}],
		  "gpu":[{"name":"NVIDIA GeForce RTX 3050 Laptop GPU","vram":4294967296,"hRes":1920,"vRes":1080,"refresh":60}],
		  "memory":[{"capacity":8589934592},{"capacity":8589934592}]}`,
	})
	s.Declared = map[string]string{"cpu": "i7-11800H", "gpu": "RTX 3050 4GB", "ram": "16", "screen": "1920x1080 144Hz", "model": "FX506HC"}
	f := Analyze(s, nil)
	if !has(f, "warn", "Процесор не відповідає") || !has(f, "ok", "Відеокарта відповідає") || !has(f, "ok", "Оперативна пам'ять відповідає") || !has(f, "ok", "Модель відповідає") {
		t.Fatalf("declared: %+v", f)
	}
	if !has(f, "info", "Поточна частота оновлення 60 Гц") {
		t.Fatalf("refresh info expected")
	}
	known := []KnownModel{{Match: "FX506HC", CPU: []string{"i5-11400H", "i7-11800H"}, GPU: []string{"RTX 3050"}}}
	if f := Analyze(s, known); !has(f, "ok", "відповідає відомим") {
		t.Fatalf("known models: %+v", f)
	}
}

func TestWarrantyPage(t *testing.T) {
	cases := map[string]string{"HP": "HP", "Hewlett-Packard": "HP", "LENOVO": "Lenovo", "Micro-Star International Co., Ltd.": "MSI", "ASUSTeK COMPUTER INC.": "ASUS", "Shpak Ltd": ""}
	for in, want := range cases {
		if got, _ := warrantyPage(in); got != want {
			t.Errorf("%s: got %q want %q", in, got, want)
		}
	}
}

func TestScriptsBuild(t *testing.T) {
	for _, n := range []string{"system", "storage", "battery", "security", "events", "peripherals", "ports", "sensors", "network", "winhealth"} {
		s, err := buildScript(n, map[string]string{"tmp": `E:\it's`})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(s, `$P_tmp = 'E:\it''s'`) {
			t.Fatalf("param quoting broken in %s", n)
		}
		for i, r := range s {
			if r > 127 {
				t.Fatalf("script %s must be ASCII-only (offset %d)", n, i)
			}
		}
	}
}

func TestCPUWorkDeterministic(t *testing.T) {
	buf := make([]uint64, 1<<15)
	a := cpuWork(5, buf)
	b := cpuWork(5, make([]uint64, 1<<15))
	if a != b || a == cpuWork(6, buf) {
		t.Fatal("cpuWork must be deterministic and seed-dependent")
	}
}

func TestWindowsHealthRules(t *testing.T) {
	s := sessionWith(map[string]string{"winhealth": `{"imageHealth":"Repairable","defender":{"realtime":true},
	  "software":[{"name":"ThrottleStop 9.5"},{"name":"AnyDesk"}],
	  "processes":[{"name":"xmrig","path":"C:\\Users\\u\\AppData\\xmrig.exe"}],
	  "tasks":[{"name":"AutoKMS","exec":"C:\\Windows\\AutoKMS\\AutoKMS.exe"}],
	  "profiles":[{"path":"C:\\Users\\a"},{"path":"C:\\Users\\b"}],
	  "threats":[{"name":"Trojan:Win32/X","success":false}]}`})
	f := Analyze(s, nil)
	for _, want := range [][2]string{{"crit", "майнінгу"}, {"warn", "неофіційної активації"}, {"info", "розгону"}, {"info", "віддаленого доступу"},
		{"warn", "пошкоджені системні файли"}, {"warn", "Defender виявляв загрози"}, {"info", "профілі користувачів"}} {
		if !has(f, want[0], want[1]) {
			t.Errorf("missing %v in %+v", want, f)
		}
	}
	clean := Analyze(sessionWith(map[string]string{"winhealth": `{"imageHealth":"Healthy","software":[{"name":"Google Chrome"},{"name":"Steam"}],"processes":[{"name":"explorer"}]}`}), nil)
	for _, x := range clean {
		if x.Sev == "warn" || x.Sev == "crit" {
			t.Errorf("false positive: %+v", x)
		}
	}
}

func TestNewTestRules(t *testing.T) {
	s := newSession()
	set := func(k, v string) { s.Tests[k] = json.RawMessage(v) }
	set("ram", `{"testedBytes":8589934592,"coveragePct":50,"passesCompleted":1,"errors":3,"bitMask":"0000000000000100","seconds":300}`)
	set("disk0", `{"disk":0,"mode":"quick","errors":2,"errorList":[{"offsetGB":12.5}],"slow":0,"verySlow":0,"readBytes":1e9,"coverage":100,"completed":true,"zones":[]}`)
	set("battery", `{"seconds":600,"startPct":80,"endPct":70,"mwhDrop":3600,"avgW":21.6,"estRuntimeMin":100,"jumps":[{"from":70,"to":62}],"pctDrop":10,"pctByCapacity":10,"mismatch":0}`)
	set("refresh", `{"measuredHz":60,"declaredHz":144}`)
	set("vram", `{"mb":1024,"passes":3,"mismatches":5}`)
	s.Unfinished = &RunningMarker{Test: "cpu+gpu", Started: time.Now()}
	f := Analyze(s, nil)
	for _, want := range [][2]string{{"crit", "Тест пам'яті: 3"}, {"crit", "Диск 0: 2"}, {"warn", "Різкий стрибок заряду"}, {"info", "автономність"},
		{"warn", "Екран працює на 60 Гц"}, {"crit", "відеопам'яті: 5"}, {"crit", "CPU + GPU"}} {
		if !has(f, want[0], want[1]) {
			t.Errorf("missing %v", want)
		}
	}
	sum := Summarize(s, f)
	if sum.Risk != "high" || sum.Score > 59 {
		t.Errorf("summary must flag high risk: %+v", sum)
	}
	for _, c := range sum.Coverage {
		if c.Title == "Сканування поверхні диска" && !c.Done {
			t.Error("disk* coverage wildcard broken")
		}
	}
}

func TestReplacementHeuristics(t *testing.T) {
	s := sessionWith(map[string]string{
		"system":  `{"monitors":[{"year":2019}],"memory":[{"slot":"A","capacity":8589934592,"manufacturer":"Samsung","part":"M471"},{"slot":"B","capacity":8589934592,"manufacturer":"Kingston","part":"KF432"}]}`,
		"storage": `{"disks":[{"number":0,"model":"New SSD","busType":"NVMe","serial":"X1"}],"smart":{"0":{"ok":true,"type":"nvme","powerOnHours":40}}}`,
	})
	f := Analyze(s, nil)
	if !has(f, "info", "різних виробників") || !has(f, "info", "майже новий") {
		t.Fatalf("replacement heuristics: %+v", f)
	}
}

func TestHistoryCounters(t *testing.T) {
	dir := t.TempDir()
	mk := func(id string, hours, cycles float64, started time.Time) *Session {
		s := sessionWith(map[string]string{
			"security": `{"ids":{"productSerial":"ABC12345XYZ","uuid":"4C4C4544-0042-3510-8052-B4C04F4A3232"}}`,
			"storage":  `{"disks":[{"number":0,"model":"SSD","busType":"NVMe","serial":"S1"}],"smart":{"0":{"powerOnHours":` + jsonNum(hours) + `}}}`,
			"battery":  `{"wmi":[{"design":50000,"full":45000,"cycles":` + jsonNum(cycles) + `}]}`,
		})
		s.ID, s.Started = id, started
		return s
	}
	old := mk("old", 5000, 400, time.Now().Add(-72*time.Hour))
	b, _ := json.Marshal(old)
	if err := os.WriteFile(filepath.Join(dir, "session-old.old.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &App{paths: &Paths{Data: dir}, sess: mk("cur", 120, 10, time.Now()), ctx: ctx}
	h := a.History()
	if len(h) != 1 || h[0].Disks[0].PowerOnHours != 5000 {
		t.Fatalf("history: %+v", h)
	}
	f := Analyze(a.sess, nil, h...)
	if !has(f, "crit", "Напрацювання диска") || !has(f, "warn", "циклів батареї зменшився") || !has(f, "info", "уже перевірявся") {
		t.Fatalf("history findings: %+v", f)
	}
}

func jsonNum(v float64) string { b, _ := json.Marshal(v); return string(b) }

func TestRAMTestDemo(t *testing.T) {
	r := &RAMTest{}
	done := make(chan map[string]any, 1)
	if err := r.Start(context.Background(), 1, time.Minute, func(m map[string]any) { done <- m }); err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-done:
		if res["errors"].(int64) != 0 || res["passesCompleted"].(int) != 1 || !res["completed"].(bool) {
			t.Fatalf("ram result: %+v", res)
		}
	case <-time.After(50 * time.Second):
		t.Fatal("RAM test timed out")
	}
}

func TestDiskScanDemo(t *testing.T) {
	d := &DiskScan{}
	done := make(chan map[string]any, 1)
	if err := d.Start(context.Background(), 0, "quick", func(m map[string]any) { done <- m }); err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-done:
		if res["errors"].(int) != 0 || res["blocks"].(int) != 1024 || !res["completed"].(bool) {
			t.Fatalf("scan result: %+v", res)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("disk scan timed out")
	}
}
