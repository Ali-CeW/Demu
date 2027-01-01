// Package usb tells which USB storage devices Windows sees or has seen. It
// answers the question why a disk is missing in the list: a dock without power
// or with a bad cable never reaches Windows, and no program can show it.
package usb

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Device is a USB storage device or one that does not answer.
type Device struct {
	Name    string    `json:"name"`
	Port    string    `json:"port"`    // as Windows names it, for example Port_#0003.Hub_#0001
	Hub     bool      `json:"hub"`     // connected to a hub, not to the computer
	State   string    `json:"state"`   // ok, silent or gone
	Arrived time.Time `json:"arrived"` // last time it was plugged in
	Left    time.Time `json:"left"`    // last time it was removed; zero while it is there
}

type propKey struct {
	guid windows.GUID
	pid  uint32
}

var (
	setupapi = windows.NewLazySystemDLL("setupapi.dll")
	getProp  = setupapi.NewProc("SetupDiGetDevicePropertyW")

	device   = windows.GUID{Data1: 0xa45c254e, Data2: 0xdf1c, Data3: 0x4efd, Data4: [8]byte{0x80, 0x20, 0x67, 0xd1, 0x46, 0xa8, 0x50, 0xe0}}
	dates    = windows.GUID{Data1: 0x83da6326, Data2: 0x97a6, Data3: 0x4088, Data4: [8]byte{0x94, 0x53, 0xa1, 0x92, 0x3f, 0x57, 0x3b, 0x29}}
	pDesc    = propKey{device, 2}
	pService = propKey{device, 6}
	pPort    = propKey{device, 15}
	pName    = propKey{windows.GUID{Data1: 0x540b947e, Data2: 0x8b40, Data3: 0x45bc, Data4: [8]byte{0xa8, 0xa2, 0x6a, 0x0b, 0x89, 0x4c, 0xbd, 0xa2}}, 4}
	pProblem = propKey{windows.GUID{Data1: 0x4340a6c5, Data2: 0x93fa, Data3: 0x4706, Data4: [8]byte{0x97, 0x2c, 0x7b, 0x64, 0x80, 0x08, 0xa5, 0xa7}}, 3}
	pParent  = propKey{windows.GUID{Data1: 0x4340a6c5, Data2: 0x93fa, Data3: 0x4706, Data4: [8]byte{0x97, 0x2c, 0x7b, 0x64, 0x80, 0x08, 0xa5, 0xa7}}, 8}
	pPresent = propKey{windows.GUID{Data1: 0x540b947e, Data2: 0x8b40, Data3: 0x45bc, Data4: [8]byte{0xa8, 0xa2, 0x6a, 0x0b, 0x89, 0x4c, 0xbd, 0xa2}}, 5}
	pArrived = propKey{dates, 102}
	pLeft    = propKey{dates, 103}
)

// makers are the companies behind the USB chips of docks and card readers, which
// often report no useful name.
var makers = map[string]string{"152D": "JMicron", "174C": "ASMedia", "0BDA": "Realtek", "05E3": "Genesys Logic", "1058": "Western Digital", "0BC2": "Seagate",
	"0951": "Kingston", "0781": "SanDisk", "04E8": "Samsung", "2109": "VIA Labs", "067B": "Prolific", "1F75": "Innostor", "13FD": "Initio", "0480": "Toshiba", "059F": "LaCie"}

// List returns the devices, those that are there first, then the last ones seen.
func List() ([]Device, error) {
	set, err := windows.SetupDiGetClassDevsEx(nil, "USB", 0, windows.DIGCF_ALLCLASSES, 0, "")
	if err != nil {
		return nil, err
	}
	defer set.Close()
	out := []Device{}
	for i := 0; ; i++ {
		d, err := set.EnumDeviceInfo(i)
		if err != nil {
			break
		}
		id, err := set.DeviceInstanceID(d)
		if err != nil {
			continue
		}
		get := func(k propKey) []byte { return property(set, d, k) }
		x := Device{Name: str(get(pName)), Port: str(get(pPort)), Arrived: when(get(pArrived)), Left: when(get(pLeft))}
		there, problem, service := flag(get(pPresent)), num(get(pProblem)), strings.ToUpper(str(get(pService)))
		x.Hub = !strings.Contains(strings.ToUpper(str(get(pParent))), `\ROOT_HUB`)
		v := strings.Index(strings.ToUpper(id), "VID_")
		if v < 0 || len(id) < v+8 {
			continue
		}
		vid := strings.ToUpper(id[v+4 : v+8])
		storage := service == "USBSTOR" || service == "UASPSTOR"
		switch {
		case there && vid == "0000": // it is plugged in but never said what it is
			x.State, x.Name = "silent", ""
		case !storage || vid == "0000":
			continue
		case there && problem != 0:
			x.State = "silent"
		case there:
			x.State, x.Left = "ok", time.Time{}
		default:
			x.State = "gone"
		}
		if m := makers[vid]; m != "" && !strings.Contains(strings.ToLower(x.Name), strings.ToLower(strings.Fields(m)[0])) {
			x.Name = strings.TrimSpace(m + " " + x.Name)
		}
		out = append(out, x)
	}
	rank := map[string]int{"silent": 0, "ok": 1, "gone": 2}
	slices.SortFunc(out, func(a, b Device) int {
		return cmp.Or(cmp.Compare(rank[a.State], rank[b.State]), b.Arrived.Compare(a.Arrived))
	})
	gone := 0
	return slices.DeleteFunc(out, func(d Device) bool {
		if d.State == "gone" {
			gone++
		}
		return gone > 4 && d.State == "gone"
	}), nil
}

func property(set windows.DevInfo, d *windows.DevInfoData, k propKey) []byte {
	var typ, need uint32
	buf := make([]byte, 1024)
	r, _, _ := getProp.Call(uintptr(set), uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&need)), 0)
	if r == 0 || int(need) > len(buf) {
		return nil
	}
	return buf[:need]
}

func str(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return strings.TrimSpace(windows.UTF16ToString(u))
}

func num(b []byte) uint32 {
	if len(b) < 4 {
		return 0
	}
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func flag(b []byte) bool { return len(b) > 0 && b[0] != 0 }

func when(b []byte) time.Time {
	if len(b) < 8 {
		return time.Time{}
	}
	f := windows.Filetime{LowDateTime: num(b), HighDateTime: num(b[4:])}
	if f.LowDateTime|f.HighDateTime == 0 {
		return time.Time{}
	}
	return time.Unix(0, f.Nanoseconds())
}
