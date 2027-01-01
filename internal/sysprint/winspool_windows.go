package sysprint

import (
	"context"
	"errors"
	"slices"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winspool             = windows.NewLazySystemDLL("winspool.drv")
	pEnumPrinters        = winspool.NewProc("EnumPrintersW")
	pOpenPrinter         = winspool.NewProc("OpenPrinterW")
	pClosePrinter        = winspool.NewProc("ClosePrinter")
	pGetPrinter          = winspool.NewProc("GetPrinterW")
	pDocumentProperties  = winspool.NewProc("DocumentPropertiesW")
	pDeviceCapabilities  = winspool.NewProc("DeviceCapabilitiesW")
	pStartDocPrinter     = winspool.NewProc("StartDocPrinterW")
	pStartPagePrinter    = winspool.NewProc("StartPagePrinter")
	pWritePrinter        = winspool.NewProc("WritePrinter")
	pEndPagePrinter      = winspool.NewProc("EndPagePrinter")
	pEndDocPrinter       = winspool.NewProc("EndDocPrinter")
	pAbortPrinter        = winspool.NewProc("AbortPrinter")
	errQueueNotInstalled = errors.New("The printer is not installed in Windows")
)

const (
	enumLocal       = 2
	enumConnections = 4

	attrWorkOffline = 0x400

	statusPaused       = 0x1
	statusError        = 0x2
	statusPaperJam     = 0x8
	statusPaperOut     = 0x10
	statusPaperProblem = 0x40
	statusOffline      = 0x80
	statusNotAvailable = 0x1000
	statusDoorOpen     = 0x400000
	statusServerLost   = 0x2000000
)

type printerInfo4 struct {
	name, server *uint16
	attributes   uint32
}

type printerInfo2 struct {
	serverName, printerName, shareName, portName, driverName, comment, location *uint16
	devMode                                                                     unsafe.Pointer
	sepFile, printProcessor, datatype, parameters                               *uint16
	securityDescriptor                                                          unsafe.Pointer
	attributes, priority, defaultPriority, startTime, untilTime                 uint32
	status, jobs, averagePPM                                                    uint32
}

type docInfo1 struct {
	name, output, datatype *uint16
}

// queueInfo is one installed printer.
type queueInfo struct {
	name, driver, port string
	attributes, status uint32
}

func (q queueInfo) offline() bool {
	return q.attributes&attrWorkOffline != 0 || q.status&(statusOffline|statusNotAvailable|statusServerLost) != 0
}

// paper and lid are nil when the driver reports nothing wrong, since most
// drivers never report anything.
func (q queueInfo) paper() *bool {
	if q.status&(statusPaperOut|statusPaperProblem|statusPaperJam) != 0 {
		return ptr(false)
	}
	return nil
}

func (q queueInfo) lid() *bool {
	if q.status&statusDoorOpen != 0 {
		return ptr(false)
	}
	return nil
}

func wide(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s) // callers pass names without NUL
	return p
}

// aligned returns a buffer that may hold Windows structures.
func aligned(size int) []byte {
	b := make([]uint64, size/8+1)
	return unsafe.Slice((*byte)(unsafe.Pointer(&b[0])), len(b)*8)
}

// queueNames lists the installed printers without touching any of them.
func queueNames() ([]string, error) {
	size := uint32(8192)
	for range 5 {
		buf := aligned(int(size))
		var need, count uint32
		r, _, err := pEnumPrinters.Call(enumLocal|enumConnections, 0, 4, uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)), uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&count)))
		if r == 0 {
			if errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
				size = need + 1024
				continue
			}
			return nil, errors.New("The list of Windows printers could not be read")
		}
		var out []string
		for _, p := range unsafe.Slice((*printerInfo4)(unsafe.Pointer(&buf[0])), count) {
			out = append(out, windows.UTF16PtrToString(p.name))
		}
		return out, nil
	}
	return nil, errors.New("The list of Windows printers could not be read")
}

func openQueue(name string) (windows.Handle, error) {
	var h windows.Handle
	if r, _, err := pOpenPrinter.Call(uintptr(unsafe.Pointer(wide(name))), uintptr(unsafe.Pointer(&h)), 0); r == 0 {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return 0, errors.New("Windows does not allow the use of this printer")
		}
		return 0, errors.New("The printer could not be opened")
	}
	return h, nil
}

func closeQueue(h windows.Handle) { pClosePrinter.Call(uintptr(h)) }

// readQueue returns driver, port and status of an installed printer.
func readQueue(name string) (queueInfo, error) {
	h, err := openQueue(name)
	if err != nil {
		return queueInfo{name: name}, err
	}
	defer closeQueue(h)
	size := uint32(8192)
	for range 5 {
		buf := aligned(int(size))
		var need uint32
		r, _, err := pGetPrinter.Call(uintptr(h), 2, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&need)))
		if r != 0 {
			p := (*printerInfo2)(unsafe.Pointer(&buf[0]))
			return queueInfo{
				name: name, driver: windows.UTF16PtrToString(p.driverName), port: windows.UTF16PtrToString(p.portName),
				attributes: p.attributes, status: p.status,
			}, nil
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
			break
		}
		size = need + 1024
	}
	return queueInfo{name: name}, errors.New("The printer status could not be read")
}

// findQueue accepts only names of installed printers: OpenPrinter would also
// take server paths and special suffixes.
func findQueue(ctx context.Context, name string) (queueInfo, error) {
	return detached(ctx, func() (queueInfo, error) {
		names, err := queueNames()
		if err != nil {
			return queueInfo{}, err
		}
		if !slices.Contains(names, name) {
			return queueInfo{}, errQueueNotInstalled
		}
		return readQueue(name)
	})
}

// spoolTransport hands bytes to a Windows queue untouched (datatype RAW).
type spoolTransport struct {
	h    windows.Handle
	over bool // the job was finished or dropped
}

func openSpool(ctx context.Context, name string) (transport, error) {
	return detached(ctx, func() (transport, error) {
		h, err := openQueue(name)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			closeQueue(h)
			return nil, ctx.Err()
		}
		d := docInfo1{name: wide(docName), datatype: wide("RAW")}
		if r, _, _ := pStartDocPrinter.Call(uintptr(h), 1, uintptr(unsafe.Pointer(&d))); r == 0 {
			closeQueue(h)
			return nil, errors.New("Windows did not accept the print job")
		}
		t := &spoolTransport{h: h}
		if r, _, _ := pStartPagePrinter.Call(uintptr(h)); r == 0 || ctx.Err() != nil {
			t.close()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("Windows did not accept the print job")
		}
		return t, nil
	})
}

func (t *spoolTransport) write(ctx context.Context, b []byte) (int, error) {
	sent := 0
	for sent < len(b) {
		if ctx.Err() != nil {
			return sent, ctx.Err()
		}
		var n uint32
		r, _, _ := pWritePrinter.Call(uintptr(t.h), uintptr(unsafe.Pointer(&b[sent])), uintptr(len(b)-sent), uintptr(unsafe.Pointer(&n)))
		sent += int(n)
		if r == 0 || n == 0 {
			return sent, errors.New("Windows did not accept the print data")
		}
	}
	return sent, nil
}

func (t *spoolTransport) query(context.Context, []byte, time.Duration, func([]byte) bool) ([]byte, bool) {
	return nil, false
}

func (t *spoolTransport) finish(ctx context.Context) error {
	if ctx.Err() != nil {
		t.abort(nil)
		return ctx.Err()
	}
	pEndPagePrinter.Call(uintptr(t.h))
	r, _, _ := pEndDocPrinter.Call(uintptr(t.h))
	if r == 0 {
		return errors.New("Windows did not accept the print job")
	}
	t.over = true
	return nil
}

// abort deletes the job from the queue, so no closing bytes are needed.
func (t *spoolTransport) abort([]byte) {
	if !t.over {
		t.over = true
		pAbortPrinter.Call(uintptr(t.h))
	}
}

func (t *spoolTransport) close() {
	t.abort(nil)
	closeQueue(t.h)
}
