package niimbot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

var portName = regexp.MustCompile(`^COM[0-9]{1,4}$`)

// serialLink is an open serial port. Reads and writes run at the same time, so
// it uses overlapped calls that Close can interrupt.
type serialLink struct {
	h      windows.Handle
	quit   windows.Handle // event, set by Close
	once   sync.Once
	busy   sync.WaitGroup
	mu     sync.Mutex
	closed bool
	usb    bool // a cable, not a Bluetooth port
}

// openSerial opens a port. For a Bluetooth port Windows connects to the printer
// meanwhile, which takes a few seconds and cannot be interrupted.
func openSerial(ctx context.Context, port string) (io.ReadWriteCloser, error) {
	if !portName.MatchString(port) {
		return nil, ErrUnknownPrinter
	}
	type result struct {
		l   *serialLink
		err error
	}
	done := make(chan result, 1)
	go func() {
		l, err := dialSerial(port)
		if l != nil {
			_, bluetooth := bluetoothPorts()[port]
			l.usb = !bluetooth
		}
		done <- result{l, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			return nil, r.err
		}
		return r.l, nil
	case <-ctx.Done():
		go func() {
			if r := <-done; r.l != nil {
				r.l.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

// viaUSB tells whether the printer is connected with a cable.
func (l *serialLink) viaUSB() bool { return l.usb }

func dialSerial(port string) (*serialLink, error) {
	h, err := createOverlapped(`\\.\` + port)
	switch {
	case err == nil:
	case errors.Is(err, windows.ERROR_FILE_NOT_FOUND), errors.Is(err, windows.ERROR_PATH_NOT_FOUND):
		return nil, fmt.Errorf("port %s does not exist", port)
	case errors.Is(err, windows.ERROR_ACCESS_DENIED), errors.Is(err, windows.ERROR_SHARING_VIOLATION):
		return nil, fmt.Errorf("port %s is in use by another program", port)
	case errors.Is(err, windows.ERROR_SEM_TIMEOUT), errors.Is(err, windows.ERROR_DEVICE_NOT_CONNECTED),
		errors.Is(err, windows.ERROR_GEN_FAILURE), errors.Is(err, windows.WSAEHOSTDOWN):
		return nil, ErrNotFound
	default:
		return nil, fmt.Errorf("could not open port %s: %w", port, err)
	}
	const binary, dtr, rts = 0x1, 0x10, 0x1000
	dcb := windows.DCB{BaudRate: 115200, Flags: binary | dtr | rts, ByteSize: 8}
	dcb.DCBlength = 28
	const never = 0xffffffff
	err = windows.SetCommState(h, &dcb)
	if err == nil {
		// A read returns as soon as there is anything, a write gives up after 5 s.
		err = windows.SetCommTimeouts(h, &windows.CommTimeouts{ReadIntervalTimeout: never,
			ReadTotalTimeoutMultiplier: never, ReadTotalTimeoutConstant: never - 1, WriteTotalTimeoutConstant: 5000})
	}
	if err != nil {
		windows.CloseHandle(h)
		return nil, fmt.Errorf("could not open port %s: %w", port, err)
	}
	const clearInput, clearOutput = 0x8, 0x4
	_ = windows.PurgeComm(h, clearInput|clearOutput)
	return newSerialLink(h)
}

func createOverlapped(path string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
}

func newSerialLink(h windows.Handle) (*serialLink, error) {
	quit, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	return &serialLink{h: h, quit: quit}, nil
}

// transfer runs one overlapped call to its end.
func (l *serialLink) transfer(b []byte, limit time.Duration, start func(windows.Handle, []byte, *uint32, *windows.Overlapped) error) (int, error) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	l.busy.Add(1)
	l.mu.Unlock()
	defer l.busy.Done()

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)
	o := &windows.Overlapped{HEvent: ev}
	var n uint32
	err = start(l.h, b, &n, o)
	if err != nil && !errors.Is(err, windows.ERROR_IO_PENDING) {
		return 0, err
	}
	wait := uint32(windows.INFINITE)
	if limit > 0 {
		wait = uint32(limit.Milliseconds())
	}
	which, werr := windows.WaitForMultipleObjects([]windows.Handle{ev, l.quit}, false, wait)
	interrupted := werr != nil || which != windows.WAIT_OBJECT_0
	if interrupted {
		_ = windows.CancelIoEx(l.h, o)
	}
	// Wait for the real end: Windows uses the buffer until then.
	err = windows.GetOverlappedResult(l.h, o, &n, true)
	if err == nil {
		return int(n), nil
	}
	if interrupted {
		return 0, io.ErrClosedPipe
	}
	return 0, err
}

func (l *serialLink) Read(b []byte) (int, error) {
	return l.transfer(b, 0, windows.ReadFile)
}

func (l *serialLink) Write(b []byte) (int, error) {
	n, err := l.transfer(b, 6*time.Second, windows.WriteFile)
	if err == nil && n < len(b) {
		err = io.ErrShortWrite
	}
	return n, err
}

func (l *serialLink) Close() error {
	l.once.Do(func() {
		l.mu.Lock()
		l.closed = true
		l.mu.Unlock()
		_ = windows.SetEvent(l.quit)
		go func() { // closing a Bluetooth port can take seconds
			l.busy.Wait()
			windows.CloseHandle(l.h)
			windows.CloseHandle(l.quit)
		}()
	})
	return nil
}
