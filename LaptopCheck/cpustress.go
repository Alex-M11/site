package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// CPUTest — короткий контрольований тест стабільності процесора.
// Усі потоки виконують детерміновані обчислення (цілочисельні, з плаваючою комою,
// SHA-256, робота з пам'яттю) і порівнюють результат з еталоном. Розбіжність означає
// обчислювальну помилку — ознаку нестабільності (перегрів, живлення, дефект).
type CPUTest struct {
	mu       sync.Mutex
	running  bool
	cancel   context.CancelFunc
	started  time.Time
	duration time.Duration
	workers  int
	ops      atomic.Int64
	errs     atomic.Int64
	series   []float64 // операцій за секунду
}

const refCount = 64

var cpuRefs []uint64
var cpuRefsOnce sync.Once

func cpuWork(seed uint64, buf []uint64) uint64 {
	x := seed*0x9E3779B97F4A7C15 + 1
	for i := range buf {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		buf[i] = x
	}
	var acc uint64
	n := uint64(len(buf))
	for j := 0; j < 3; j++ {
		for i := 0; i < len(buf); i += 3 {
			idx := buf[i] % n
			acc += buf[idx] * uint64(i|1)
			acc = acc<<1 | acc>>63
		}
	}
	f := float64(seed%1000) + 0.5
	for i := 0; i < 15000; i++ {
		f = math.Sqrt(f*f+1.000001)*0.999999 + math.Sin(f)*1e-3
	}
	bytes := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(buf)*8)
	h := sha256.Sum256(bytes)
	return acc ^ math.Float64bits(f) ^ binary.LittleEndian.Uint64(h[:8])
}

func cpuReferences() []uint64 {
	cpuRefsOnce.Do(func() {
		buf := make([]uint64, 1<<15)
		cpuRefs = make([]uint64, refCount)
		for i := range cpuRefs {
			cpuRefs[i] = cpuWork(uint64(i), buf)
		}
	})
	return cpuRefs
}

func (t *CPUTest) Running() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.running
}

// Start запускає тест на seconds секунд. onDone викликається з підсумком.
func (t *CPUTest) Start(parent context.Context, seconds int, onDone func(map[string]any)) bool {
	t.mu.Lock()
	if t.running {
		t.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(seconds)*time.Second)
	t.running = true
	t.cancel = cancel
	t.started = time.Now()
	t.duration = time.Duration(seconds) * time.Second
	t.workers = runtime.NumCPU()
	t.ops.Store(0)
	t.errs.Store(0)
	t.series = nil
	t.mu.Unlock()

	refs := cpuReferences()
	var wg sync.WaitGroup
	for w := 0; w < t.workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			buf := make([]uint64, 1<<15)
			k := uint64(w * 7)
			for ctx.Err() == nil {
				i := k % refCount
				if cpuWork(i, buf) != refs[i] {
					t.errs.Add(1)
				}
				t.ops.Add(1)
				k++
			}
		}(w)
	}
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		last := int64(0)
		for {
			select {
			case <-ctx.Done():
				wg.Wait()
				onDone(t.finish(ctx))
				return
			case <-tick.C:
				cur := t.ops.Load()
				t.mu.Lock()
				t.series = append(t.series, float64(cur-last))
				t.mu.Unlock()
				last = cur
			}
		}
	}()
	return true
}

func (t *CPUTest) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cancel != nil {
		t.cancel()
	}
}

func avg(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

func (t *CPUTest) finish(ctx context.Context) map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.running = false
	elapsed := time.Since(t.started)
	completed := ctx.Err() == context.DeadlineExceeded
	res := map[string]any{
		"started":    t.started,
		"seconds":    math.Round(elapsed.Seconds()),
		"planned":    t.duration.Seconds(),
		"workers":    t.workers,
		"operations": t.ops.Load(),
		"errors":     t.errs.Load(),
		"completed":  completed,
		"stopped":    !completed,
	}
	// Порівнюємо продуктивність на початку (після 3 с розігріву) і в кінці тесту.
	s := t.series
	if len(s) >= 20 {
		w := 10
		if len(s) >= 60 {
			w = 15
		}
		first := avg(s[3 : 3+w])
		lastv := avg(s[len(s)-w:])
		res["opsFirst"] = first
		res["opsLast"] = lastv
		if first > 0 {
			res["dropPct"] = math.Round((1 - lastv/first) * 100)
		}
	}
	res["series"] = downsample(s, 120)
	return res
}

func (t *CPUTest) Status() map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.running {
		return map[string]any{"running": false}
	}
	cur := 0.0
	if n := len(t.series); n > 0 {
		cur = t.series[n-1]
	}
	return map[string]any{
		"running": true,
		"elapsed": math.Round(time.Since(t.started).Seconds()),
		"planned": t.duration.Seconds(),
		"workers": t.workers,
		"errors":  t.errs.Load(),
		"opsNow":  cur,
		"series":  downsample(t.series, 120),
	}
}

func downsample(xs []float64, n int) []float64 {
	if len(xs) <= n {
		return append([]float64{}, xs...)
	}
	out := make([]float64, n)
	step := float64(len(xs)) / float64(n)
	for i := 0; i < n; i++ {
		a := int(float64(i) * step)
		b := int(float64(i+1) * step)
		if b <= a {
			b = a + 1
		}
		out[i] = avg(xs[a:b])
	}
	return out
}
