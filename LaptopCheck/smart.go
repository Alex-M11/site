package main

import "encoding/binary"

// parseNVMeHealth розбирає NVMe SMART / Health Information Log (Log Page 02h, 512 байт).
func parseNVMeHealth(b []byte) map[string]any {
	le := binary.LittleEndian
	u128 := func(off int) float64 { // молодших 64 біт достатньо для реальних значень
		return float64(le.Uint64(b[off : off+8]))
	}
	tempK := int(le.Uint16(b[1:3]))
	res := map[string]any{
		"type":             "nvme",
		"criticalWarning":  int(b[0]),
		"temperature":      tempK - 273,
		"availableSpare":   int(b[3]),
		"spareThreshold":   int(b[4]),
		"percentageUsed":   int(b[5]),
		"dataUnitsRead":    u128(32),
		"dataUnitsWritten": u128(48),
		"bytesRead":        u128(32) * 512000,
		"bytesWritten":     u128(48) * 512000,
		"powerCycles":      u128(112),
		"powerOnHours":     u128(128),
		"unsafeShutdowns":  u128(144),
		"mediaErrors":      u128(160),
		"errorLogEntries":  u128(176),
		"warningTempMin":   float64(le.Uint32(b[192:196])),
		"criticalTempMin":  float64(le.Uint32(b[196:200])),
	}
	if tempK == 0 {
		res["temperature"] = nil
	}
	return res
}

var ataAttrNames = map[int]string{
	1: "Raw Read Error Rate", 3: "Spin-Up Time", 4: "Start/Stop Count",
	5: "Reallocated Sectors Count", 7: "Seek Error Rate", 9: "Power-On Hours",
	10: "Spin Retry Count", 12: "Power Cycle Count", 170: "Available Reserved Space",
	171: "Program Fail Count", 172: "Erase Fail Count", 173: "Wear Leveling Count",
	174: "Unexpected Power Loss", 177: "Wear Range Delta", 181: "Program Fail Count Total",
	182: "Erase Fail Count Total", 183: "Runtime Bad Block", 184: "End-to-End Error",
	187: "Reported Uncorrectable Errors", 188: "Command Timeout", 190: "Airflow Temperature",
	192: "Power-off Retract Count", 193: "Load Cycle Count", 194: "Temperature",
	195: "Hardware ECC Recovered", 196: "Reallocation Event Count", 197: "Current Pending Sectors",
	198: "Offline Uncorrectable", 199: "UltraDMA CRC Error Count", 202: "Percent Lifetime Remaining (vendor)",
	231: "SSD Life Left (vendor)", 232: "Endurance Remaining (vendor)", 233: "Media Wearout Indicator (vendor)",
	241: "Total LBAs Written", 242: "Total LBAs Read",
}

// parseATASmart розбирає таблицю атрибутів ATA SMART (512 байт, 30 записів по 12 байт з offset 2).
func parseATASmart(b []byte) map[string]any {
	if len(b) < 362 {
		return nil
	}
	attrs := []map[string]any{}
	byID := map[int]uint64{}
	norm := map[int]int{}
	for i := 0; i < 30; i++ {
		e := b[2+i*12 : 2+i*12+12]
		id := int(e[0])
		if id == 0 {
			continue
		}
		var raw uint64
		for k := 5; k >= 0; k-- {
			raw = raw<<8 | uint64(e[5+k])
		}
		name := ataAttrNames[id]
		if name == "" {
			name = "Vendor specific"
		}
		attrs = append(attrs, map[string]any{
			"id": id, "name": name, "current": int(e[3]), "worst": int(e[4]), "raw": float64(raw),
		})
		byID[id] = raw
		norm[id] = int(e[3])
	}
	if len(attrs) == 0 {
		return nil
	}
	res := map[string]any{"type": "ata", "attributes": attrs}
	set := func(key string, id int, mask uint64) {
		if v, ok := byID[id]; ok {
			res[key] = float64(v & mask)
		}
	}
	set("reallocated", 5, 0xFFFFFFFF)
	set("powerOnHours", 9, 0xFFFFFFFF)
	set("reportedUncorrectable", 187, 0xFFFFFFFF)
	set("reallocationEvents", 196, 0xFFFFFFFF)
	set("pending", 197, 0xFFFFFFFF)
	set("offlineUncorrectable", 198, 0xFFFFFFFF)
	set("crcErrors", 199, 0xFFFFFFFF)
	set("temperature", 194, 0xFF)
	set("lbasWritten", 241, 0xFFFFFFFFFFFF)
	for _, id := range []int{231, 202, 233, 232, 169} {
		if v, ok := norm[id]; ok && v > 0 && v <= 100 {
			res["lifeLeftPct"] = v
			res["lifeLeftAttr"] = id
			break
		}
	}
	return res
}
