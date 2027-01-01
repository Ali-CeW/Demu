package health

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	ioctlQueryProperty   = 0x002D1400
	ioctlDeviceNumber    = 0x002D1080
	ioctlGeometryEx      = 0x000700A0
	ioctlVolumeExtents   = 0x00560000
	ioctlScsiAddress     = 0x00041018
	ioctlScsiPassDirect  = 0x0004D014
	ioctlAtaPass         = 0x0004D02C
	ioctlSmartRcv        = 0x0007C088
	propertyDevice       = 0
	propertySeekPenalty  = 7
	propertyAdapterProto = 49
	propertyDeviceProto  = 50

	commandSeconds = 10 // time limit given to the driver
	queryTimeout   = 5 * time.Second
	commandTimeout = (commandSeconds + 2) * time.Second
)

func isElevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// handle is an overlapped device handle. Every request has a time limit.
type handle struct {
	h     windows.Handle
	stuck bool // a request never came back, the handle closes when it does
}

func openDevice(path string, access uint32) (*handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, mapError(err)
	}
	return &handle{h: h}, nil
}

func (d *handle) close() {
	if !d.stuck {
		windows.CloseHandle(d.h)
	}
}

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return errAdmin
	case errors.Is(err, windows.ERROR_SEM_TIMEOUT), errors.Is(err, windows.ERROR_OPERATION_ABORTED):
		return errTimeout
	case errors.Is(err, windows.ERROR_FILE_NOT_FOUND), errors.Is(err, windows.ERROR_PATH_NOT_FOUND),
		errors.Is(err, windows.ERROR_DEVICE_NOT_CONNECTED), errors.Is(err, windows.ERROR_NO_SUCH_DEVICE),
		errors.Is(err, windows.ERROR_DEV_NOT_EXIST), errors.Is(err, windows.ERROR_DEVICE_REMOVED):
		return errGone
	case errors.Is(err, windows.ERROR_NOT_READY), errors.Is(err, windows.ERROR_NO_MEDIA_IN_DRIVE):
		return errNoMedia
	case errors.Is(err, windows.ERROR_INVALID_FUNCTION), errors.Is(err, windows.ERROR_NOT_SUPPORTED),
		errors.Is(err, windows.ERROR_INVALID_PARAMETER):
		return errNoSupport
	}
	return errRejected
}

// request owns the memory the driver may still write to after a time-out.
type request struct {
	ov   windows.Overlapped
	in   []byte
	out  []byte
	data []byte
	pin  runtime.Pinner
}

func first(b []byte) *byte {
	if len(b) == 0 {
		return nil
	}
	return &b[0]
}

// ioctl sends one request and waits for it. The data buffer is not passed to
// Windows here, it is only kept alive when "in" holds a pointer to it.
func (d *handle) ioctl(code uint32, in, out, data []byte, timeout time.Duration) (int, error) {
	if d.stuck {
		return 0, errTimeout
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	r := &request{in: in, out: out, data: data}
	r.ov.HEvent = ev
	r.pin.Pin(r)
	for _, b := range [][]byte{in, out, data} {
		if len(b) > 0 {
			r.pin.Pin(&b[0])
		}
	}
	release := func() {
		r.pin.Unpin()
		windows.CloseHandle(ev)
	}
	err = windows.DeviceIoControl(d.h, code, first(in), uint32(len(in)), first(out), uint32(len(out)), nil, &r.ov)
	if err != nil && !errors.Is(err, windows.ERROR_IO_PENDING) {
		release()
		return 0, err
	}
	late := false
	if s, _ := windows.WaitForSingleObject(ev, uint32(timeout/time.Millisecond)); s != windows.WAIT_OBJECT_0 {
		late = true
		windows.CancelIoEx(d.h, &r.ov)
		if s, _ = windows.WaitForSingleObject(ev, 1000); s != windows.WAIT_OBJECT_0 {
			d.stuck = true
			h := d.h
			go func() {
				windows.WaitForSingleObject(ev, windows.INFINITE)
				release()
				windows.CloseHandle(h)
			}()
			return 0, errTimeout
		}
	}
	var n uint32
	err = windows.GetOverlappedResult(d.h, &r.ov, &n, false)
	release()
	if err != nil && late {
		err = errTimeout
	}
	return int(n), err
}

func (d *handle) query(property uint32, out []byte) (int, error) {
	in := make([]byte, 12)
	binary.LittleEndian.PutUint32(in, property)
	return d.ioctl(ioctlQueryProperty, in, out, nil, queryTimeout)
}

func (d *handle) descriptor() ([]byte, error) {
	b := make([]byte, 4096)
	n, err := d.query(propertyDevice, b)
	return b[:max(0, min(n, len(b)))], err
}

// basics reads everything that needs no special rights.
func (h *handle) basics(index int) (d Disk, desc []byte, removable bool, err error) {
	d = Disk{Index: index, Path: fmt.Sprintf(`\\.\PhysicalDrive%d`, index), MediaType: "?", CollectedAt: time.Now()}
	setSmartError(&d, errTimeout) // replaced when reading goes on
	desc, err = h.descriptor()
	if err != nil {
		return d, nil, false, mapError(err)
	}
	p, ok := parseDescriptor(desc)
	if !ok {
		return d, nil, false, errNoData
	}
	d.Model, d.Serial, d.Firmware, d.BusType, removable = p.Model, p.Serial, p.Firmware, p.Bus, p.Removable

	g := make([]byte, 256)
	_, gerr := h.ioctl(ioctlGeometryEx, nil, g, nil, queryTimeout)
	if gerr == nil {
		d.BytesPerSector = binary.LittleEndian.Uint32(g[20:])
		d.SizeBytes = max(0, int64(binary.LittleEndian.Uint64(g[24:])))
	}
	gerr = mapError(gerr)
	if gerr == errGone {
		return d, desc, removable, errGone
	}
	if d.BusType == "NVMe" {
		d.MediaType = "NVMe"
	} else if d.SizeBytes > 0 {
		s := make([]byte, 12)
		if n, err := h.query(propertySeekPenalty, s); err == nil && n >= 9 {
			d.MediaType = "SSD"
			if s[8] != 0 {
				d.MediaType = "HDD"
			}
		}
	}
	return d, desc, removable, gerr
}

// probeDisk reads one disk. It returns false when there is none. publish gets the
// basics and decides whether the health is read as well.
func probeDisk(index int, publish func(Disk) bool) (Disk, bool) {
	path := fmt.Sprintf(`\\.\PhysicalDrive%d`, index)
	h, err := openDevice(path, 0)
	if err != nil {
		return Disk{}, false
	}
	defer h.close()
	d, desc, removable, err := h.basics(index)
	if err == errGone || desc == nil {
		return d, false
	}
	if !publish(d) {
		return d, true
	}
	if d.SizeBytes == 0 && (err == errNoMedia || removable) {
		setSmartError(&d, errNoMedia)
		return d, true
	}
	w := &winDevice{handle: h, index: index}
	if d.BusType != "NVMe" {
		rw, err := openDevice(path, windows.GENERIC_READ|windows.GENERIC_WRITE) // pass-through needs both
		if err != nil {
			setSmartError(&d, err)
			return d, err != errGone
		}
		defer rw.close()
		// The number may belong to another disk by now.
		if again, err := rw.descriptor(); err != nil || !bytes.Equal(again, desc) {
			return d, false
		}
		w.handle = rw
		if d.BusType == "USB" {
			defer lockPort(h)()
		}
	}
	d.SmartError, d.Status, d.Health = "", StatusUnknown, -1
	readHealth(w, &d, removable)
	// A disk pulled out during the reading must not stay in the list.
	again, err := openDevice(path, 0)
	if err != nil {
		return d, false
	}
	defer again.close()
	if b, err := again.descriptor(); err != nil && mapError(err) == errGone || err == nil && !bytes.Equal(b, desc) {
		return d, false
	}
	return d, true
}

// Two slots of one dock share a bridge, which may mix up parallel commands.
var (
	portMu    sync.Mutex
	portLocks = map[byte]chan struct{}{}
)

func lockPort(h *handle) (unlock func()) {
	b := make([]byte, 8)
	if _, err := h.ioctl(ioctlScsiAddress, nil, b, nil, queryTimeout); err != nil {
		return func() {}
	}
	portMu.Lock()
	c := portLocks[b[4]]
	if c == nil {
		c = make(chan struct{}, 1)
		portLocks[b[4]] = c
	}
	portMu.Unlock()
	select {
	case c <- struct{}{}:
		return func() { <-c }
	case <-time.After(8 * time.Second): // the other slot hangs, go on without the lock
		return func() {}
	}
}

// winDevice sends pass-through commands. Every command is checked against
// the read-only list first.
type winDevice struct {
	*handle
	index int
}

type ataPassEx struct {
	Length, Flags                      uint16
	PathID, TargetID, Lun, Reserved    uint8
	DataLength, TimeOut, ReservedUlong uint32
	DataOffset                         uintptr
	PreviousTaskFile, CurrentTaskFile  [8]byte
}

func structBytes[T any](b []byte, v *T) {
	copy(b, unsafe.Slice((*byte)(unsafe.Pointer(v)), unsafe.Sizeof(*v)))
}

func (w *winDevice) ataPass(t ataTask, data []byte) error {
	if !t.allowed() {
		return errBlocked
	}
	var p ataPassEx
	size := int(unsafe.Sizeof(p))
	p.Length, p.Flags = uint16(size), 0x01|0x02 // drive ready required, data in
	p.DataLength, p.TimeOut, p.DataOffset = uint32(len(data)), commandSeconds, uintptr(size)
	p.CurrentTaskFile = [8]byte{t.features, t.count, t.low, t.mid, t.high, t.device, t.command}
	b := make([]byte, size+len(data))
	structBytes(b, &p)
	n, err := w.ioctl(ioctlAtaPass, b, b, nil, commandTimeout)
	if err != nil {
		return mapError(err)
	}
	// The status register sits at index 6 of CurrentTaskFile, the last field.
	status := b[int(unsafe.Offsetof(p.CurrentTaskFile))+6]
	if n < size+len(data) || status&0x21 != 0 {
		return errRejected
	}
	copy(data, b[size:])
	return nil
}

func (w *winDevice) smartRcv(t ataTask, data []byte) error {
	if !t.allowed() {
		return errBlocked
	}
	in := make([]byte, 33) // SENDCMDINPARAMS, packed
	binary.LittleEndian.PutUint32(in, uint32(len(data)))
	dev := byte(0xA0)
	copy(in[4:], []byte{t.features, t.count, max(t.low, 1), t.mid, t.high, dev, t.command})
	in[12] = byte(w.index)
	out := make([]byte, 16+len(data)) // SENDCMDOUTPARAMS
	n, err := w.ioctl(ioctlSmartRcv, in, out, nil, commandTimeout)
	if err != nil {
		return mapError(err)
	}
	if n < len(out) || out[4] != 0 {
		return errRejected
	}
	copy(data, out[16:])
	return nil
}

type scsiPassDirect struct {
	Length                         uint16
	Status, PathID, TargetID, Lun  uint8
	CdbLength, SenseLength, DataIn uint8
	DataLength, TimeOut            uint32
	Data                           uintptr
	SenseOffset                    uint32
	Cdb                            [16]byte
}

const senseSize = 64

// aligned returns page aligned memory, which suits every adapter.
func aligned(n int) []byte {
	b := make([]byte, n+4096)
	skip := int(-uintptr(unsafe.Pointer(&b[0])) & 4095)
	return b[skip : skip+n : skip+n]
}

func (w *winDevice) scsi(cdb []byte, dir direction, data []byte) error {
	if !allowedCDB(cdb, dir, data) {
		return errBlocked
	}
	buf := aligned(max(len(data), 1))
	if dir == dirOut {
		copy(buf, data)
	}
	var p scsiPassDirect
	size := int(unsafe.Sizeof(p))
	p.Length, p.CdbLength, p.SenseLength = uint16(size), uint8(len(cdb)), senseSize
	p.SenseOffset, p.TimeOut, p.DataLength = uint32(size), commandSeconds, uint32(len(data))
	p.DataIn = map[direction]uint8{dirOut: 0, dirIn: 1, dirNone: 2}[dir]
	copy(p.Cdb[:], cdb)
	// The buffer is pinned by ioctl before Windows sees the address and Go
	// does not move heap memory in between.
	p.Data = uintptr(unsafe.Pointer(&buf[0]))
	b := make([]byte, size+senseSize)
	structBytes(b, &p)
	_, err := w.ioctl(ioctlScsiPassDirect, b, b, buf, commandTimeout)
	if err != nil {
		return mapError(err)
	}
	if status := b[2]; status != 0 {
		if s := parseSense(b[size:]); status != 2 || !s.Valid || s.failed() {
			return errRejected
		}
	}
	if dir == dirIn {
		copy(data, buf)
	}
	return nil
}

func (w *winDevice) nvmeQuery(identify bool, data []byte) error {
	const head = 8 // property id and query type, or version and size in the answer
	const proto = 40
	b := make([]byte, head+proto+len(data))
	le := binary.LittleEndian
	last := error(errNoSupport)
	for _, property := range []uint32{propertyDeviceProto, propertyAdapterProto} {
		clear(b)
		le.PutUint32(b, property)
		le.PutUint32(b[8:], 3) // NVMe
		if identify {
			le.PutUint32(b[12:], 1)
			le.PutUint32(b[16:], 1) // controller
		} else {
			le.PutUint32(b[12:], 2)
			le.PutUint32(b[16:], 2) // health log
		}
		le.PutUint32(b[24:], proto)
		le.PutUint32(b[28:], uint32(len(data)))
		n, err := w.ioctl(ioctlQueryProperty, b, b, nil, commandTimeout)
		if err != nil {
			if last = mapError(err); fatal(last) {
				return last
			}
			continue
		}
		off, size := uint64(head)+uint64(le.Uint32(b[24:])), uint64(le.Uint32(b[28:]))
		if off < head+proto || size < uint64(min(len(data), 512)) || off+min(size, uint64(len(data))) > uint64(min(n, len(b))) {
			last = errNoData
			continue
		}
		copy(data, b[off:off+min(size, uint64(len(data)))])
		return nil
	}
	return last
}

var (
	cfgmgr          = windows.NewLazySystemDLL("cfgmgr32.dll")
	procLocateNode  = cfgmgr.NewProc("CM_Locate_DevNodeW")
	procGetParent   = cfgmgr.NewProc("CM_Get_Parent")
	procGetDeviceID = cfgmgr.NewProc("CM_Get_Device_IDW")
	usbPattern      = regexp.MustCompile(`(?i)^USB\\VID_([0-9A-F]{4})&PID_([0-9A-F]{4})`)
	diskInterface   = windows.GUID{Data1: 0x53F56307, Data2: 0xB6BF, Data3: 0x11D0, Data4: [8]byte{0x94, 0xF2, 0x00, 0xA0, 0xC9, 0x1E, 0xFB, 0x8B}}
)

// usbID finds the USB ids of the bridge by walking up the device tree.
func (w *winDevice) usbID() (vendor, product uint16) {
	paths, err := windows.CM_Get_Device_Interface_List("", &diskInterface, 0)
	if err != nil {
		return
	}
	for _, path := range paths {
		if deviceNumber(path) != w.index {
			continue
		}
		id := strings.TrimPrefix(path, `\\?\`)
		if i := strings.LastIndex(id, "#{"); i > 0 {
			id = id[:i]
		}
		return usbParent(strings.ReplaceAll(id, "#", `\`))
	}
	return
}

func usbParent(instance string) (vendor, product uint16) {
	p, err := windows.UTF16PtrFromString(instance)
	if err != nil || cfgmgr.Load() != nil {
		return
	}
	var node uint32
	if r, _, _ := procLocateNode.Call(uintptr(unsafe.Pointer(&node)), uintptr(unsafe.Pointer(p)), 0); r != 0 {
		return
	}
	for range 4 {
		var parent uint32
		if r, _, _ := procGetParent.Call(uintptr(unsafe.Pointer(&parent)), uintptr(node), 0); r != 0 {
			return
		}
		node = parent
		buf := make([]uint16, 512)
		if r, _, _ := procGetDeviceID.Call(uintptr(node), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0); r != 0 {
			return
		}
		if m := usbPattern.FindStringSubmatch(windows.UTF16ToString(buf)); m != nil {
			v, _ := strconv.ParseUint(m[1], 16, 16)
			p, _ := strconv.ParseUint(m[2], 16, 16)
			return uint16(v), uint16(p)
		}
	}
	return
}

// deviceNumber returns the PhysicalDrive number behind a path, or -1.
func deviceNumber(path string) int {
	h, err := openDevice(path, 0)
	if err != nil {
		return -1
	}
	defer h.close()
	b := make([]byte, 12)
	if _, err := h.ioctl(ioctlDeviceNumber, nil, b, nil, queryTimeout); err != nil {
		return -1
	}
	return int(int32(binary.LittleEndian.Uint32(b[4:])))
}

// volumeDisks lists the disks a volume is stored on.
func volumeDisks(path string) ([]int, error) {
	h, err := openDevice(path, 0)
	if err != nil {
		return nil, err
	}
	defer h.close()
	b := make([]byte, 8+24*128)
	n, err := h.ioctl(ioctlVolumeExtents, nil, b, nil, queryTimeout)
	if err != nil {
		return nil, mapError(err)
	}
	return parseExtents(b[:min(n, len(b))]), nil
}

func parseExtents(b []byte) (disks []int) {
	if len(b) < 8 {
		return nil
	}
	count := binary.LittleEndian.Uint32(b)
	for p := 8; count > 0 && p+24 <= len(b); p, count = p+24, count-1 {
		disks = append(disks, int(binary.LittleEndian.Uint32(b[p:])))
	}
	return disks
}

func readVolumes() (volumeInfo, error) {
	v := volumeInfo{letters: map[int][]string{}, system: map[int]bool{}}
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return v, err
	}
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		letter := string(rune('A'+i)) + ":"
		root, _ := windows.UTF16PtrFromString(letter + `\`)
		if t := windows.GetDriveType(root); t != windows.DRIVE_FIXED && t != windows.DRIVE_REMOVABLE {
			continue
		}
		disks, _ := volumeDisks(`\\.\` + letter)
		seen := map[int]bool{}
		for _, n := range disks {
			if !seen[n] {
				seen[n] = true
				v.letters[n] = append(v.letters[n], letter)
			}
		}
	}
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return v, err
	}
	disks, err := volumeDisks(`\\.\` + dir[:2])
	if err != nil {
		return v, err
	}
	// The boot files may be on another disk than Windows itself.
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\Setup`, registry.QUERY_VALUE); err == nil {
		if part, _, err := k.GetStringValue("SystemPartition"); err == nil && strings.HasPrefix(part, `\Device\`) {
			more, _ := volumeDisks(`\\?\GLOBALROOT` + part)
			disks = append(disks, more...)
		}
		k.Close()
	}
	for _, n := range disks {
		v.system[n] = true
	}
	return v, nil
}
