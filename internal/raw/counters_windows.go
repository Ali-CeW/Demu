package raw

import (
	"encoding/binary"
	"errors"

	"golang.org/x/sys/windows"
)

// Written returns the number of bytes written to a disk or drive since Windows
// started. The path is Path(n) or `\\.\C:`. It needs no administrator rights.
func Written(path string) (int64, error) {
	const perf = 0x70020 // IOCTL_DISK_PERFORMANCE
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	b := make([]byte, 88) // DISK_PERFORMANCE
	n, err := ioctl(h, perf, b)
	if err != nil {
		return 0, err
	}
	if n < 16 {
		return 0, errors.New("short answer")
	}
	return int64(binary.LittleEndian.Uint64(b[8:])), nil
}
