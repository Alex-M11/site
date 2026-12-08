//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"syscall"
	"unsafe"
)

const (
	memCommitReserve = 0x3000
	memRelease       = 0x8000
	pageReadWrite    = 0x04
	fileFlagNoBuffer = 0x20000000
	ioctlDiskLength  = 0x0007405C // IOCTL_DISK_GET_LENGTH_INFO
)

var (
	procVirtualAlloc         = kernel32.NewProc("VirtualAlloc")
	procVirtualFree          = kernel32.NewProc("VirtualFree")
	procVirtualLock          = kernel32.NewProc("VirtualLock")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procSetWorkingSet        = kernel32.NewProc("SetProcessWorkingSetSize")
)

// memStatus повертає загальний і доступний обсяг фізичної пам'яті.
func memStatus() (total, avail uint64, err error) {
	var st [64]byte
	binary.LittleEndian.PutUint32(st[0:], 64)
	r, _, e := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&st[0])))
	if r == 0 {
		return 0, 0, e
	}
	return binary.LittleEndian.Uint64(st[8:]), binary.LittleEndian.Uint64(st[16:]), nil
}

// allocBuffer виділяє пам'ять поза купою Go: при нестачі пам'яті повертається помилка,
// а не аварійне завершення програми. Адреса вирівняна на сторінку (потрібно для читання диска).
func allocBuffer(bytes uint64) ([]uint64, func(), error) {
	addr, _, e := procVirtualAlloc.Call(0, uintptr(bytes), memCommitReserve, pageReadWrite)
	if addr == 0 {
		return nil, nil, fmt.Errorf("недостатньо пам'яті: %v", e)
	}
	p := *(*unsafe.Pointer)(unsafe.Pointer(&addr))
	buf := unsafe.Slice((*uint64)(p), bytes/8)
	return buf, func() { procVirtualFree.Call(addr, 0, memRelease) }, nil
}

// prepareLock дозволяє процесу утримувати потрібний обсяг у фізичній пам'яті
// (налаштування лише цього процесу, система не змінюється).
func prepareLock(total uint64) bool {
	h, _ := syscall.GetCurrentProcess()
	r, _, _ := procSetWorkingSet.Call(uintptr(h), uintptr(total+(64<<20)), uintptr(total+(256<<20)))
	return r != 0
}

func lockBuffer(buf []uint64) bool {
	if len(buf) == 0 {
		return false
	}
	r, _, _ := procVirtualLock.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*8))
	return r != 0
}

// ---------------------------------------------------------------- читання диска (лише читання)

type rawDisk struct{ h syscall.Handle }

func openRawDisk(n int) (*rawDisk, int64, error) {
	name, _ := syscall.UTF16PtrFromString(fmt.Sprintf(`\\.\PhysicalDrive%d`, n))
	h, err := syscall.CreateFile(name, genericRead, fileShareRead|fileShareWrite, nil, openExisting, fileFlagNoBuffer, 0)
	if err != nil {
		if !isAdmin() {
			return nil, 0, fmt.Errorf("потрібні права адміністратора (%v)", err)
		}
		return nil, 0, err
	}
	var out [8]byte
	var ret uint32
	if err := syscall.DeviceIoControl(h, ioctlDiskLength, nil, 0, &out[0], 8, &ret, nil); err != nil {
		syscall.CloseHandle(h)
		return nil, 0, fmt.Errorf("не вдалося визначити розмір диска: %v", err)
	}
	return &rawDisk{h}, int64(binary.LittleEndian.Uint64(out[:])), nil
}

func (d *rawDisk) ReadAt(buf []byte, off int64) (int, error) {
	if _, err := syscall.Seek(d.h, off, 0); err != nil {
		return 0, err
	}
	var n uint32
	err := syscall.ReadFile(d.h, buf, &n, nil)
	return int(n), err
}

func (d *rawDisk) Close() { syscall.CloseHandle(d.h) }
