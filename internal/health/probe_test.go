package health

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
)

// fakeDevice answers like a disk and checks that only reads are sent.
type fakeDevice struct {
	t        *testing.T
	ata      func(t ataTask, b []byte) error // behind every ATA route that works
	works    string                          // pass, rcv, sat16, sat12
	nvme     bool
	vid, pid uint16
	pages    map[byte][]byte
	timeout  bool
	wrapped  []byte // last JMicron command
	log      []string
}

func (f *fakeDevice) send(route string, t ataTask, b []byte) error {
	f.log = append(f.log, route)
	if f.timeout {
		return errTimeout
	}
	if f.works != route || f.ata == nil {
		return errRejected
	}
	return f.ata(t, b)
}
func (f *fakeDevice) ataPass(t ataTask, b []byte) error  { return f.send("pass", t, b) }
func (f *fakeDevice) smartRcv(t ataTask, b []byte) error { return f.send("rcv", t, b) }
func (f *fakeDevice) usbID() (uint16, uint16)            { return f.vid, f.pid }

func nvmeIdentity() []byte {
	b := bytes.Repeat([]byte{' '}, 72)
	copy(b[4:], "NV0001")
	copy(b[24:], "ACME NVMe")
	copy(b[64:], "1.0")
	return b
}

func (f *fakeDevice) nvmeQuery(identify bool, b []byte) error {
	if !f.nvme {
		return errNoSupport
	}
	if identify {
		copy(b, nvmeIdentity())
	} else {
		copy(b, nvmeLog())
	}
	return nil
}

func (f *fakeDevice) scsi(c []byte, dir direction, b []byte) error {
	if !allowedCDB(c, dir, b) {
		f.t.Errorf("command not allowed: % x", c)
	}
	switch c[0] {
	case 0x85:
		return f.send("sat16", ataTask{c[4], c[6], c[8], c[10], c[12], c[13], c[14]}, b)
	case 0xA1:
		if dir == dirOut {
			f.wrapped = slices.Clone(b)
			return nil
		}
		if c[1] == 0x82 {
			return f.nvmeQuery(f.wrapped[8] == 6, b)
		}
		return f.send("sat12", ataTask{c[3], c[4], c[5], c[6], c[7], c[8], c[9]}, b)
	case 0xE4:
		return f.nvmeQuery(c[3] == 6, b)
	case 0xE6:
		return f.nvmeQuery(c[1] == 6, b)
	case 0x12:
		if f.pages == nil {
			return errRejected
		}
		if c[1] == 0 {
			copy(b[4:], "\x00\x00\x00\x00ACME    SAS DISK        R1  ")
		}
		return nil
	case 0x4D:
		p, ok := f.pages[c[2]&0x3F]
		if !ok {
			return errRejected
		}
		copy(b, p)
		return nil
	}
	return errRejected
}

func goodATA(t ataTask, b []byte) error {
	data, thr := smartSectors(row{5, 0x33, 100, 100, 10, 0}, row{9, 0x32, 100, 100, 0, 50})
	switch t {
	case taskIdentify:
		copy(b, identifySector("ACME DISK 1TB", "WD-TEST0001", 7200))
	case taskData:
		copy(b, data)
	case taskThresholds:
		copy(b, thr)
	}
	return nil
}

func TestRoutes(t *testing.T) {
	for _, c := range []struct {
		name, bus string
		dev       fakeDevice
		source    string
	}{
		{"direct", "SATA", fakeDevice{works: "pass", ata: goodATA}, "ATA SMART (IOCTL_ATA_PASS_THROUGH)"},
		{"receive", "RAID", fakeDevice{works: "rcv", ata: goodATA}, "ATA SMART (SMART_RCV_DRIVE_DATA)"},
		{"usb 16", "USB", fakeDevice{works: "sat16", ata: goodATA}, "ATA SMART over SCSI (SAT 16)"},
		{"usb 12", "USB", fakeDevice{works: "sat12", ata: goodATA}, "ATA SMART over SCSI (SAT 12)"},
		{"nvme", "NVMe", fakeDevice{nvme: true}, "NVMe SMART/Health log (IOCTL_STORAGE_QUERY_PROPERTY)"},
		{"nvme behind RST", "RAID", fakeDevice{nvme: true}, "NVMe SMART/Health log (IOCTL_STORAGE_QUERY_PROPERTY)"},
		{"jmicron", "USB", fakeDevice{nvme: true, vid: 0x152D, pid: 0x0583}, "NVMe SMART/Health log (JMicron USB bridge)"},
		{"realtek", "USB", fakeDevice{nvme: true, vid: 0x0BDA, pid: 0x9210}, "NVMe SMART/Health log (Realtek USB bridge)"},
		{"asmedia", "USB", fakeDevice{nvme: true, vid: 0x174C, pid: 0x2362}, "NVMe SMART/Health log (ASMedia USB bridge)"},
		{"sas", "SAS", fakeDevice{pages: scsiPages()}, "SCSI log pages (LOG SENSE)"},
		{"unknown bridge", "USB", fakeDevice{nvme: true, vid: 0x152D, pid: 0x0561}, ""},
		{"virtual", "RAID", fakeDevice{}, ""},
	} {
		c.dev.t = t
		d := Disk{Model: "Bridge", Serial: "DOCK00", BusType: c.bus, MediaType: "?", Status: StatusUnknown, Health: -1}
		readHealth(&c.dev, &d, false)
		if d.SmartSource != c.source || (c.source == "") != (d.SmartError != "") || (c.source == "") != (d.Health < 0) {
			t.Errorf("%s: %+v", c.name, d)
		}
		if c.bus == "USB" && c.source != "" && (d.Serial == "DOCK00" || d.Model == "Bridge") {
			t.Errorf("%s: bridge identity kept: %s %s", c.name, d.Model, d.Serial)
		}
		if c.name == "sas" && (d.Health != 10 || *d.PowerOnHours != 60 || *d.BytesWritten != 512000 || *d.SCSI.ReferenceTemperatureC != 65) {
			t.Errorf("sas: %+v %+v", d, d.SCSI)
		}
	}
}

func TestTimeoutStopsAttempts(t *testing.T) {
	f := &fakeDevice{t: t, timeout: true}
	d := Disk{BusType: "RAID"}
	readHealth(f, &d, false)
	if len(f.log) != 1 || d.SmartError != "SMART data could not be read: the disk did not answer in time" {
		t.Errorf("%v %s", f.log, d.SmartError)
	}
}

func TestSerialWithMakerPrefix(t *testing.T) {
	f := &fakeDevice{t: t, works: "sat16", ata: goodATA}
	d := Disk{Serial: "TEST0001", BusType: "USB"}
	readHealth(f, &d, false)
	if d.Serial != "TEST0001" || !d.knownAs("WD-TEST0001") || d.Model != "ACME DISK 1TB" || d.MediaType != "HDD" {
		t.Errorf("%+v %v", d, d.aliases)
	}
}

func TestBadChecksum(t *testing.T) {
	n := byte(0)
	changing := func(t ataTask, b []byte) error {
		goodATA(t, b)
		if t == taskData {
			n++
			b[400] = n
		}
		return nil
	}
	d := Disk{BusType: "USB"}
	readHealth(&fakeDevice{t: t, works: "sat16", ata: changing}, &d, false)
	if d.SmartSource != "" || d.Health != -1 {
		t.Errorf("noise accepted: %+v", d)
	}
	constant := func(t ataTask, b []byte) error {
		goodATA(t, b)
		if t == taskData {
			b[400] = 9
		}
		return nil
	}
	d = Disk{BusType: "USB"}
	readHealth(&fakeDevice{t: t, works: "sat16", ata: constant}, &d, false)
	if d.SmartSource == "" {
		t.Errorf("stable data refused: %+v", d)
	}
}

func TestSmartOff(t *testing.T) {
	off := func(t ataTask, b []byte) error {
		if t != taskIdentify {
			return errRejected
		}
		copy(b, identifySector("ACME DISK", "T1", 7200))
		binary.LittleEndian.PutUint16(b[170:], 0)
		fixSum(b)
		return nil
	}
	d := Disk{BusType: "SATA"}
	readHealth(&fakeDevice{t: t, works: "pass", ata: off}, &d, false)
	if d.SmartError != "SMART data could not be read: SMART is turned off on this disk" {
		t.Error(d.SmartError)
	}
}

func TestOnlyReadCommands(t *testing.T) {
	for _, c := range []struct {
		cdb []byte
		dir direction
	}{
		{sat16(ataTask{features: 0xD8, mid: 0x4F, high: 0xC2, command: 0xB0}), dirIn}, // enable SMART
		{sat16(ataTask{features: 0xD4, mid: 0x4F, high: 0xC2, command: 0xB0}), dirIn}, // self test
		{sat12(ataTask{count: 1, command: 0x35}), dirIn},
		{[]byte{0x2A, 0, 0, 0, 0, 0, 0, 0, 1, 0}, dirOut},
		{[]byte{0x04, 0, 0, 0, 0, 0}, dirNone},
		{sat16(taskIdentify), dirOut},
		{[]byte{0xE6, 0x80, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, dirIn}, // NVMe format
		{nil, dirIn},
	} {
		if allowedCDB(c.cdb, c.dir, make([]byte, 512)) {
			t.Errorf("allowed: % x", c.cdb)
		}
	}
}
