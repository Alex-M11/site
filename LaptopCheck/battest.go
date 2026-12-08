package main

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"
)

// BatteryTest — контрольований тест розряду батареї під помірним навантаженням.
// Користувач від'єднує зарядний пристрій; програма фіксує фактичне споживання (мВт),
// зменшення ємності (мВт·год), стрибки відсотка заряду та узгодженість показників контролера.
// Нічого в налаштуваннях живлення Windows не змінюється.
type BatteryTest struct {
	mu        sync.Mutex
	running   bool
	cancel    context.CancelFunc
	phase     string // waiting | running
	started   time.Time
	runStart  time.Time
	planned   time.Duration
	startPct  float64
	startMWh  float64
	lastPct   float64
	lastMWh   float64
	rates     []float64
	pctSeries []float64
	jumps     []map[string]any
	reconnect bool
	lowStop   bool
	finished  bool // тест завершився сам (за часом), а не зупинений користувачем
}

func (b *BatteryTest) Running() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.running
}

func (b *BatteryTest) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cancel != nil {
		b.cancel()
	}
}

// Start: minutes — тривалість розряду після від'єднання зарядного пристрою.
func (b *BatteryTest) Start(a *App, minutes int, onDone func(map[string]any)) error {
	b.mu.Lock()
	if b.running {
		b.mu.Unlock()
		return fmt.Errorf("тест батареї вже виконується")
	}
	planned := time.Duration(minutes) * time.Minute
	if isDemo {
		planned /= 20 // у демо-режимі тест прискорено
	}
	ctx, cancel := context.WithTimeout(a.ctx, planned+10*time.Minute)
	b.running, b.cancel, b.phase = true, cancel, "waiting"
	b.started, b.runStart = time.Now(), time.Time{}
	b.planned = planned
	b.startPct, b.startMWh, b.lastPct, b.lastMWh = 0, 0, 0, 0
	b.rates, b.pctSeries, b.jumps = nil, nil, nil
	b.reconnect, b.lowStop, b.finished = false, false, false
	b.mu.Unlock()

	release := a.sampler.Hold()
	demoUnplug(true)
	go func() {
		defer release()
		defer demoUnplug(false)
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		var lastT int64
		for {
			select {
			case <-ctx.Done():
				b.mu.Lock()
				userStop := ctx.Err() == context.Canceled && !b.finished && !b.reconnect && !b.lowStop
				b.mu.Unlock()
				res := b.result(userStop)
				cancel()
				b.mu.Lock()
				b.running = false
				b.mu.Unlock()
				onDone(res)
				return
			case <-tick.C:
			}
			a.sampler.Touch()
			for _, m := range a.sampler.Since(lastT) {
				lastT = int64(num(m["t"]))
				if b.sample(a, m) {
					cancel()
				}
			}
		}
	}()
	return nil
}

// sample обробляє один зразок датчиків; повертає true, якщо тест треба завершити.
func (b *BatteryTest) sample(a *App, m map[string]any) bool {
	bat := obj(m["bat"])
	if bat == nil {
		return false
	}
	online := boolv(bat["online"])
	pct, hasPct := numOK(m["batPct"])
	mwh, hasMWh := numOK(bat["remaining"])
	rate := num(bat["dischargeRate"])
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.phase {
	case "waiting":
		if !online {
			b.phase = "running"
			b.runStart = time.Now()
			b.startPct, b.startMWh = pct, mwh
			b.lastPct, b.lastMWh = pct, mwh
			a.markRunning("battery")
		} else if time.Since(b.started) > 10*time.Minute {
			return true
		}
		return false
	case "running":
		if online {
			b.reconnect = true
			return true
		}
		if rate > 0 {
			b.rates = append(b.rates, rate)
		}
		if hasPct {
			b.pctSeries = append(b.pctSeries, pct)
			if b.lastPct-pct >= 4 {
				b.jumps = append(b.jumps, map[string]any{"from": b.lastPct, "to": pct, "afterSec": math.Round(time.Since(b.runStart).Seconds())})
			}
			b.lastPct = pct
			if pct <= 7 {
				b.lowStop = true
				return true
			}
		}
		if hasMWh {
			b.lastMWh = mwh
		}
		if time.Since(b.runStart) >= b.planned {
			b.finished = true
			return true
		}
		return false
	}
	return false
}

func (b *BatteryTest) result(stopped bool) map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	res := map[string]any{
		"started":   b.started,
		"planned":   b.planned.Seconds(),
		"stopped":   stopped,
		"reconnect": b.reconnect,
		"lowStop":   b.lowStop,
		"jumps":     b.jumps,
	}
	if b.jumps == nil {
		res["jumps"] = []map[string]any{}
	}
	if b.phase != "running" {
		res["notUnplugged"] = true
		res["completed"] = false
		return res
	}
	dur := time.Since(b.runStart)
	res["seconds"] = math.Round(dur.Seconds())
	res["completed"] = b.finished
	res["startPct"], res["endPct"] = b.startPct, b.lastPct
	res["startMWh"], res["endMWh"] = b.startMWh, b.lastMWh
	res["pctDrop"] = math.Round((b.startPct-b.lastPct)*10) / 10
	res["mwhDrop"] = math.Round(b.startMWh - b.lastMWh)
	avgMW := avg(b.rates)
	if avgMW == 0 && dur.Hours() > 0 && b.startMWh > b.lastMWh {
		avgMW = (b.startMWh - b.lastMWh) / dur.Hours()
	}
	res["avgW"] = math.Round(avgMW/100) / 10
	res["pctSeries"] = downsample(b.pctSeries, 120)
	return res
}

func (b *BatteryTest) Status() map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.running {
		return map[string]any{"running": false}
	}
	st := map[string]any{"running": true, "phase": b.phase, "planned": b.planned.Seconds()}
	if b.phase == "running" {
		st["elapsed"] = math.Round(time.Since(b.runStart).Seconds())
		st["startPct"], st["pct"] = b.startPct, b.lastPct
		st["mwhDrop"] = math.Round(b.startMWh - b.lastMWh)
		if n := len(b.rates); n > 0 {
			st["nowW"] = math.Round(b.rates[n-1]/100) / 10
			st["avgW"] = math.Round(avg(b.rates)/100) / 10
		}
	} else {
		st["waiting"] = math.Round(time.Since(b.started).Seconds())
	}
	return st
}

// batteryAnalysis доповнює результат розрахунками з даними про ємність батареї.
func batteryAnalysis(res map[string]any, fullMWh, designMWh float64) {
	avgW := num(res["avgW"])
	if fullMWh > 0 && avgW > 0 {
		res["estRuntimeMin"] = math.Round(fullMWh / 1000 / avgW * 60)
	}
	pctDrop := num(res["pctDrop"])
	mwhDrop := num(res["mwhDrop"])
	if fullMWh > 0 && mwhDrop > 0 && pctDrop > 0 {
		byCapacity := mwhDrop / fullMWh * 100
		res["pctByCapacity"] = math.Round(byCapacity*10) / 10
		res["mismatch"] = math.Round(math.Abs(byCapacity-pctDrop)*10) / 10
	}
	if designMWh > 0 {
		res["designMWh"] = designMWh
	}
	if fullMWh > 0 {
		res["fullMWh"] = fullMWh
	}
}
