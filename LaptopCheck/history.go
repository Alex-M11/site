package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// HistoryEntry — стислий знімок попередньої перевірки того самого ноутбука
// (з архіву session-*.old.json на флешці). Дозволяє помітити заміну компонентів
// та «скручені» лічильники SMART / батареї.
type HistoryEntry struct {
	ID            string     `json:"id"`
	Date          time.Time  `json:"date"`
	Serial        string     `json:"serial"`
	UUID          string     `json:"uuid"`
	CPU           string     `json:"cpu"`
	RAMBytes      float64    `json:"ramBytes"`
	Disks         []HistDisk `json:"disks"`
	BatteryFull   float64    `json:"batteryFull"`
	BatteryCycles float64    `json:"batteryCycles"`
	Crit          int        `json:"crit"`
	Warn          int        `json:"warn"`
}

type HistDisk struct {
	Model        string  `json:"model"`
	Serial       string  `json:"serial"`
	PowerOnHours float64 `json:"powerOnHours"`
	Written      float64 `json:"written"`
}

func sessData(s *Session, m string) map[string]any {
	var v map[string]any
	if raw, ok := s.Data[m]; ok {
		_ = json.Unmarshal(raw, &v)
	}
	return v
}

func snapshot(s *Session) HistoryEntry {
	h := HistoryEntry{ID: s.ID, Date: s.Started}
	if sec := sessData(s, "security"); sec != nil {
		ids := obj(sec["ids"])
		h.Serial = strings.ToUpper(primarySerial(ids))
		h.UUID = strings.ToUpper(str(ids["uuid"]))
	}
	if sys := sessData(s, "system"); sys != nil {
		for _, m := range arr(sys["memory"]) {
			h.RAMBytes += num(obj(m)["capacity"])
		}
		if cpus := arr(sys["cpu"]); len(cpus) > 0 {
			h.CPU = str(obj(cpus[0])["name"])
		}
	}
	if st := sessData(s, "storage"); st != nil {
		smart := obj(st["smart"])
		for _, d := range arr(st["disks"]) {
			dm := obj(d)
			if boolv(dm["isLaunchDisk"]) || strings.EqualFold(str(dm["busType"]), "USB") || str(dm["serial"]) == "" {
				continue
			}
			sm := obj(smart[str(dm["number"])])
			w := num(sm["bytesWritten"])
			if w == 0 {
				w = num(sm["lbasWritten"]) * 512
			}
			h.Disks = append(h.Disks, HistDisk{Model: str(dm["model"]), Serial: str(dm["serial"]), PowerOnHours: num(sm["powerOnHours"]), Written: w})
		}
	}
	if bd := sessData(s, "battery"); bd != nil {
		for _, b := range batteryFromData(bd) {
			h.BatteryFull, h.BatteryCycles = b.Full, b.Cycles
			break
		}
	}
	return h
}

var histCache struct {
	sync.Mutex
	key  string
	list []HistoryEntry
}

// History повертає попередні перевірки цього ж ноутбука (за серійним номером або UUID), від старих до нових.
func (a *App) History() []HistoryEntry {
	a.mu.Lock()
	cur := snapshot(a.sess)
	curID := a.sess.ID
	a.mu.Unlock()
	if cur.Serial == "" && !validUUID(cur.UUID) {
		return []HistoryEntry{}
	}
	files, _ := filepath.Glob(filepath.Join(a.paths.Data, "session-*.old.json"))
	key := cur.Serial + "|" + cur.UUID + "|" + curID
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil {
			key += "|" + f + fi.ModTime().String()
		}
	}
	histCache.Lock()
	defer histCache.Unlock()
	if histCache.key == key && histCache.list != nil {
		return histCache.list
	}
	out := []HistoryEntry{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s Session
		if json.Unmarshal(b, &s) != nil || s.ID == curID || s.Data == nil {
			continue
		}
		h := snapshot(&s)
		match := (cur.Serial != "" && h.Serial == cur.Serial) || (cur.Serial == "" && cur.UUID != "" && h.UUID == cur.UUID)
		if !match {
			continue
		}
		f := Analyze(&s, nil)
		for _, x := range f {
			switch x.Sev {
			case "crit":
				h.Crit++
			case "warn":
				h.Warn++
			}
		}
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	if len(out) > 10 {
		out = out[len(out)-10:]
	}
	histCache.key, histCache.list = key, out
	return out
}

func currentYear() int { return time.Now().Year() }

func validUUID(u string) bool {
	t := strings.Trim(strings.ToUpper(u), "-0F")
	return len(u) >= 32 && strings.Trim(t, "-") != ""
}
