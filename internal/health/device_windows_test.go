package health

import (
	"testing"
	"unsafe"
)

// The layouts must match ntddscsi.h (64-bit).
func TestPassThroughLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit only")
	}
	var a ataPassEx
	var s scsiPassDirect
	for _, c := range [][2]uintptr{
		{unsafe.Sizeof(a), 48}, {unsafe.Offsetof(a.DataLength), 8}, {unsafe.Offsetof(a.DataOffset), 24}, {unsafe.Offsetof(a.CurrentTaskFile), 40},
		{unsafe.Sizeof(s), 56}, {unsafe.Offsetof(s.DataLength), 12}, {unsafe.Offsetof(s.Data), 24}, {unsafe.Offsetof(s.SenseOffset), 32}, {unsafe.Offsetof(s.Cdb), 36},
	} {
		if c[0] != c[1] {
			t.Errorf("got %d, want %d", c[0], c[1])
		}
	}
	if b := aligned(512); len(b) != 512 || uintptr(unsafe.Pointer(&b[0]))%4096 != 0 {
		t.Error("buffer is not aligned")
	}
}
