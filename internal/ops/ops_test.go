package ops

import (
	"testing"
	"time"
)

func TestConfirmWord(t *testing.T) {
	for serial, want := range map[string]string{"": "ERASE", " 12 ": "ERASE", "WD-AB1234 ": "1234"} {
		if g := confirmWord(SmartDisk{Serial: serial}); g != want {
			t.Errorf("%q: got %q want %q", serial, g, want)
		}
	}
}

func TestHuman(t *testing.T) {
	for d, want := range map[time.Duration]string{42 * time.Second: "42 s", 90 * time.Second: "2 min", 125 * time.Minute: "2 h 5 min"} {
		if g := human(d); g != want {
			t.Errorf("%v: got %q want %q", d, g, want)
		}
	}
}

func TestStartRejects(t *testing.T) {
	m := &Manager{Disks: func() ([]SmartDisk, error) {
		return []SmartDisk{{Key: "a"}, {Key: "twin"}, {Key: "twin"}}, nil
	}}
	for name, r := range map[string]Request{
		"unknown action":   {Key: "a", Action: "x"},
		"file system":      {Key: "a", Action: "format", FS: "ext4"},
		"label injection":  {Key: "a", Action: "format", FS: "NTFS", Label: "a'; x"},
		"missing options":  {Key: "a", Action: "pve"},
		"unplugged disk":   {Key: "b", Action: "clean"},
		"no key":           {Action: "clean"},
		"identical serial": {Key: "twin", Action: "clean"},
	} {
		if m.Start(r) == nil {
			t.Error("accepted:", name)
		}
	}
	if len(m.Jobs()) != 0 {
		t.Error("a rejected request left a job")
	}
}
