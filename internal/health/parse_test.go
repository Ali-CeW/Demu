package health

import (
	"encoding/binary"
	"math/rand/v2"
	"strings"
	"testing"
)

func fixSum(b []byte) []byte {
	b[511] = 0
	b[511] = -sum8(b[:512])
	return b
}

func putATA(b []byte, s string) { // swapped characters, padded with spaces
	for i := range b {
		c := byte(' ')
		if i < len(s) {
			c = s[i]
		}
		b[i^1] = c
	}
}

func identifySector(model, serial string, rotation uint16) []byte {
	b := make([]byte, 512)
	putATA(b[20:40], serial)
	putATA(b[46:54], "FW01")
	putATA(b[54:94], model)
	le := binary.LittleEndian
	le.PutUint16(b[2*82:], 1)
	le.PutUint16(b[2*83:], 0x4000)
	le.PutUint16(b[2*85:], 1)
	le.PutUint16(b[2*217:], rotation)
	b[510] = 0xA5
	return fixSum(b)
}

type row struct {
	id, flags, cur, worst, thr byte
	raw                        uint64
}

func smartSectors(rows ...row) (data, thr []byte) {
	data, thr = make([]byte, 512), make([]byte, 512)
	data[0], thr[0] = 16, 16
	for i, r := range rows {
		e := data[2+12*i:]
		e[0], e[1], e[3], e[4] = r.id, r.flags, r.cur, r.worst
		for j := range 6 {
			e[5+j] = byte(r.raw >> (8 * j))
		}
		thr[2+12*i], thr[3+12*i] = r.id, r.thr
	}
	return fixSum(data), fixSum(thr)
}

func ataDisk(t *testing.T, model, media string, rows ...row) Disk {
	t.Helper()
	attrs, err := parseSmart(smartSectors(rows...))
	if err != nil {
		t.Fatal(err)
	}
	d := Disk{Model: model, MediaType: media}
	applyATA(&d, attrs)
	return d
}

func eq[T comparable](t *testing.T, what string, got *T, want T) {
	t.Helper()
	if got == nil || *got != want {
		if got == nil {
			t.Errorf("%s: got nil, want %v", what, want)
		} else {
			t.Errorf("%s: got %v, want %v", what, *got, want)
		}
	}
}

func TestIdentify(t *testing.T) {
	b := identifySector("ACME SSD 500GB", "  TEST0001", 1)
	id, err := parseIdentify(b)
	if err != nil || id.Model != "ACME SSD 500GB" || id.Serial != "TEST0001" || id.Firmware != "FW01" || id.Rotation != 1 || !id.SmartEnabled {
		t.Fatalf("%+v %v", id, err)
	}
	b[60] ^= 1
	if _, err := parseIdentify(b); err != errChecksum {
		t.Fatalf("bad checksum accepted: %v", err)
	}
	for _, v := range []byte{0, 0xFF, 0x50} {
		if _, err := parseIdentify([]byte(strings.Repeat(string([]byte{v}), 512))); err == nil {
			t.Fatalf("uniform %x accepted", v)
		}
	}
}

func TestHealthySSD(t *testing.T) {
	d := ataDisk(t, "Samsung SSD 870 EVO 1TB", "SSD",
		row{5, 0x33, 100, 100, 10, 0}, row{9, 0x32, 98, 98, 0, 8213}, row{12, 0x32, 99, 99, 0, 120},
		row{177, 0x13, 97, 97, 0, 40}, row{190, 0x32, 69, 50, 0, 31}, row{241, 0x32, 99, 99, 0, 1000000})
	eq(t, "hours", d.PowerOnHours, 8213)
	eq(t, "cycles", d.PowerCycles, 120)
	eq(t, "temperature", d.TemperatureC, 31)
	eq(t, "written", d.BytesWritten, 512000000)
	eq(t, "life", d.LifeRemainingPercent, 97)
	if d.Health != 97 || d.Status != StatusGood || len(d.Problems) != 0 || !d.Attributes[0].PreFail || d.Attributes[0].Threshold != 10 {
		t.Errorf("%+v", d)
	}
}

func TestHDDProblems(t *testing.T) {
	d := ataDisk(t, "ACME HDD", "HDD", row{5, 0x33, 100, 100, 10, 13}, row{194, 0x22, 40, 60, 0, 0x003C0012_0028})
	eq(t, "packed temperature", d.TemperatureC, 40)
	eq(t, "reallocated", d.ReallocatedSectors, 13)
	if d.Health != 74 || d.Status != StatusWarning || d.Problems[0] != "Reallocated sectors: 13" {
		t.Errorf("%d %s %v", d.Health, d.Status, d.Problems)
	}
	if d = ataDisk(t, "ACME HDD", "HDD", row{197, 0x12, 100, 100, 0, 1}); d.Status != StatusWarning {
		t.Errorf("one pending sector: %d %s", d.Health, d.Status)
	}
	if d = ataDisk(t, "ACME HDD", "HDD", row{1, 0x0F, 5, 5, 6, 0}); d.Health != 10 || d.Status != StatusCritical {
		t.Errorf("pre-fail: %d %s", d.Health, d.Status)
	}
	if d = ataDisk(t, "ACME HDD", "HDD", row{194, 0x22, 45, 60, 0, 55}); d.Health != 100 || d.Status != StatusWarning {
		t.Errorf("heat: %d %s", d.Health, d.Status)
	}
	if d = ataDisk(t, "ACME HDD", "HDD", row{190, 0x22, 40, 30, 45, 35}, row{199, 0x3E, 200, 200, 0, 5000}); d.Status != StatusGood {
		t.Errorf("airflow limit and CRC: %d %v", d.Health, d.Problems)
	}
}

func TestQuirks(t *testing.T) {
	for _, c := range []struct {
		model string
		raw   uint64
		want  uint64
	}{
		{"ST1000", 0x1234_0000_0000 | 21000, 21000}, {"MAXTOR 6Y", 60000, 1000}, {"ACME", 0xAB00_2710, 10000},
	} {
		if got := attrHours(c.model, Attribute{ID: 9, Raw: c.raw}); got != c.want {
			t.Errorf("hours %s: %d, want %d", c.model, got, c.want)
		}
	}
	for _, c := range []struct {
		a    Attribute
		want int
	}{
		{Attribute{ID: 194, Raw: 293}, 29}, {Attribute{ID: 194, Raw: 0xFFFB}, -5}, {Attribute{ID: 190, Raw: 0, Current: 65}, 35},
		{Attribute{ID: 190, Raw: 0x1E1C_001D}, 29},
	} {
		eq(t, "temperature", attrTemperature(c.a), c.want)
	}
	if attrTemperature(Attribute{ID: 194}) != nil {
		t.Error("0 degrees accepted")
	}
	for _, c := range []struct {
		model  string
		rows   []row
		want   uint64
		source string
	}{
		{"INTEL SSDSC2BB", []row{{241, 0, 100, 100, 0, 100}}, 100 * mib32, "ATA attribute 241 × 32 MiB"},
		{"INTEL SSDSA2", []row{{225, 0, 100, 100, 0, 100}}, 100 * mib32, "ATA attribute 225 × 32 MiB"},
		{"KINGSTON SA400", []row{{241, 0, 100, 100, 0, 7}}, 7 * gib, "ATA attribute 241 × 1 GiB"},
		{"CT500MX500SSD1", []row{{246, 0, 100, 100, 0, 7}}, 7 * 512, "ATA attribute 246 × 512 B"},
		{"ACME", []row{{241, 0, 100, 100, 0, 5000}, {9, 0, 100, 100, 0, 900}}, 5000 * gib, "ATA attribute 241 × 1 GiB (estimated)"},
		{"ACME", []row{{241, 0, 100, 100, 0, 1 << 32}}, 512 << 32, "ATA attribute 241 × 512 B"},
	} {
		d := ataDisk(t, c.model, "SSD", c.rows...)
		eq(t, c.model, d.BytesWritten, c.want)
		if d.WrittenSource != c.source {
			t.Errorf("%s: %s", c.model, d.WrittenSource)
		}
	}
}

func nvmeLog() []byte {
	b := make([]byte, 512)
	le := binary.LittleEndian
	le.PutUint16(b[1:], 273+43)
	b[3], b[4], b[5] = 100, 5, 18
	le.PutUint64(b[32:], 2000)
	le.PutUint64(b[48:], 1000)
	le.PutUint64(b[112:], 30)
	le.PutUint64(b[128:], 400)
	le.PutUint32(b[192:], 7)
	le.PutUint16(b[200:], 273+50)
	return b
}

func TestNVMe(t *testing.T) {
	n, err := parseNVMeLog(nvmeLog())
	if err != nil {
		t.Fatal(err)
	}
	d := Disk{}
	applyNVMe(&d, n)
	eq(t, "written", d.BytesWritten, 512000000)
	if d.Health != 82 || d.Status != StatusGood || n.WarningTempMinutes != 7 || len(n.TemperatureSensorsC) != 1 || n.TemperatureSensorsC[0] != 50 {
		t.Errorf("%+v %+v", d, n)
	}
	b := nvmeLog()
	b[0] = 8
	n, _ = parseNVMeLog(b)
	applyNVMe(&d, n)
	if d.Health != 10 || d.Status != StatusCritical {
		t.Errorf("read-only: %+v", d)
	}
	b[5] = 255
	b[0] = 0
	b[56] = 1 // above 64 bits
	n, _ = parseNVMeLog(b)
	applyNVMe(&d, n)
	if d.Health != 0 || *d.BytesWritten != ^uint64(0) {
		t.Errorf("worn out: %+v", d)
	}
}

func TestSense(t *testing.T) {
	fixed := make([]byte, 18)
	fixed[0], fixed[2], fixed[12], fixed[13] = 0x70, 5, 0x20, 0
	if s := parseSense(fixed); !s.failed() || s.ASC != 0x20 {
		t.Errorf("%+v", s)
	}
	desc := []byte{0x72, 1, 0, 0x1D, 0, 0, 0, 14, 9, 12, 0, 0, 0, 1, 0, 0, 0, 0x4F, 0, 0xC2, 0, 0x50}
	if s := parseSense(desc); !s.HasATA || s.ATAState != 0x50 || s.failed() {
		t.Errorf("%+v", s)
	}
	desc[21], desc[11] = 0x51, 4
	if s := parseSense(desc); !s.failed() || s.ATAError != 4 {
		t.Errorf("%+v", s)
	}
}

func logPage(page byte, params map[uint16][]byte) []byte {
	b := []byte{page, 0, 0, 0}
	for k, v := range params {
		b = append(b, byte(k>>8), byte(k), 3, byte(len(v)))
		b = append(b, v...)
	}
	binary.BigEndian.PutUint16(b[2:], uint16(len(b)-4))
	return append(b, make([]byte, 64)...)
}

func scsiPages() map[byte][]byte {
	general := make([]byte, 64)
	binary.BigEndian.PutUint64(general[16:], 1000)
	binary.BigEndian.PutUint64(general[24:], 2000)
	return map[byte][]byte{
		0x00: {0, 0, 0, 6, 0x00, 0x03, 0x0D, 0x15, 0x19, 0x2F},
		0x03: logPage(0x03, map[uint16][]byte{6: {0, 0, 0, 2}}),
		0x0D: logPage(0x0D, map[uint16][]byte{0: {0, 44}, 1: {0, 65}}),
		0x15: logPage(0x15, map[uint16][]byte{0: {0, 0, 0x0E, 0x10, 0, 0, 0, 0}}),
		0x19: logPage(0x19, map[uint16][]byte{1: general}),
		0x2F: logPage(0x2F, map[uint16][]byte{0: {0x5D, 0x10, 44, 0}}),
	}
}

func TestDescriptor(t *testing.T) {
	b := make([]byte, 120)
	le := binary.LittleEndian
	le.PutUint32(b[12:], 40)
	le.PutUint32(b[16:], 50)
	le.PutUint32(b[20:], 0xFFFFFFFF)
	le.PutUint32(b[24:], 80)
	le.PutUint32(b[28:], 7)
	b[10] = 1
	copy(b[40:], "ACME    ")
	copy(b[50:], "Disk 1  ")
	copy(b[80:], "   TEST01  ")
	d, ok := parseDescriptor(b)
	if !ok || d != (descriptor{"ACME Disk 1", "TEST01", "", "USB", true}) {
		t.Errorf("%+v", d)
	}
}

// Broken devices return anything; no parser may panic or read out of range.
func TestRandomBuffers(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	seedA, seedT := smartSectors(row{5, 1, 1, 1, 1, 1}, row{9, 1, 1, 1, 1, 1})
	seeds := [][]byte{identifySector("ACME", "T1", 1), seedA, seedT, nvmeLog(), nil}
	for _, p := range scsiPages() {
		seeds = append(seeds, p)
	}
	models := []string{"", "INTEL", "SAMSUNG", "CT1SSD", "SANDISK", "MAXTOR", "X"}
	for i := range 200000 {
		b := append([]byte(nil), seeds[rnd.IntN(len(seeds))]...)
		if i%3 == 0 {
			b = make([]byte, rnd.IntN(600))
			for j := range b {
				b[j] = byte(rnd.Uint32())
			}
		}
		for range rnd.IntN(8) {
			if len(b) > 0 {
				b[rnd.IntN(len(b))] = byte(rnd.Uint32())
			}
		}
		if len(b) > 0 && i%2 == 0 {
			b = b[:rnd.IntN(len(b)+1)]
		}
		parseIdentify(b)
		parseDescriptor(b)
		parseNVMeIdentify(b)
		parseSense(b)
		parseExtents(b)
		supportedPages(b)
		if n, err := parseNVMeLog(b); err == nil {
			checkRange(t, func(d *Disk) { applyNVMe(d, n) })
		}
		if a, err := parseSmart(b, b); err == nil {
			checkRange(t, func(d *Disk) {
				d.Model, d.MediaType = models[i%len(models)], []string{"SSD", "HDD", "?"}[i%3]
				applyATA(d, a)
			})
		}
		h := &SCSIHealth{}
		for _, p := range healthPages {
			h.addLogPage(p, b)
			if len(b) > 0 {
				b[0] = p
				h.addLogPage(p, b)
			}
		}
		checkRange(t, func(d *Disk) { applySCSI(d, h) })
	}
}

func checkRange(t *testing.T, f func(*Disk)) {
	t.Helper()
	var d Disk
	f(&d)
	if d.Health < 0 || d.Health > 100 || d.Status == "" {
		t.Fatalf("bad rating: %+v", d)
	}
}

func FuzzParsers(f *testing.F) {
	f.Add(nvmeLog())
	f.Add(identifySector("ACME", "T1", 1))
	f.Fuzz(func(t *testing.T, b []byte) {
		parseIdentify(b)
		parseSmart(b, b)
		parseNVMeLog(b)
		parseSense(b)
		parseDescriptor(b)
		parseExtents(b)
		for _, p := range healthPages {
			new(SCSIHealth).addLogPage(p, b)
		}
	})
}
