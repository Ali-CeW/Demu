package health

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
)

var (
	errNoData    = errors.New("the disk returned no usable data")
	errChecksum  = errors.New("checksum error in the data of the disk")
	errAdmin     = errors.New("administrator rights are required")
	errTimeout   = errors.New("the disk did not answer in time")
	errGone      = errors.New("the disk was removed")
	errRejected  = errors.New("the disk or its adapter rejected the command")
	errSmartOff  = errors.New("SMART is turned off on this disk")
	errNoSupport = errors.New("the disk or its adapter does not support it")
	errBlocked   = errors.New("command is not on the read-only list")
	errNoMedia   = errors.New("no disk in this slot")
)

func setSmartError(d *Disk, err error) {
	d.Health, d.Status = -1, StatusUnknown
	d.SmartError = fmt.Sprintf("SMART data could not be read: %v", err)
}

// ataTask holds the ATA registers of a command.
type ataTask struct{ features, count, low, mid, high, device, command byte }

var (
	taskIdentify   = ataTask{count: 1, command: 0xEC}
	taskData       = ataTask{features: 0xD0, count: 1, mid: 0x4F, high: 0xC2, command: 0xB0}
	taskThresholds = ataTask{features: 0xD1, count: 1, low: 1, mid: 0x4F, high: 0xC2, command: 0xB0}
)

// allowed is the last gate before a command is sent: reading only.
func (t ataTask) allowed() bool {
	return t == taskIdentify || t == taskData || t == taskThresholds
}

type direction byte

const (
	dirNone direction = iota
	dirIn
	dirOut
)

// allowedCDB accepts only the read commands this package uses.
func allowedCDB(c []byte, dir direction, data []byte) bool {
	if len(c) < 6 {
		return false
	}
	if dir == dirOut { // a wrapped NVMe read command for JMicron bridges
		return len(c) == 12 && c[0] == 0xA1 && c[1] == 0x80 && len(data) == 512 &&
			binary.LittleEndian.Uint32(data) == jmicronSignature && nvmeReadOpcode(data[8]) && data[9]|data[10]|data[11] == 0
	}
	switch c[0] {
	case 0x12, 0x4D: // INQUIRY, LOG SENSE
		return c[0] == 0x12 || len(c) == 10 && c[1] == 0 // never save parameters
	case 0x85:
		return len(c) == 16 && c[1] == 4<<1 && ataTask{c[4], c[6], c[8], c[10], c[12], c[13], c[14]}.allowed()
	case 0xA1:
		if len(c) == 12 && c[1] == 0x82 { // JMicron: fetch the answer
			return c[9] == 0
		}
		return len(c) == 12 && c[1] == 4<<1 && ataTask{c[3], c[4], c[5], c[6], c[7], c[8], c[9]}.allowed()
	case 0xE4:
		return len(c) == 16 && nvmeReadOpcode(c[3])
	case 0xE6:
		return len(c) == 16 && nvmeReadOpcode(c[1])
	}
	return false
}

func nvmeReadOpcode(op byte) bool { return op == 0x02 || op == 0x06 } // Get Log Page, Identify

// device sends read commands to one disk.
type device interface {
	ataPass(t ataTask, data []byte) error
	smartRcv(t ataTask, data []byte) error
	scsi(cdb []byte, dir direction, data []byte) error
	nvmeQuery(identify bool, data []byte) error
	usbID() (vendor, product uint16)
}

// fatal errors end all further attempts on a disk.
func fatal(err error) bool { return errors.Is(err, errTimeout) || errors.Is(err, errGone) }

type ataRoute struct {
	name string
	send func(ataTask, []byte) error
}

func sat16(t ataTask) []byte { // ATA PASS-THROUGH (16), PIO data-in, length in the sector count
	return []byte{0x85, 4 << 1, 0x0E, 0, t.features, 0, t.count, 0, t.low, 0, t.mid, 0, t.high, t.device, t.command, 0}
}

func sat12(t ataTask) []byte {
	return []byte{0xA1, 4 << 1, 0x0E, t.features, t.count, t.low, t.mid, t.high, t.device, t.command, 0, 0}
}

func ataRoutes(dev device, bus string) []ataRoute {
	pass := ataRoute{"ATA SMART (IOCTL_ATA_PASS_THROUGH)", dev.ataPass}
	rcv := ataRoute{"ATA SMART (SMART_RCV_DRIVE_DATA)", dev.smartRcv}
	s16 := ataRoute{"ATA SMART over SCSI (SAT 16)", func(t ataTask, b []byte) error { return dev.scsi(sat16(t), dirIn, b) }}
	s12 := ataRoute{"ATA SMART over SCSI (SAT 12)", func(t ataTask, b []byte) error { return dev.scsi(sat12(t), dirIn, b) }}
	switch bus {
	case "USB":
		return []ataRoute{s16, s12}
	case "SATA", "ATA", "RAID":
		return []ataRoute{pass, rcv, s16, s12}
	case "SAS", "SCSI", "Fibre", "iSCSI":
		return []ataRoute{s16, s12, pass}
	case "1394", "Unknown":
		return []ataRoute{s16, s12, pass, rcv}
	}
	return nil
}

// applyIdentity takes over the real names of a disk behind a bridge.
func applyIdentity(d *Disk, model, serial, firmware string) {
	bridged := d.BusType == "USB" || strings.HasPrefix(d.Model, "ATA ") || d.BusType == "NVMe"
	if bridged && model != "" || d.Model == "" {
		d.Model = model
	}
	if bridged && firmware != "" || d.Firmware == "" {
		d.Firmware = firmware
	}
	old := d.Serial
	switch {
	case serial == "" || serial == old:
		return
	case d.BusType == "USB" && len(old) >= 6 && strings.Contains(serial, old):
		// Same number with a maker prefix. Keep the short form, it is also
		// what is seen without administrator rights.
		d.aliases = append(d.aliases, serial)
		return
	case old != "" && !bridged:
		d.aliases = append(d.aliases, serial)
		return
	case old != "" && d.BusType != "USB":
		// The serial of a USB bridge is not an alias: it belongs to the dock.
		d.aliases = append(d.aliases, old)
	}
	d.Serial = serial
}

func (r ataRoute) identify() (ataIdentity, error) {
	var id ataIdentity
	var err error
	for range 2 {
		b := make([]byte, 512)
		if err = r.send(taskIdentify, b); err != nil {
			return id, err
		}
		if id, err = parseIdentify(b); !errors.Is(err, errChecksum) {
			break
		}
	}
	return id, err
}

// smart reads the attribute table. Some cheap SSDs always store a wrong
// checksum, so two identical reads are accepted as well.
func (r ataRoute) smart() ([]Attribute, error) {
	a := make([]byte, 512)
	if err := r.send(taskData, a); err != nil {
		return nil, err
	}
	if sum8(a) != 0 {
		b := make([]byte, 512)
		if err := r.send(taskData, b); err != nil {
			return nil, err
		}
		if sum8(b) != 0 && !bytes.Equal(a, b) {
			return nil, errChecksum
		}
		a = b
	}
	if _, err := parseSmart(a, nil); err != nil {
		return nil, err
	}
	thr := make([]byte, 512)
	if r.send(taskThresholds, thr) != nil {
		thr = nil
	}
	return parseSmart(a, thr)
}

func readATA(dev device, d *Disk) error {
	last := errNoSupport
	found := false
	for _, r := range ataRoutes(dev, d.BusType) {
		id, err := r.identify()
		if fatal(err) {
			return err
		}
		if err != nil {
			if !found {
				last = err
			}
			continue
		}
		if !found {
			found = true
			applyIdentity(d, id.Model, id.Serial, id.Firmware)
			if id.Rotation == 1 {
				d.MediaType = "SSD"
			} else if id.Rotation > 0x400 && id.Rotation < 0xFFFF {
				d.MediaType = "HDD"
			}
		}
		attrs, err := r.smart()
		if err == nil {
			d.SmartSource = r.name
			applyATA(d, attrs)
			return nil
		}
		if fatal(err) {
			return err
		}
		last = err
		if id.SmartKnown && !id.SmartEnabled {
			last = errSmartOff
			if !id.SmartSupported {
				last = errNoSupport
			}
		}
	}
	return last
}

// nvmeRoute reads an NVMe structure: the controller identity or the health log.
type nvmeRoute struct {
	name string
	read func(identify bool, data []byte) error
}

const jmicronSignature = 0x454D564E // "NVME"

func nvmeCommand(identify bool, size int) (op byte, cdw10 uint32) {
	if identify {
		return 0x06, 1
	}
	return 0x02, uint32(size/4-1)<<16 | 0x02
}

func jmicronNVMe(dev device) nvmeRoute {
	return nvmeRoute{"NVMe SMART/Health log (JMicron USB bridge)", func(identify bool, data []byte) error {
		op, cdw10 := nvmeCommand(identify, len(data))
		cdb := func(proto byte, n int) []byte {
			return []byte{0xA1, 0x80 | proto, 0, byte(n >> 16), byte(n >> 8), byte(n), 0, 0, 0, 0, 0, 0}
		}
		cmd := make([]byte, 512)
		binary.LittleEndian.PutUint32(cmd, jmicronSignature)
		cmd[8] = op
		if !identify {
			binary.LittleEndian.PutUint32(cmd[12:], 0xFFFFFFFF)
		}
		binary.LittleEndian.PutUint32(cmd[48:], cdw10)
		if err := dev.scsi(cdb(0, len(cmd)), dirOut, cmd); err != nil {
			return err
		}
		return dev.scsi(cdb(2, len(data)), dirIn, data)
	}}
}

func realtekNVMe(dev device) nvmeRoute {
	return nvmeRoute{"NVMe SMART/Health log (Realtek USB bridge)", func(identify bool, data []byte) error {
		op, cdw10 := nvmeCommand(identify, len(data))
		c := make([]byte, 16)
		c[0], c[1], c[2], c[3], c[4] = 0xE4, byte(len(data)), byte(len(data)>>8), op, byte(cdw10)
		return dev.scsi(c, dirIn, data)
	}}
}

func asmediaNVMe(dev device) nvmeRoute {
	return nvmeRoute{"NVMe SMART/Health log (ASMedia USB bridge)", func(identify bool, data []byte) error {
		op, cdw10 := nvmeCommand(identify, len(data))
		c := make([]byte, 16)
		c[0], c[1], c[3], c[6], c[7] = 0xE6, op, byte(cdw10), byte(cdw10>>24), byte(cdw10>>16)
		return dev.scsi(c, dirIn, data)
	}}
}

// bridgeNVMe returns the vendor route of a known USB to NVMe bridge. Unknown
// bridges never get vendor commands.
func bridgeNVMe(dev device) (nvmeRoute, bool) {
	v, p := dev.usbID()
	switch {
	case v == 0x152D && slices.Contains([]uint16{0x0562, 0x0581, 0x0582, 0x0583, 0x0585, 0x0586, 0xA583}, p):
		return jmicronNVMe(dev), true
	case v == 0x0BDA && slices.Contains([]uint16{0x9210, 0x9211, 0x9220, 0x9221}, p):
		return realtekNVMe(dev), true
	case v == 0x174C && p >= 0x2360 && p <= 0x236F:
		return asmediaNVMe(dev), true
	}
	return nvmeRoute{}, false
}

func readNVMe(r nvmeRoute, d *Disk) error {
	id := make([]byte, 4096)
	if err := r.read(true, id); fatal(err) {
		return err
	} else if err == nil {
		if serial, model, firmware, ok := parseNVMeIdentify(id); ok {
			applyIdentity(d, model, serial, firmware)
			d.MediaType = "NVMe"
		}
	}
	b := make([]byte, 512)
	if err := r.read(false, b); err != nil {
		return err
	}
	n, err := parseNVMeLog(b)
	if err != nil {
		return err
	}
	d.MediaType, d.SmartSource = "NVMe", r.name
	applyNVMe(d, n)
	return nil
}

func queryNVMe(dev device) nvmeRoute {
	return nvmeRoute{"NVMe SMART/Health log (IOCTL_STORAGE_QUERY_PROPERTY)", dev.nvmeQuery}
}

func readSCSI(dev device, d *Disk) error {
	inq := make([]byte, 96)
	if err := dev.scsi([]byte{0x12, 0, 0, 0, byte(len(inq)), 0}, dirIn, inq); err != nil {
		return err
	}
	if uniform(inq) || inq[0]&0x1F != 0 { // direct access devices only
		return errNoSupport
	}
	h := &SCSIHealth{Vendor: clean(inq[8:16]), Product: clean(inq[16:32]), Revision: clean(inq[32:36])}
	vpd := make([]byte, 252)
	if d.Serial == "" && dev.scsi([]byte{0x12, 1, 0x80, 0, byte(len(vpd)), 0}, dirIn, vpd) == nil && vpd[1] == 0x80 {
		d.Serial = clean(vpd[4:min(len(vpd), 4+int(vpd[3]))])
	}
	if d.MediaType == "?" {
		vpd = make([]byte, 64)
		if dev.scsi([]byte{0x12, 1, 0xB1, 0, byte(len(vpd)), 0}, dirIn, vpd) == nil && vpd[1] == 0xB1 {
			if rpm := binary.BigEndian.Uint16(vpd[4:]); rpm == 1 {
				d.MediaType = "SSD"
			} else if rpm > 0x400 && rpm < 0xFFFF {
				d.MediaType = "HDD"
			}
		}
	}
	page := func(p byte) ([]byte, error) {
		b := make([]byte, 1024)
		return b, dev.scsi([]byte{0x4D, 0, 0x40 | p, 0, 0, 0, 0, byte(len(b) >> 8), byte(len(b) & 0xFF), 0}, dirIn, b)
	}
	list, err := page(0)
	if err != nil {
		return err
	}
	rated := false
	for _, p := range supportedPages(list) {
		b, err := page(p)
		if fatal(err) {
			return err
		}
		if err == nil && h.addLogPage(p, b) && slices.Contains([]byte{0x2F, 0x02, 0x03, 0x11}, p) {
			rated = true
		}
	}
	if !rated { // virtual RAID volumes end up here
		return errNoSupport
	}
	d.SmartSource = "SCSI log pages (LOG SENSE)"
	applySCSI(d, h)
	return nil
}

// readHealth tries all ways to read the health of a disk and rates it.
func readHealth(dev device, d *Disk, removable bool) {
	if d.BusType == "NVMe" {
		if err := readNVMe(queryNVMe(dev), d); err != nil {
			setSmartError(d, err)
		}
		return
	}
	err := readATA(dev, d)
	if err == nil {
		return
	}
	// The first error is the one worth showing, later ways only replace it
	// when they time out.
	try := func(f func() error) bool {
		if fatal(err) {
			return false
		}
		e := f()
		if e == nil {
			err = nil
		} else if fatal(e) {
			err = e
		}
		return e == nil
	}
	// A disk that answered IDENTIFY is ATA, nothing else will work on it.
	done := errors.Is(err, errSmartOff) || errors.Is(err, errChecksum)
	if !done && !removable && d.BusType == "USB" {
		if r, ok := bridgeNVMe(dev); ok && try(func() error { return readNVMe(r, d) }) {
			return
		}
	}
	if !done && d.BusType == "RAID" && try(func() error { return readNVMe(queryNVMe(dev), d) }) {
		return
	}
	if !done && !removable && !slices.Contains([]string{"SATA", "ATA"}, d.BusType) && try(func() error { return readSCSI(dev, d) }) {
		return
	}
	setSmartError(d, err)
}
