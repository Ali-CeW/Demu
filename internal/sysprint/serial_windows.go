package sysprint

import (
	"context"
	"errors"
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type serialTransport struct {
	h     windows.Handle
	stall time.Duration
}

// DCB flag bits: binary mode, XON/XOFF while sending, DTR and RTS on.
const dcbFlags = 1<<0 | 1<<4 | 1<<8 | 1<<12

func openSerial(ctx context.Context, com, baud int, stall time.Duration) (transport, error) {
	return detached(ctx, func() (transport, error) {
		name, err := windows.UTF16PtrFromString(`\\.\COM` + strconv.Itoa(com))
		if err != nil {
			return nil, err
		}
		h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
		switch {
		case errors.Is(err, windows.ERROR_ACCESS_DENIED), errors.Is(err, windows.ERROR_SHARING_VIOLATION):
			return nil, errors.New("The serial port is in use by another program")
		case errors.Is(err, windows.ERROR_FILE_NOT_FOUND):
			return nil, errors.New("The serial port does not exist")
		case err != nil:
			return nil, errors.New("The serial port could not be opened")
		}
		t := &serialTransport{h: h, stall: stall}
		if err := t.setup(baud); err != nil || ctx.Err() != nil {
			t.close()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("The serial port could not be set up")
		}
		return t, nil
	})
}

func (t *serialTransport) setup(baud int) error {
	var d windows.DCB
	d.DCBlength = uint32(unsafe.Sizeof(d))
	if err := windows.GetCommState(t.h, &d); err != nil {
		return err
	}
	d.BaudRate, d.Flags = uint32(baud), dcbFlags
	d.ByteSize, d.Parity, d.StopBits = 8, 0, 0
	d.XonChar, d.XoffChar, d.XonLim, d.XoffLim = 0x11, 0x13, 512, 512
	if err := windows.SetCommState(t.h, &d); err != nil {
		return err
	}
	const forever = 0xFFFFFFFF
	return windows.SetCommTimeouts(t.h, &windows.CommTimeouts{
		ReadIntervalTimeout: forever, ReadTotalTimeoutMultiplier: forever, ReadTotalTimeoutConstant: 100,
		WriteTotalTimeoutConstant: 300,
	})
}

func (t *serialTransport) write(ctx context.Context, b []byte) (int, error) {
	return t.writeFor(ctx, b, t.stall)
}

func (t *serialTransport) writeFor(ctx context.Context, b []byte, stall time.Duration) (int, error) {
	sent, last := 0, time.Now()
	for sent < len(b) {
		if ctx.Err() != nil {
			return sent, ctx.Err()
		}
		var n uint32
		err := windows.WriteFile(t.h, b[sent:min(sent+256, len(b))], &n, nil)
		sent += int(n)
		if n > 0 {
			last = time.Now()
		}
		if err != nil && !errors.Is(err, windows.ERROR_SEM_TIMEOUT) {
			return sent, errClosed()
		}
		if time.Since(last) > stall {
			return sent, errStalled()
		}
	}
	return sent, nil
}

func (t *serialTransport) query(ctx context.Context, cmd []byte, wait time.Duration, done func([]byte) bool) ([]byte, bool) {
	windows.PurgeComm(t.h, windows.PURGE_RXCLEAR)
	if _, err := t.writeFor(ctx, cmd, 2*time.Second); err != nil {
		return nil, true
	}
	var got []byte
	buf := make([]byte, 256)
	for end := time.Now().Add(wait); time.Now().Before(end) && ctx.Err() == nil && len(got) < 64*1024; {
		var n uint32
		if err := windows.ReadFile(t.h, buf, &n, nil); err != nil {
			break
		}
		got = append(got, buf[:n]...)
		if n > 0 && done(got) {
			break
		}
	}
	return got, true
}

// finish waits for the driver to send what it still holds: closing the port
// would throw it away.
func (t *serialTransport) finish(ctx context.Context) error {
	return t.drain(ctx, t.stall)
}

func (t *serialTransport) drain(ctx context.Context, stall time.Duration) error {
	left, last := uint32(0xFFFFFFFF), time.Now()
	for {
		var st windows.ComStat
		if err := windows.ClearCommError(t.h, nil, &st); err != nil {
			return errClosed()
		}
		if st.CBOutQue == 0 {
			return nil
		}
		if st.CBOutQue < left {
			left, last = st.CBOutQue, time.Now()
		}
		if time.Since(last) > stall {
			return errStalled()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func (t *serialTransport) abort(tail []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), abortGrace+lateGrace)
	defer cancel()
	if _, err := t.writeFor(ctx, tail, abortGrace); err == nil {
		t.drain(ctx, abortGrace)
	}
}

func (t *serialTransport) close() {
	// Without the purge a printer that holds the line would block the close.
	windows.PurgeComm(t.h, windows.PURGE_TXABORT|windows.PURGE_TXCLEAR|windows.PURGE_RXABORT|windows.PURGE_RXCLEAR)
	windows.CloseHandle(t.h)
}
