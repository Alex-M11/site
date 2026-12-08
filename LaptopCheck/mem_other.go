//go:build !windows

package main

import (
	"fmt"
	"math/rand"
	"time"
)

// Демо-реалізації для розробки на Linux/macOS.

func memStatus() (total, avail uint64, err error) {
	return 16 << 30, 2 << 30, nil
}

func allocBuffer(bytes uint64) ([]uint64, func(), error) {
	return make([]uint64, bytes/8), func() {}, nil
}

func prepareLock(total uint64) bool { return false }
func lockBuffer(buf []uint64) bool  { return false }

type rawDisk struct{ size int64 }

func openRawDisk(n int) (*rawDisk, int64, error) {
	if n != 0 {
		return nil, 0, fmt.Errorf("демо: диск %d недоступний", n)
	}
	return &rawDisk{8 << 30}, 8 << 30, nil
}

func (d *rawDisk) ReadAt(buf []byte, off int64) (int, error) {
	time.Sleep(time.Duration(2+rand.Intn(3)) * time.Millisecond)
	return len(buf), nil
}

func (d *rawDisk) Close() {}
