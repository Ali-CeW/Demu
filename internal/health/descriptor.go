package health

import (
	"encoding/binary"
	"strings"
)

var busNames = []string{"Unknown", "SCSI", "ATAPI", "ATA", "1394", "SSA", "Fibre", "USB", "RAID", "iSCSI",
	"SAS", "SATA", "SD", "MMC", "Virtual", "Virtual", "Spaces", "NVMe", "SCM", "UFS"}

// descriptor is the decoded STORAGE_DEVICE_DESCRIPTOR.
type descriptor struct {
	Model, Serial, Firmware, Bus string
	Removable                    bool
}

func parseDescriptor(b []byte) (d descriptor, ok bool) {
	if len(b) < 36 {
		return d, false
	}
	str := func(at int) string {
		off := binary.LittleEndian.Uint32(b[at:])
		if off < 36 || uint64(off) >= uint64(len(b)) { // 0 or FFFFFFFFh: not present
			return ""
		}
		return cString(b[off:])
	}
	vendor, product := str(12), str(16)
	d.Firmware, d.Serial = strings.TrimSpace(str(20)), strings.TrimSpace(str(24))
	d.Model = strings.TrimSpace(vendor)
	if p := strings.TrimSpace(product); p != "" {
		if d.Model != "" {
			d.Model += " "
		}
		d.Model += p
	}
	d.Removable = b[10] != 0
	d.Bus = "Unknown"
	if n := binary.LittleEndian.Uint32(b[28:]); int(n) < len(busNames) {
		d.Bus = busNames[n]
	}
	return d, true
}

// cString reads printable text up to the first NUL.
func cString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			b = b[:i]
			break
		}
	}
	return clean(b)
}
