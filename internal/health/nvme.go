package health

import (
	"encoding/binary"
)

func clamp64(b []byte) uint64 { // 128-bit little endian counter, saturated to 64 bits
	if binary.LittleEndian.Uint64(b[8:]) != 0 {
		return ^uint64(0)
	}
	return binary.LittleEndian.Uint64(b)
}

// parseNVMeLog decodes log page 02h and rejects data that cannot be real,
// since USB bridges may return noise.
func parseNVMeLog(b []byte) (*NVMeHealth, error) {
	if len(b) < 512 || uniform(b[:512]) {
		return nil, errNoData
	}
	kelvin := int(binary.LittleEndian.Uint16(b[1:]))
	if b[3] > 100 || b[4] > 100 || b[0]&0xC0 != 0 || kelvin != 0 && (kelvin < 200 || kelvin > 450) {
		return nil, errNoData
	}
	n := &NVMeHealth{
		CriticalWarning: int(b[0]), AvailableSpare: int(b[3]), AvailableSpareThreshold: int(b[4]), PercentageUsed: int(b[5]),
		DataUnitsRead: clamp64(b[32:]), DataUnitsWritten: clamp64(b[48:]),
		HostReadCommands: clamp64(b[64:]), HostWriteCommands: clamp64(b[80:]),
		ControllerBusyMinutes: clamp64(b[96:]), PowerCycles: clamp64(b[112:]), PowerOnHours: clamp64(b[128:]),
		UnsafeShutdowns: clamp64(b[144:]), MediaErrors: clamp64(b[160:]), ErrorLogEntries: clamp64(b[176:]),
		WarningTempMinutes: binary.LittleEndian.Uint32(b[192:]), CriticalTempMinutes: binary.LittleEndian.Uint32(b[196:]),
	}
	if kelvin != 0 {
		n.TemperatureC = kelvin - 273
	}
	for i := 0; i < 8; i++ {
		if k := int(binary.LittleEndian.Uint16(b[200+2*i:])); k >= 200 && k <= 450 {
			n.TemperatureSensorsC = append(n.TemperatureSensorsC, k-273)
		}
	}
	return n, nil
}

// parseNVMeIdentify returns serial, model and firmware of the controller.
func parseNVMeIdentify(b []byte) (serial, model, firmware string, ok bool) {
	if len(b) < 72 || uniform(b) {
		return
	}
	serial, model, firmware = clean(b[4:24]), clean(b[24:64]), clean(b[64:72])
	return serial, model, firmware, len(model) >= 3
}

func applyNVMe(d *Disk, n *NVMeHealth) {
	d.NVMe = n
	if n.TemperatureC != 0 {
		d.TemperatureC = ptr(n.TemperatureC)
	}
	d.PowerOnHours, d.PowerCycles = ptr(n.PowerOnHours), ptr(n.PowerCycles)
	d.BytesWritten, d.BytesRead = ptr(mulSat(n.DataUnitsWritten, 512000)), ptr(mulSat(n.DataUnitsRead, 512000))
	d.WrittenSource = "NVMe Data Units Written × 512000 B"
	d.LifeRemainingPercent = ptr(max(0, 100-n.PercentageUsed))
	rateNVMe(d)
}
