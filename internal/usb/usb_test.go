//go:build windows

package usb

import "testing"

func TestList(t *testing.T) {
	l, err := List()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range l {
		t.Logf("%+v", d)
		if d.State == "" || d.Arrived.IsZero() && d.State == "ok" {
			t.Errorf("incomplete: %+v", d)
		}
	}
}

func TestValues(t *testing.T) {
	if s := str([]byte{'A', 0, 'b', 0, 0, 0}); s != "Ab" {
		t.Error(s)
	}
	if !when(nil).IsZero() || !when(make([]byte, 8)).IsZero() || num([]byte{1}) != 0 || num([]byte{43, 0, 0, 0}) != 43 {
		t.Error("wrong values")
	}
}
