package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
	"unsafe"
)

// DiskScan — сканування поверхні диска ЛИШЕ НА ЧИТАННЯ.
// Нічого не записується: диск відкривається з правом тільки читання.
// Швидкий режим читає 1024 блоки по 1 МБ, рівномірно розкидані по всьому диску,
// повний — увесь диск послідовно блоками по 4 МБ. Фіксуються помилки читання,
// повільні блоки та швидкість по зонах диска.
type DiskScan struct {
	mu       sync.Mutex
	running  bool
	cancel   context.CancelFunc
	started  time.Time
	disk     int
	mode     string
	size     int64
	doneB    int64
	readB    int64
	blocks   int
	total    int
	errs     []map[string]any
	errCount int
	slow     int
	verySlow int
	lat      []float64 // мс на блок
	zones    []float64 // МБ/с по зонах
	zoneB    []int64
	zoneT    []float64
}

const scanZones = 100

func (d *DiskScan) Running() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.running
}

func (d *DiskScan) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cancel != nil {
		d.cancel()
	}
}

func (d *DiskScan) Start(parent context.Context, disk int, mode string, onDone func(map[string]any)) error {
	d.mu.Lock()
	if d.running {
		d.mu.Unlock()
		return fmt.Errorf("сканування вже виконується")
	}
	d.mu.Unlock()
	rd, size, err := openRawDisk(disk)
	if err != nil {
		return err
	}
	if size <= 0 {
		rd.Close()
		return fmt.Errorf("не вдалося визначити розмір диска")
	}
	maxDur := 30 * time.Minute
	if mode == "full" {
		maxDur = 6 * time.Hour
	} else {
		mode = "quick"
	}
	ctx, cancel := context.WithTimeout(parent, maxDur)
	d.mu.Lock()
	d.running, d.cancel, d.started = true, cancel, time.Now()
	d.disk, d.mode, d.size = disk, mode, size
	d.doneB, d.readB, d.blocks, d.total = 0, 0, 0, 0
	d.errs, d.errCount, d.slow, d.verySlow = nil, 0, 0, 0
	d.lat = nil
	d.zones = make([]float64, scanZones)
	d.zoneB = make([]int64, scanZones)
	d.zoneT = make([]float64, scanZones)
	d.mu.Unlock()

	go func() {
		defer rd.Close()
		d.run(ctx, rd)
		completed := ctx.Err() == nil
		stopped := ctx.Err() == context.Canceled
		cancel()
		res := d.result(completed, stopped)
		d.mu.Lock()
		d.running = false
		d.mu.Unlock()
		onDone(res)
	}()
	return nil
}

func (d *DiskScan) run(ctx context.Context, rd *rawDisk) {
	block := int64(4 << 20)
	var offsets []int64
	if d.mode == "quick" {
		block = 1 << 20
		n := int64(1024)
		if d.size/block < n {
			n = d.size / block
		}
		for i := int64(0); i < n; i++ {
			off := d.size / n * i
			off -= off % 4096
			if off+block > d.size {
				off = (d.size - block) &^ 4095
			}
			offsets = append(offsets, off)
		}
	} else {
		for off := int64(0); off < d.size; off += block {
			offsets = append(offsets, off)
		}
	}
	raw, free, err := allocBuffer(uint64(block))
	if err != nil {
		d.mu.Lock()
		d.errs = append(d.errs, map[string]any{"offsetGB": 0, "error": err.Error()})
		d.errCount++
		d.mu.Unlock()
		return
	}
	defer free()
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&raw[0])), block)
	d.mu.Lock()
	d.total = len(offsets)
	d.mu.Unlock()

	for _, off := range offsets {
		if ctx.Err() != nil {
			return
		}
		n := block
		if off+n > d.size {
			n = (d.size - off) &^ 4095
			if n <= 0 {
				break
			}
		}
		t0 := time.Now()
		got, err := rd.ReadAt(buf[:n], off)
		ms := float64(time.Since(t0).Microseconds()) / 1000
		zone := int(off * scanZones / d.size)
		if zone >= scanZones {
			zone = scanZones - 1
		}
		d.mu.Lock()
		d.blocks++
		d.doneB += n
		d.lat = append(d.lat, ms)
		if err != nil || int64(got) != n {
			d.errCount++
			if len(d.errs) < 30 {
				msg := "прочитано менше даних, ніж очікувалось"
				if err != nil {
					msg = err.Error()
				}
				d.errs = append(d.errs, map[string]any{"offsetGB": math.Round(float64(off)/1e9*100) / 100, "error": msg})
			}
		} else {
			d.readB += n
			d.zoneB[zone] += n
			d.zoneT[zone] += ms
		}
		if ms > 2000 {
			d.verySlow++
		} else if ms > 500 {
			d.slow++
		}
		d.mu.Unlock()
		if err != nil {
			// Після помилки читання даємо диску «відпочити», щоб не перевантажувати контролер.
			time.Sleep(200 * time.Millisecond)
		}
	}
}

func (d *DiskScan) zoneSpeeds() []float64 {
	out := make([]float64, 0, scanZones)
	for i := 0; i < scanZones; i++ {
		if d.zoneT[i] > 0 {
			out = append(out, math.Round(float64(d.zoneB[i])/1e6/(d.zoneT[i]/1000)))
		} else {
			out = append(out, 0)
		}
	}
	return out
}

func percentile(xs []float64, p float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64{}, xs...)
	sort.Float64s(s)
	i := int(math.Ceil(p/100*float64(len(s)))) - 1
	if i < 0 {
		i = 0
	}
	return s[i]
}

func (d *DiskScan) result(completed, stopped bool) map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	elapsed := time.Since(d.started).Seconds()
	speed := 0.0
	tot := 0.0
	for _, t := range d.zoneT {
		tot += t
	}
	if tot > 0 {
		speed = float64(d.readB) / 1e6 / (tot / 1000)
	}
	maxLat := 0.0
	for _, l := range d.lat {
		maxLat = math.Max(maxLat, l)
	}
	errs := d.errs
	if errs == nil {
		errs = []map[string]any{}
	}
	return map[string]any{
		"started":   d.started,
		"seconds":   math.Round(elapsed),
		"disk":      d.disk,
		"mode":      d.mode,
		"sizeBytes": float64(d.size),
		"readBytes": float64(d.readB),
		"blocks":    d.blocks,
		"planned":   d.total,
		"coverage":  math.Round(float64(d.blocks) / math.Max(1, float64(d.total)) * 100),
		"errors":    d.errCount,
		"errorList": errs,
		"slow":      d.slow,
		"verySlow":  d.verySlow,
		"avgMBs":    math.Round(speed),
		"p99ms":     math.Round(percentile(d.lat, 99)*10) / 10,
		"maxMs":     math.Round(maxLat),
		"zones":     d.zoneSpeeds(),
		"completed": completed,
		"stopped":   stopped,
	}
}

func (d *DiskScan) Status() map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.running {
		return map[string]any{"running": false}
	}
	return map[string]any{
		"running": true, "disk": d.disk, "mode": d.mode,
		"elapsed":     math.Round(time.Since(d.started).Seconds()),
		"progressPct": math.Round(float64(d.blocks)/math.Max(1, float64(d.total))*1000) / 10,
		"errors":      d.errCount, "slow": d.slow, "verySlow": d.verySlow,
		"zones": d.zoneSpeeds(),
	}
}
