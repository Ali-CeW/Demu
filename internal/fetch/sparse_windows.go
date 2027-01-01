package fetch

import (
	"os"

	"golang.org/x/sys/windows"
)

// sparse stops NTFS from zeroing the gaps before parts that are written out of
// order, which would write every byte twice. It has no effect on exFAT.
func sparse(f *os.File) {
	var n uint32
	_ = windows.DeviceIoControl(windows.Handle(f.Fd()), windows.FSCTL_SET_SPARSE, nil, 0, nil, 0, &n, nil)
}
