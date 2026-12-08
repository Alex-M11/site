package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"math"
	mrand "math/rand"
	"net/http"
	"sort"
	"sync"
	"time"
)

// NetTest — необов'язковий тест швидкості інтернету (лише за натисканням кнопки).
// Використовується загальнодоступний сервіс speed.cloudflare.com; жодних даних про ноутбук
// не передається — лише випадкові байти для вимірювання швидкості.
type NetTest struct {
	mu      sync.Mutex
	running bool
	stage   string
	cancel  context.CancelFunc
}

const speedHost = "https://speed.cloudflare.com"

func (n *NetTest) Running() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.running
}

func (n *NetTest) Status() map[string]any {
	n.mu.Lock()
	defer n.mu.Unlock()
	return map[string]any{"running": n.running, "stage": n.stage}
}

func (n *NetTest) setStage(s string) {
	n.mu.Lock()
	n.stage = s
	n.mu.Unlock()
}

func (n *NetTest) Start(parent context.Context, onDone func(map[string]any)) bool {
	n.mu.Lock()
	if n.running {
		n.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	n.running, n.cancel, n.stage = true, cancel, "затримка"
	n.mu.Unlock()
	go func() {
		defer cancel()
		var res map[string]any
		if isDemo {
			res = n.demo(ctx)
		} else {
			res = n.run(ctx)
		}
		res["time"] = time.Now()
		n.mu.Lock()
		n.running, n.stage = false, ""
		n.mu.Unlock()
		onDone(res)
	}()
	return true
}

func (n *NetTest) demo(ctx context.Context) map[string]any {
	for _, s := range []string{"затримка", "завантаження", "вивантаження"} {
		n.setStage(s)
		select {
		case <-time.After(1200 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	return map[string]any{"ok": true, "latencyMs": 18 + mrand.Intn(5), "jitterMs": 2, "downMbps": 182.4, "upMbps": 46.1, "demo": true}
}

func (n *NetTest) run(ctx context.Context) map[string]any {
	client := &http.Client{Timeout: 30 * time.Second}
	res := map[string]any{"server": "speed.cloudflare.com"}

	// Затримка: 8 запитів без корисного навантаження.
	var lat []float64
	for i := 0; i < 8 && ctx.Err() == nil; i++ {
		t0 := time.Now()
		if err := fetch(ctx, client, speedHost+"/__down?bytes=0"); err != nil {
			res["ok"] = false
			res["error"] = "немає доступу до інтернету або сервер недоступний: " + err.Error()
			return res
		}
		lat = append(lat, float64(time.Since(t0).Microseconds())/1000)
	}
	sort.Float64s(lat)
	res["latencyMs"] = math.Round(lat[len(lat)/2])
	jit := 0.0
	for i := 1; i < len(lat); i++ {
		jit += math.Abs(lat[i] - lat[i-1])
	}
	res["jitterMs"] = math.Round(jit / float64(len(lat)-1))

	// Завантаження: кілька запитів по 25 МБ, не довше ~10 с.
	n.setStage("завантаження")
	var down, total float64
	t0 := time.Now()
	for i := 0; i < 6 && ctx.Err() == nil && time.Since(t0) < 10*time.Second; i++ {
		b, err := download(ctx, client, speedHost+"/__down?bytes=25000000")
		total += float64(b)
		if err != nil {
			break
		}
	}
	if s := time.Since(t0).Seconds(); s > 0 && total > 0 {
		down = total * 8 / 1e6 / s
	}
	res["downMbps"] = math.Round(down*10) / 10

	// Вивантаження: випадкові дані по 8 МБ, не довше ~8 с.
	n.setStage("вивантаження")
	payload := make([]byte, 8_000_000)
	_, _ = rand.Read(payload)
	var up, sent float64
	t0 = time.Now()
	for i := 0; i < 4 && ctx.Err() == nil && time.Since(t0) < 8*time.Second; i++ {
		req, _ := http.NewRequestWithContext(ctx, "POST", speedHost+"/__up", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, err := client.Do(req)
		if err != nil {
			break
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		sent += float64(len(payload))
	}
	if s := time.Since(t0).Seconds(); s > 0 && sent > 0 {
		up = sent * 8 / 1e6 / s
	}
	res["upMbps"] = math.Round(up*10) / 10
	res["ok"] = down > 0
	if down == 0 {
		res["error"] = "не вдалося виміряти швидкість завантаження"
	}
	return res
}

func fetch(ctx context.Context, c *http.Client, url string) error {
	_, err := download(ctx, c, url)
	return err
}

func download(ctx context.Context, c *http.Client, url string) (int64, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.Copy(io.Discard, resp.Body)
}
