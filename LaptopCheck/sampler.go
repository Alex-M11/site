package main

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// SensorSummary — підсумок моніторингу за всю сесію (потрапляє у звіт).
type SensorSummary struct {
	Samples          int     `json:"samples"`
	MaxZoneC         float64 `json:"maxZoneC"`
	MaxZoneName      string  `json:"maxZoneName"`
	MaxLimitPct      float64 `json:"maxLimitPct"`
	MinPerfUnderLoad float64 `json:"minPerfUnderLoad"`
	PowerTransitions int     `json:"powerTransitions"`
	HasZones         bool    `json:"hasZones"`
	HasPerf          bool    `json:"hasPerf"`
}

// Sampler опитує датчики, поки ними хтось користується (сторінка температур або тест).
type Sampler struct {
	app *App

	mu        sync.Mutex
	running   bool
	cancel    context.CancelFunc
	lastUse   time.Time
	holds     int
	samples   []map[string]any
	lastPower *bool
}

func NewSampler(a *App) *Sampler { return &Sampler{app: a} }

// Hold утримує опитування активним (на час тесту); повертає функцію звільнення.
func (s *Sampler) Hold() func() {
	s.mu.Lock()
	s.holds++
	s.mu.Unlock()
	s.Touch()
	return func() {
		s.mu.Lock()
		s.holds--
		s.lastUse = time.Now()
		s.mu.Unlock()
	}
}

// Touch запускає опитування, якщо воно ще не працює.
func (s *Sampler) Touch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastUse = time.Now()
	if s.running {
		return
	}
	ctx, cancel := context.WithCancel(s.app.ctx)
	s.cancel = cancel
	s.running = true
	err := startSensorProcess(ctx, s.app.paths, s.onLine)
	if err != nil {
		s.running = false
		cancel()
		return
	}
	go s.watchdog(ctx)
}

func (s *Sampler) watchdog(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.mu.Lock()
			idle := s.holds == 0 && time.Since(s.lastUse) > 90*time.Second
			s.mu.Unlock()
			if idle {
				s.Stop()
				return
			}
		}
	}
}

func (s *Sampler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	s.running = false
}

func (s *Sampler) onLine(line []byte) {
	var m map[string]any
	if json.Unmarshal(line, &m) != nil {
		return
	}
	now := time.Now()
	m["t"] = now.UnixMilli()

	s.mu.Lock()
	s.samples = append(s.samples, m)
	if len(s.samples) > 2400 {
		s.samples = s.samples[len(s.samples)-2400:]
	}
	var powerChanged bool
	if bat := obj(m["bat"]); bat != nil {
		on := boolv(bat["online"])
		if s.lastPower != nil && *s.lastPower != on {
			powerChanged = true
		}
		s.lastPower = &on
	}
	s.mu.Unlock()

	a := s.app
	a.mu.Lock()
	sum := &a.sess.Sensors
	sum.Samples++
	for _, z := range arr(m["zones"]) {
		zm := obj(z)
		c, ok := numOK(zm["c"])
		if !ok || c <= 0 || c > 150 {
			continue
		}
		sum.HasZones = true
		if c > sum.MaxZoneC {
			sum.MaxZoneC = c
			sum.MaxZoneName = str(zm["name"])
		}
	}
	if lim, ok := numOK(m["limit"]); ok {
		sum.HasPerf = true
		if lim > sum.MaxLimitPct {
			sum.MaxLimitPct = lim
		}
	}
	if perf, ok := numOK(m["perf"]); ok && num(m["util"]) > 80 {
		if sum.MinPerfUnderLoad == 0 || perf < sum.MinPerfUnderLoad {
			sum.MinPerfUnderLoad = perf
		}
	}
	if powerChanged {
		sum.PowerTransitions++
	}
	a.mu.Unlock()
}

// Since повертає зразки, новіші за вказаний час (мс Unix).
func (s *Sampler) Since(ms int64) []map[string]any {
	s.Touch()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for _, m := range s.samples {
		if int64(num(m["t"])) > ms {
			out = append(out, m)
		}
	}
	if len(out) > 600 {
		out = out[len(out)-600:]
	}
	return out
}

// Window повертає зразки в інтервалі часу (для підсумку тесту).
func (s *Sampler) Window(from, to time.Time) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for _, m := range s.samples {
		t := int64(num(m["t"]))
		if t >= from.UnixMilli() && t <= to.UnixMilli() {
			out = append(out, m)
		}
	}
	return out
}

// thermalStats рахує максимум температури та ознаки тротлінгу у вибірці.
func thermalStats(samples []map[string]any) map[string]any {
	maxC := 0.0
	maxLimit := 0.0
	minPerf := 0.0
	hasZones, hasPerf := false, false
	for _, m := range samples {
		for _, z := range arr(m["zones"]) {
			if c, ok := numOK(obj(z)["c"]); ok && c > 0 && c < 150 {
				hasZones = true
				if c > maxC {
					maxC = c
				}
			}
		}
		if l, ok := numOK(m["limit"]); ok {
			hasPerf = true
			if l > maxLimit {
				maxLimit = l
			}
		}
		if p, ok := numOK(m["perf"]); ok && num(m["util"]) > 80 {
			if minPerf == 0 || p < minPerf {
				minPerf = p
			}
		}
	}
	res := map[string]any{"samples": len(samples)}
	if hasZones {
		res["maxZoneC"] = maxC
	}
	if hasPerf {
		res["maxLimitPct"] = maxLimit
		res["minPerfUnderLoad"] = minPerf
	}
	return res
}
