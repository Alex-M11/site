package main

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// RAMTest — тест оперативної пам'яті в середовищі Windows.
// Програма займає більшу частину вільної пам'яті, записує в неї кілька шаблонів
// (адресний, інверсний, «шахівниця», біжучі біти, псевдовипадковий) і перевіряє,
// що прочитане збігається із записаним. Будь-яка розбіжність — ознака несправного модуля.
type RAMTest struct {
	mu       sync.Mutex
	running  bool
	cancel   context.CancelFunc
	started  time.Time
	size     uint64
	passes   int
	pass     int
	pattern  string
	done     atomic.Uint64
	total    uint64
	errs     atomic.Int64
	locked   bool
	samples  []map[string]any
	bitMask  uint64
	physical uint64
}

const ramChunk = 128 << 20 // 128 МБ

type ramPattern struct {
	name string
	val  func(base, i uint64, pass int) uint64
}

var ramPatterns = []ramPattern{
	{"адресний", func(b, i uint64, p int) uint64 { return (b+i)*0x9E3779B97F4A7C15 ^ uint64(p)*0xD1B54A32D192ED03 }},
	{"інверсний адресний", func(b, i uint64, p int) uint64 { return ^((b+i)*0x9E3779B97F4A7C15 ^ uint64(p)*0xD1B54A32D192ED03) }},
	{"шахівниця", func(b, i uint64, p int) uint64 {
		if (b+i+uint64(p))&1 == 0 {
			return 0xAAAAAAAAAAAAAAAA
		}
		return 0x5555555555555555
	}},
	{"біжуча одиниця", func(b, i uint64, p int) uint64 { return 1 << ((b + i + uint64(p)) & 63) }},
	{"біжучий нуль", func(b, i uint64, p int) uint64 { return ^(uint64(1) << ((b + i + uint64(p)) & 63)) }},
	{"псевдовипадковий", func(b, i uint64, p int) uint64 {
		x := (b + i + 1) ^ uint64(p+1)*0xBF58476D1CE4E5B9
		x ^= x >> 31
		x *= 0x94D049BB133111EB
		x ^= x >> 29
		return x
	}},
}

func (t *RAMTest) Running() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.running
}

func (t *RAMTest) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cancel != nil {
		t.cancel()
	}
}

// Start запускає тест на passes проходів (0 = до зупинки, але не довше maxDur).
func (t *RAMTest) Start(parent context.Context, passes int, maxDur time.Duration, onDone func(map[string]any)) error {
	t.mu.Lock()
	if t.running {
		t.mu.Unlock()
		return fmt.Errorf("тест пам'яті вже виконується")
	}
	total, avail, err := memStatus()
	if err != nil {
		t.mu.Unlock()
		return err
	}
	// Залишаємо Windows щонайменше 1.5 ГБ, щоб система не почала активно використовувати файл підкачки.
	reserve := uint64(1536 << 20)
	if avail < reserve+ramChunk*2 {
		t.mu.Unlock()
		return fmt.Errorf("замало вільної пам'яті (%s). Закрийте інші програми", gb(float64(avail)))
	}
	want := uint64(float64(avail) * 0.85)
	if want > avail-reserve {
		want = avail - reserve
	}
	want = want / ramChunk * ramChunk
	ctx, cancel := context.WithTimeout(parent, maxDur)
	t.running, t.cancel, t.started = true, cancel, time.Now()
	t.passes, t.pass, t.pattern = passes, 0, "виділення пам'яті"
	t.done.Store(0)
	t.errs.Store(0)
	t.samples, t.bitMask, t.physical, t.size = nil, 0, total, 0
	t.mu.Unlock()

	go func() {
		res := t.run(ctx, want)
		cancel()
		t.mu.Lock()
		t.running = false
		t.mu.Unlock()
		onDone(res)
	}()
	return nil
}

func (t *RAMTest) run(ctx context.Context, want uint64) map[string]any {
	var chunks [][]uint64
	var frees []func()
	defer func() {
		for _, f := range frees {
			f()
		}
	}()
	locked := prepareLock(want)
	allLocked := locked
	for got := uint64(0); got < want; got += ramChunk {
		buf, free, err := allocBuffer(ramChunk)
		if err != nil {
			break
		}
		chunks = append(chunks, buf)
		frees = append(frees, free)
		if locked && !lockBuffer(buf) {
			allLocked = false
		}
		if ctx.Err() != nil {
			break
		}
	}
	size := uint64(len(chunks)) * ramChunk
	t.mu.Lock()
	t.size, t.locked = size, allLocked && len(chunks) > 0
	passes := t.passes
	t.total = uint64(len(ramPatterns)) * size * 2
	if passes > 0 {
		t.total *= uint64(passes)
	}
	t.mu.Unlock()

	workers := runtime.NumCPU()
	pass := 0
	for ctx.Err() == nil && len(chunks) > 0 && (passes == 0 || pass < passes) {
		pass++
		t.mu.Lock()
		t.pass = pass
		t.mu.Unlock()
		for _, p := range ramPatterns {
			if ctx.Err() != nil {
				break
			}
			t.mu.Lock()
			t.pattern = p.name
			t.mu.Unlock()
			t.parallel(ctx, chunks, workers, func(ci int, buf []uint64) {
				base := uint64(ci) * (ramChunk / 8)
				for i := range buf {
					buf[i] = p.val(base, uint64(i), pass)
					if i&0x3FFFF == 0x3FFFF {
						t.done.Add(0x40000 * 8)
						if ctx.Err() != nil {
							return
						}
					}
				}
			})
			t.parallel(ctx, chunks, workers, func(ci int, buf []uint64) {
				base := uint64(ci) * (ramChunk / 8)
				for i := range buf {
					want := p.val(base, uint64(i), pass)
					if got := buf[i]; got != want {
						t.recordError(ci, i, want, got, p.name)
					}
					if i&0x3FFFF == 0x3FFFF {
						t.done.Add(0x40000 * 8)
						if ctx.Err() != nil {
							return
						}
					}
				}
			})
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	completedPasses := pass
	if ctx.Err() != nil && pass > 0 {
		completedPasses = pass - 1
	}
	stoppedByUser := ctx.Err() == context.Canceled
	res := map[string]any{
		"started":         t.started,
		"seconds":         math.Round(time.Since(t.started).Seconds()),
		"testedBytes":     float64(size),
		"physicalBytes":   float64(t.physical),
		"coveragePct":     math.Round(float64(size) / float64(t.physical) * 100),
		"passesCompleted": completedPasses,
		"passesPlanned":   t.passes,
		"errors":          t.errs.Load(),
		"errorSamples":    t.samples,
		"bitMask":         fmt.Sprintf("%016X", t.bitMask),
		"locked":          t.locked,
		"completed":       !stoppedByUser && (t.passes == 0 || completedPasses >= t.passes),
		"stopped":         stoppedByUser,
	}
	if len(chunks) == 0 {
		res["error"] = "не вдалося виділити пам'ять для тесту"
	}
	return res
}

func (t *RAMTest) parallel(ctx context.Context, chunks [][]uint64, workers int, fn func(int, []uint64)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				ci := int(next.Add(1) - 1)
				if ci >= len(chunks) {
					return
				}
				fn(ci, chunks[ci])
			}
		}()
	}
	wg.Wait()
}

func (t *RAMTest) recordError(ci, i int, want, got uint64, pattern string) {
	t.errs.Add(1)
	t.mu.Lock()
	t.bitMask |= want ^ got
	if len(t.samples) < 20 {
		t.samples = append(t.samples, map[string]any{
			"offsetMB": math.Round(float64(uint64(ci)*ramChunk+uint64(i)*8) / (1 << 20)),
			"expected": fmt.Sprintf("%016X", want),
			"got":      fmt.Sprintf("%016X", got),
			"pattern":  pattern,
		})
	}
	t.mu.Unlock()
}

func (t *RAMTest) Status() map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.running {
		return map[string]any{"running": false}
	}
	pct := 0.0
	if t.total > 0 {
		pct = math.Min(100, float64(t.done.Load())/float64(t.total)*100)
	}
	return map[string]any{
		"running": true, "elapsed": math.Round(time.Since(t.started).Seconds()),
		"testedBytes": float64(t.size), "pass": t.pass, "passes": t.passes, "pattern": t.pattern,
		"progressPct": math.Round(pct*10) / 10, "errors": t.errs.Load(), "locked": t.locked,
	}
}
