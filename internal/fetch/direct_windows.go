package fetch

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// direct reads a file from the drive itself and not from the memory of
// Windows. Windows writes waiting data to the drive before it answers.
type direct struct {
	h windows.Handle
}

const sector = 4096 // a multiple of every sector size in use

func openDirect(path string) (*direct, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_NO_BUFFERING, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return &direct{h}, nil
}

// Sum is the SHA-256 of a file as it is on the drive.
func Sum(ctx context.Context, path string, progress func(done, total int64)) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	d, err := openDirect(path)
	if err != nil {
		return "", err
	}
	defer d.Close()
	h, buf := sha256.New(), buffer(4<<20)
	for at := int64(0); at < st.Size(); {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := d.ReadAt(buf, at)
		if n <= 0 {
			return "", fmt.Errorf("cannot read the file: %w", cmp.Or(err, io.ErrUnexpectedEOF))
		}
		_, _ = h.Write(buf[:n])
		at += int64(n)
		progress(at, st.Size())
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (d *direct) Close() error { return windows.CloseHandle(d.h) }

// buffer returns n bytes at an address that a direct read accepts.
func buffer(n int) []byte {
	b := make([]byte, n+sector)
	skip := (sector - int(uintptr(unsafe.Pointer(&b[0]))%sector)) % sector
	return b[skip : skip+n]
}

// ReadAt needs an aligned buffer and offset. At the end of the file it returns
// the rest.
func (d *direct) ReadAt(b []byte, off int64) (int, error) {
	o := windows.Overlapped{Offset: uint32(off), OffsetHigh: uint32(off >> 32)}
	var n uint32
	err := windows.ReadFile(d.h, b, &n, &o)
	if err == windows.ERROR_HANDLE_EOF || (err == nil && n == 0) {
		return 0, io.EOF
	}
	return int(n), err
}
