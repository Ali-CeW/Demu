package rate

import (
	"testing"
	"time"
)

func TestMeter(t *testing.T) {
	var m Meter
	at := time.Now()
	if r := m.Add(at, 100); r != 0 {
		t.Error("rate without a second point:", r)
	}
	for i := range 20 {
		at = at.Add(time.Second)
		if r := m.Add(at, 100+int64(i+1)*50); r != 50 {
			t.Fatal("steady rate:", i, r)
		}
	}
	for range 10 {
		at = at.Add(time.Second)
		m.Add(at, 1100)
	}
	if r := m.Add(at.Add(time.Second), 1100); r != 0 {
		t.Error("a stopped counter still shows", r)
	}
	if r := m.Add(at.Add(2*time.Second), 5); r != 0 {
		t.Error("a counter that started again shows", r)
	}
	if Left(100, 0) != -1 || Left(0, 0) != 0 || Left(100, 10) != 10 {
		t.Error("Left")
	}
}
