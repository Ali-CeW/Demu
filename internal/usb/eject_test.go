//go:build windows

package usb

import (
	"errors"
	"slices"
	"testing"
)

func TestInstance(t *testing.T) {
	got := instance(`\\?\usbstor#disk&ven_wd&prod_my_passport#5758&0#{53f56307-b6bf-11d0-94f2-00a0c91efb8b}`)
	if got != `USBSTOR\DISK&VEN_WD&PROD_MY_PASSPORT\5758&0` {
		t.Error(got)
	}
}

func TestHolder(t *testing.T) {
	for _, c := range []struct {
		chain []string
		want  int
	}{
		{[]string{`USBSTOR\DISK&VEN_WD\1`, `USB\VID_1058&PID_2626\5758`, `USB\ROOT_HUB30\4`}, 1},
		{[]string{`SCSI\DISK&VEN_J\1`, `USB\VID_152D&PID_0561&MI_00\1`, `USB\VID_152D&PID_0561\2`, `USB\VID_05E3&PID_0610\3`}, 2},
		{[]string{`SCSI\DISK&VEN_NVME\1`, `PCI\VEN_144D\2`, `ACPI\PNP0A08\0`}, -1},
	} {
		if got := holder(c.chain); got != c.want {
			t.Errorf("%v: %d", c.chain, got)
		}
	}
}

// Only reads: which disks of this computer could be removed.
func TestTogether(t *testing.T) {
	m, err := devices()
	if err != nil {
		t.Fatal(err)
	}
	for n, x := range m {
		l, err := Together(n)
		t.Log(n, x.id, l, err)
		if err != nil || !slices.Contains(l, n) {
			t.Error(n, l, err)
		}
	}
	if _, err := Together(9999); !errors.Is(err, ErrNotUSB) {
		t.Error(err)
	}
}
