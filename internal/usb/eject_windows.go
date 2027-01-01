package usb

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	cfgmgr   = windows.NewLazySystemDLL("cfgmgr32.dll")
	locate   = cfgmgr.NewProc("CM_Locate_DevNodeW")
	parentOf = cfgmgr.NewProc("CM_Get_Parent")
	deviceID = cfgmgr.NewProc("CM_Get_Device_IDW")
	eject    = cfgmgr.NewProc("CM_Request_Device_EjectW")

	diskClass = windows.GUID{Data1: 0x53f56307, Data2: 0xb6bf, Data3: 0x11d0, Data4: [8]byte{0x94, 0xf2, 0x00, 0xa0, 0xc9, 0x1e, 0xfb, 0x8b}}
)

// instance turns the name of a device interface into the id of the device:
// \\?\usbstor#disk&ven_x#123&0#{guid} is USBSTOR\DISK&VEN_X\123&0.
func instance(path string) string {
	s := strings.TrimPrefix(path, `\\?\`)
	if i := strings.LastIndex(s, "#{"); i > 0 {
		s = s[:i]
	}
	return strings.ToUpper(strings.ReplaceAll(s, "#", `\`))
}

// holder picks the USB device from a chain that starts at the disk and goes up.
// A device with several functions (MI_) is removed as a whole.
func holder(chain []string) int {
	for i, id := range chain {
		if strings.HasPrefix(strings.ToUpper(id), `USB\VID_`) {
			if strings.Contains(strings.ToUpper(id), "&MI_") && i+1 < len(chain) {
				return i + 1
			}
			return i
		}
	}
	return -1
}

func diskNumber(path string) (int, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	var out [3]uint32 // type, number, partition
	var n uint32
	const getDeviceNumber = 0x2D1080
	err = windows.DeviceIoControl(h, getDeviceNumber, nil, 0, (*byte)(unsafe.Pointer(&out)), uint32(unsafe.Sizeof(out)), &n, nil)
	return int(out[1]), err
}

type node struct {
	dev uint32
	id  string
}

// devices maps the number of every disk to the USB device that holds it. Disks
// that are not connected by USB are missing.
func devices() (map[int]node, error) {
	paths, err := windows.CM_Get_Device_Interface_List("", &diskClass, 0) // 0: only present ones
	if err != nil {
		return nil, err
	}
	out := map[int]node{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		n, err := diskNumber(p)
		if err != nil {
			continue
		}
		id, err := windows.UTF16PtrFromString(instance(p))
		if err != nil {
			continue
		}
		var dev uint32
		if r, _, _ := locate.Call(uintptr(unsafe.Pointer(&dev)), uintptr(unsafe.Pointer(id)), 0); r != 0 {
			continue
		}
		var nodes []uint32
		var ids []string
		for range 12 {
			var buf [512]uint16
			if r, _, _ := deviceID.Call(uintptr(dev), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0); r != 0 {
				break
			}
			nodes, ids = append(nodes, dev), append(ids, windows.UTF16ToString(buf[:]))
			if r, _, _ := parentOf.Call(uintptr(unsafe.Pointer(&dev)), uintptr(dev), 0); r != 0 {
				break
			}
		}
		if i := holder(ids); i >= 0 {
			out[n] = node{nodes[i], ids[i]}
		}
	}
	return out, nil
}

// ErrNotUSB means that the disk cannot be removed while the computer runs.
var ErrNotUSB = errors.New("this disk is not connected by USB; switch the computer off before you take it out")

// Together returns the numbers of all disks that leave together with disk n,
// for example both disks of a dock. Disk n is one of them.
func Together(n int) ([]int, error) {
	m, err := devices()
	if err != nil {
		return nil, err
	}
	x, ok := m[n]
	if !ok {
		return nil, ErrNotUSB
	}
	var out []int
	for k, v := range m {
		if v.id == x.id {
			out = append(out, k)
		}
	}
	return out, nil
}

// Eject does what "Safely remove" of Windows does: it writes everything that is
// still waiting, closes the drives and switches the device off. Windows refuses
// while a file on the disk is open.
func Eject(n int) error {
	m, err := devices()
	if err != nil {
		return err
	}
	x, ok := m[n]
	if !ok {
		return ErrNotUSB
	}
	const vetoed = 0x17
	for try := 0; ; try++ {
		var why uint32
		var who [260]uint16
		r, _, _ := eject.Call(uintptr(x.dev), uintptr(unsafe.Pointer(&why)), uintptr(unsafe.Pointer(&who[0])), uintptr(len(who)), 0)
		switch {
		case r == 0 && why == 0:
			return nil
		case r != 0 && r != vetoed:
			return fmt.Errorf("Windows could not release the disk (code %d)", r)
		case try == 5: // the health check of this program may have had it open for a moment
			return errors.New("Windows is still using this disk; close open files and Explorer windows on it and try again")
		}
		time.Sleep(700 * time.Millisecond)
	}
}
