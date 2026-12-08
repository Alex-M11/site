package main

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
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
	for _, n := range []string{"system", "storage", "battery", "security", "events", "peripherals", "ports", "sensors"} {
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
