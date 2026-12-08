//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"syscall"
	"unsafe"
)

const (
	genericRead          = 0x80000000
	genericWrite         = 0x40000000
	fileShareRead        = 0x1
	fileShareWrite       = 0x2
	openExisting         = 3
	ioctlStorageQuery    = 0x002D1400 // IOCTL_STORAGE_QUERY_PROPERTY
	smartRcvDriveData    = 0x0007C088 // SMART_RCV_DRIVE_DATA
	propDeviceProtocol   = 50         // StorageDeviceProtocolSpecificProperty
	propAdapterProtocol  = 49         // StorageAdapterProtocolSpecificProperty
	protocolTypeNvme     = 3
	nvmeDataTypeLogPage  = 2
	nvmeLogHealthInfo    = 2
	protocolSpecificSize = 40 // sizeof(STORAGE_PROTOCOL_SPECIFIC_DATA)
)

func openDisk(n int, access uint32) (syscall.Handle, error) {
	name, _ := syscall.UTF16PtrFromString(fmt.Sprintf(`\\.\PhysicalDrive%d`, n))
	return syscall.CreateFile(name, access, fileShareRead|fileShareWrite, nil, openExisting, 0, 0)
}

// readSMART читає SMART / NVMe Health Log. Лише запити на читання; дані на диску не змінюються.
func readSMART(n int, bus string) map[string]any {
	if bus == "usb" {
		return map[string]any{"ok": false, "error": "USB-накопичувач: SMART через USB-адаптер зазвичай недоступний"}
	}
	var lastErr error
	for _, access := range []uint32{genericRead | genericWrite, genericRead, 0} {
		h, err := openDisk(n, access)
		if err != nil {
			lastErr = err
			continue
		}
		var res map[string]any
		if bus == "nvme" {
			res, err = nvmeHealth(h)
		} else {
			res, err = ataSmart(h, n)
			if err != nil { // деякі SATA-контролери показуються як RAID/SCSI — пробуємо NVMe-запит
				if r2, err2 := nvmeHealth(h); err2 == nil {
					res, err = r2, nil
				}
			}
		}
		syscall.CloseHandle(h)
		if err == nil {
			res["ok"] = true
			return res
		}
		lastErr = err
	}
	msg := "SMART недоступний"
	if lastErr != nil {
		msg += ": " + lastErr.Error()
	}
	if !isAdmin() {
		msg += " (потрібні права адміністратора)"
	}
	return map[string]any{"ok": false, "error": msg}
}

func nvmeHealth(h syscall.Handle) (map[string]any, error) {
	var lastErr error
	for _, prop := range []uint32{propDeviceProtocol, propAdapterProtocol} {
		buf := make([]byte, 8+protocolSpecificSize+512)
		le := binary.LittleEndian
		le.PutUint32(buf[0:], prop)
		le.PutUint32(buf[4:], 0) // PropertyStandardQuery
		p := buf[8:]
		le.PutUint32(p[0:], protocolTypeNvme)
		le.PutUint32(p[4:], nvmeDataTypeLogPage)
		le.PutUint32(p[8:], nvmeLogHealthInfo)
		le.PutUint32(p[12:], 0)
		le.PutUint32(p[16:], protocolSpecificSize)
		le.PutUint32(p[20:], 512)
		var ret uint32
		err := syscall.DeviceIoControl(h, ioctlStorageQuery, &buf[0], uint32(len(buf)), &buf[0], uint32(len(buf)), &ret, nil)
		if err != nil {
			lastErr = err
			continue
		}
		off := le.Uint32(buf[8+16:])
		length := le.Uint32(buf[8+20:])
		start := 8 + int(off)
		if off < protocolSpecificSize || length < 512 || start+512 > len(buf) {
			lastErr = fmt.Errorf("некоректна відповідь NVMe")
			continue
		}
		return parseNVMeHealth(buf[start : start+512]), nil
	}
	return nil, lastErr
}

func ataSmart(h syscall.Handle, n int) (map[string]any, error) {
	in := make([]byte, 32) // SENDCMDINPARAMS без bBuffer (pack 1)
	binary.LittleEndian.PutUint32(in[0:], 512)
	in[4] = 0xD0                  // SMART READ DATA
	in[5] = 1                     // sector count
	in[6] = 1                     // sector number
	in[7] = 0x4F                  // cyl low
	in[8] = 0xC2                  // cyl high
	in[9] = 0xA0 | byte((n&1)<<4) // drive/head
	in[10] = 0xB0                 // SMART command
	in[12] = byte(n)              // bDriveNumber
	out := make([]byte, 16+512)   // SENDCMDOUTPARAMS
	var ret uint32
	err := syscall.DeviceIoControl(h, smartRcvDriveData,
		(*byte)(unsafe.Pointer(&in[0])), uint32(len(in)),
		(*byte)(unsafe.Pointer(&out[0])), uint32(len(out)), &ret, nil)
	if err != nil {
		return nil, err
	}
	if out[4] != 0 { // DRIVERSTATUS.bDriverError
		return nil, fmt.Errorf("помилка драйвера SMART %d", out[4])
	}
	res := parseATASmart(out[16:])
	if res == nil {
		return nil, fmt.Errorf("порожня таблиця SMART")
	}
	return res, nil
}
