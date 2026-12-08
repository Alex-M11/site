//go:build !windows

// Демо-режим для розробки інтерфейсу на Linux/macOS: замість реальних даних Windows
// повертаються зразкові дані з папки demo/. Робоча збірка — тільки для Windows.
package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"sync/atomic"
	"syscall"
	"time"
)

// demoUnplugged імітує від'єднаний зарядний пристрій для демонстрації тесту батареї.
var demoUnplugged atomic.Int64

func demoUnplug(on bool) {
	if on {
		demoUnplugged.Store(time.Now().Add(3 * time.Second).UnixMilli())
	} else {
		demoUnplugged.Store(0)
	}
}

const isDemo = true

//go:embed demo/*.json
var demoFS embed.FS

func runScript(ctx context.Context, paths *Paths, name string, params map[string]string) (json.RawMessage, error) {
	if _, err := buildScript(name, params); err != nil {
		return nil, err
	}
	select {
	case <-time.After(700 * time.Millisecond):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if name == "events" && params["since"] != "" {
		return json.RawMessage(`{"whea":{"count":0,"errors":0},"kernelPower41":{"count":0},"displayTdr":{"count":0},"bugcheck":{"count":0}}`), nil
	}
	b, err := demoFS.ReadFile("demo/" + name + ".json")
	if err != nil {
		return nil, fmt.Errorf("демо-дані для %s відсутні", name)
	}
	return extractJSON(b)
}

func startSensorProcess(ctx context.Context, paths *Paths, onLine func([]byte)) error {
	go func() {
		t0 := time.Now()
		tick := time.NewTicker(1500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				x := time.Since(t0).Seconds()
				line := fmt.Sprintf(`{"zones":[{"name":"\\_TZ.THM0","c":%.1f},{"name":"\\_TZ.CPUZ","c":%.1f}],"perf":%.0f,"limit":%.0f,"baseMHz":2300,"util":%.0f,"bat":{"online":true,"charging":true,"chargeRate":%d,"remaining":41000},"batPct":78}`,
					48+10*math.Sin(x/20), 55+15*math.Sin(x/15), 120+20*math.Sin(x/7), 5+5*math.Sin(x/9), 30+20*math.Sin(x/5), 21000+int(2000*math.Sin(x)))
				if u := demoUnplugged.Load(); u != 0 && time.Now().UnixMilli() > u {
					k := float64(time.Now().UnixMilli()-u) / 1500
					rem := 28470 - k*9
					line = fmt.Sprintf(`{"zones":[{"name":"\\_TZ.THM0","c":%.1f}],"perf":%.0f,"limit":0,"baseMHz":2300,"util":%.0f,"bat":{"online":false,"charging":false,"discharging":true,"dischargeRate":%d,"remaining":%.0f},"batPct":%.0f}`,
						44+3*math.Sin(x/20), 90+10*math.Sin(x/7), 20+10*math.Sin(x/5), 13500+int(1500*math.Sin(x)), rem, math.Floor(rem/36500*100))
				}
				onLine([]byte(line))
			}
		}
	}()
	return nil
}

func readSMART(n int, bus string) map[string]any {
	b, _ := demoFS.ReadFile("demo/smart.json")
	var all map[string]map[string]any
	_ = json.Unmarshal(bytes.TrimSpace(b), &all)
	if r, ok := all[fmt.Sprint(n)]; ok {
		return r
	}
	return map[string]any{"ok": false, "error": "SMART недоступний (демо)"}
}

func isAdmin() bool { return os.Geteuid() == 0 }

func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

func elevate(paths *Paths) error { return fmt.Errorf("доступно лише у Windows") }

type UIProcess struct{ cmd *exec.Cmd }

func (u *UIProcess) Wait() {}
func (u *UIProcess) Kill() {}

func openUI(url string, paths *Paths) *UIProcess { return nil }

func findBrowser() string { return "" }

func printPDF(ctx context.Context, paths *Paths, url, pdf string) error {
	for _, b := range []string{"/opt/pw-browsers/chromium", "chromium", "google-chrome"} {
		if p, err := exec.LookPath(b); err == nil {
			cmd := exec.CommandContext(ctx, p, "--headless", "--no-sandbox", "--disable-gpu", "--no-pdf-header-footer", "--print-to-pdf="+pdf, url)
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("%v: %s", err, out)
			}
			return nil
		}
	}
	return fmt.Errorf("браузер для PDF не знайдено (демо)")
}
