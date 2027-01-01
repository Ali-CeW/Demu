package health

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
)

// ataIdentity is the part of IDENTIFY DEVICE data used here.
type ataIdentity struct {
	Model, Serial, Firmware string
	SmartSupported          bool
	SmartEnabled            bool
	SmartKnown              bool // the two flags above are valid
	Rotation                uint16
}

// ataString decodes an ATA string: two characters per word, high byte first.
func ataString(b []byte) string {
	s := make([]byte, len(b)&^1)
	for i := 0; i+1 < len(b); i += 2 {
		s[i], s[i+1] = b[i+1], b[i]
	}
	return clean(s)
}

func sum8(b []byte) (s byte) {
	for _, c := range b {
		s += c
	}
	return s
}

// uniform reports a buffer where every byte is the same, as returned by
// bridges that accept a command but do not pass it on.
func uniform(b []byte) bool {
	return len(b) == 0 || bytes.Count(b, b[:1]) == len(b)
}

func parseIdentify(b []byte) (ataIdentity, error) {
	var id ataIdentity
	if len(b) < 512 || uniform(b[:512]) {
		return id, errNoData
	}
	b = b[:512]
	w := func(i int) uint16 { return binary.LittleEndian.Uint16(b[2*i:]) }
	if b[510] == 0xA5 && sum8(b) != 0 {
		return id, errChecksum
	}
	if w(0)&0x8000 != 0 { // ATAPI or not an ATA disk
		return id, errNoData
	}
	id.Serial, id.Firmware, id.Model = ataString(b[20:40]), ataString(b[46:54]), ataString(b[54:94])
	if len(id.Model) < 3 {
		return id, errNoData
	}
	if w(83)&0xC000 == 0x4000 {
		id.SmartKnown = true
		id.SmartSupported = w(82)&1 != 0
		id.SmartEnabled = w(85)&1 != 0
	}
	id.Rotation = w(217)
	return id, nil
}

// parseSmart decodes the SMART READ DATA sector. Thresholds may be nil.
func parseSmart(data, thresholds []byte) ([]Attribute, error) {
	if len(data) < 512 || uniform(data[:512]) {
		return nil, errNoData
	}
	thr := map[byte]int{}
	if len(thresholds) >= 512 && !uniform(thresholds[:512]) && sum8(thresholds[:512]) == 0 {
		for i := 0; i < 30; i++ {
			if e := thresholds[2+12*i:]; e[0] != 0 {
				thr[e[0]] = int(e[1])
			}
		}
	}
	var out []Attribute
	seen := map[byte]bool{}
	for i := 0; i < 30; i++ {
		e := data[2+12*i : 14+12*i]
		if e[0] == 0 || seen[e[0]] {
			continue
		}
		seen[e[0]] = true
		var raw uint64
		for j := 5; j >= 0; j-- {
			raw = raw<<8 | uint64(e[5+j])
		}
		out = append(out, Attribute{ID: int(e[0]), Current: int(e[3]), Worst: int(e[4]), Threshold: thr[e[0]], Raw: raw, PreFail: e[1]&1 != 0})
	}
	if len(out) == 0 {
		return nil, errNoData
	}
	return out, nil
}

const (
	gib   = 1 << 30
	mib32 = 32 << 20
)

// writeUnit is the size of one count of the "total written" attribute.
type writeUnit struct {
	id    int
	bytes uint64
	name  string
	guess bool
}

func hasAny(s string, parts ...string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// isMicron covers Crucial drives, which report plain "CT500MX500SSD1" names.
func isMicron(m string) bool {
	return hasAny(m, "MICRON", "CRUCIAL", "MTFD") || strings.HasPrefix(m, "CT") && strings.Contains(m, "SSD")
}

// unitFor picks the unit of the written counter. There is no standard, so the
// vendor decides; small counts on other SSDs cannot be sectors.
func unitFor(model string, ssd bool, at map[int]Attribute) (writeUnit, bool) {
	m := strings.ToUpper(model)
	a241, has241 := at[241]
	if isMicron(m) {
		if _, ok := at[246]; ok {
			return writeUnit{246, 512, "512 B", false}, true
		}
	}
	if strings.Contains(m, "INTEL") {
		for _, id := range []int{241, 225} {
			if _, ok := at[id]; ok {
				return writeUnit{id, mib32, "32 MiB", false}, true
			}
		}
	}
	if !has241 {
		if _, ok := at[246]; ok && ssd {
			return writeUnit{246, 512, "512 B", false}, true
		}
		return writeUnit{}, false
	}
	switch {
	case hasAny(m, "SANDISK", "KINGSTON", "OCZ") || ssd && hasAny(m, "WDC WDS", "WD BLUE", "WD GREEN"):
		// Some Kingston models count sectors; such a value is far too large for GiB.
		if a241.Raw < 1<<24 {
			return writeUnit{241, gib, "1 GiB", false}, true
		}
	case ssd && !strings.Contains(m, "SAMSUNG") && a241.Raw > 0 && a241.Raw < gib/512 && at[9].Raw&0xFFFFFFFF > 24:
		// Less than 1 GiB in sectors after a day of use: the unit is larger.
		return writeUnit{241, gib, "1 GiB", true}, true
	}
	return writeUnit{241, 512, "512 B", false}, true
}

func mulSat(a, b uint64) uint64 {
	if a != 0 && b > ^uint64(0)/a {
		return ^uint64(0)
	}
	return a * b
}

// attrTemperature reads the temperature from a raw value. Byte 0 is the
// current value, the upper words often hold minimum and maximum.
func attrTemperature(a Attribute) *int {
	w := a.Raw & 0xFFFF
	if a.Raw == w && w >= 150 && w <= 1000 { // tenths of a degree
		return ptr(int(w / 10))
	}
	t := int(int8(a.Raw))
	if t == 0 || t < -40 || t > 125 {
		if a.ID == 190 && a.Raw == 0 && a.Current > 0 && a.Current < 100 { // stored as 100 - temperature
			return ptr(100 - a.Current)
		}
		return nil
	}
	return &t
}

// attrHours reads power on hours. Many disks keep milliseconds or minutes in
// the upper bytes, and some old families do not count in hours at all.
func attrHours(model string, a Attribute) uint64 {
	m := strings.ToUpper(model)
	v := a.Raw & 0xFFFFFFFF
	switch {
	case strings.HasPrefix(m, "MAXTOR"):
		return v / 60
	case strings.HasPrefix(m, "FUJITSU"):
		return v / 3600
	case strings.HasPrefix(m, "SAMSUNG SV") || strings.HasPrefix(m, "SAMSUNG SP"):
		return v / 120
	}
	const limit = 50 * 365 * 24
	if v > limit {
		v = a.Raw & 0xFFFFFF
		if v > limit {
			v /= 60
		}
	}
	return v
}

// count reads a sector or event counter. Some disks pack other counters in
// the upper words.
func count(a Attribute) uint64 {
	if a.Raw > 0xFFFF && a.Raw&0xFFFF != 0 && a.Current >= 100 {
		return a.Raw & 0xFFFF
	}
	return a.Raw & 0xFFFFFFFF
}

// lifeLeft finds the remaining SSD life. The normalized value is used since
// its meaning is the same for all vendors.
func lifeLeft(model string, at map[int]Attribute) *int {
	m := strings.ToUpper(model)
	order := []int{231, 202, 233, 177, 169, 173, 232}
	switch {
	case strings.Contains(m, "SAMSUNG"):
		order = []int{177, 231, 233}
	case strings.Contains(m, "INTEL"):
		order = []int{233, 232}
	case isMicron(m):
		order = []int{202, 173}
	case hasAny(m, "SANDISK", "WDC", "WD "): // 169 counts bad blocks here
		order = []int{231, 233, 177, 232}
	}
	for _, id := range order {
		if a, ok := at[id]; ok && a.Current <= 100 && (a.Current > 0 || id == 202 || a.Worst > 0) {
			return ptr(a.Current)
		}
	}
	return nil
}

// applyATA fills the disk from decoded attributes and rates it.
func applyATA(d *Disk, attrs []Attribute) {
	ssd := d.MediaType == "SSD"
	at := map[int]Attribute{}
	for i := range attrs {
		attrs[i].Name = attributeName(attrs[i].ID, ssd)
		at[attrs[i].ID] = attrs[i]
	}
	d.Attributes = attrs
	get := func(id int) *uint64 {
		if a, ok := at[id]; ok {
			return ptr(count(a))
		}
		return nil
	}
	for _, id := range []int{194, 190} {
		if a, ok := at[id]; ok && d.TemperatureC == nil {
			d.TemperatureC = attrTemperature(a)
		}
	}
	if a, ok := at[9]; ok {
		d.PowerOnHours = ptr(attrHours(d.Model, a))
	}
	if a, ok := at[12]; ok {
		d.PowerCycles = ptr(a.Raw & 0xFFFFFFFF)
	}
	d.ReallocatedSectors, d.PendingSectors = get(5), get(197)
	d.UncorrectableSectors, d.CRCErrors = get(198), get(199)
	if u, ok := unitFor(d.Model, ssd, at); ok {
		d.BytesWritten = ptr(mulSat(at[u.id].Raw, u.bytes))
		d.WrittenSource = fmt.Sprintf("ATA attribute %d × %s", u.id, u.name)
		if u.guess {
			d.WrittenSource = fmt.Sprintf("ATA attribute %d × %s (estimated)", u.id, u.name)
		}
		if a, ok := at[242]; ok && u.id != 246 {
			d.BytesRead = ptr(mulSat(a.Raw, u.bytes))
		}
	}
	if ssd {
		d.LifeRemainingPercent = lifeLeft(d.Model, at)
	}
	rateATA(d, at)
}
