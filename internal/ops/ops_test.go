package ops

import (
	"slices"
	"testing"

	"olfe.tr/disksentinel-pro/internal/osinst"
)

func TestConfirmWord(t *testing.T) {
	for serial, want := range map[string]string{"": "ERASE", " 12 ": "ERASE", "WD-AB1234 ": "1234"} {
		if g := confirmWord(SmartDisk{Serial: serial}); g != want {
			t.Errorf("%q: got %q want %q", serial, g, want)
		}
	}
}

func TestSteps(t *testing.T) {
	r := &Request{Action: "os", OS: &osinst.Options{}, image: &osinst.Image{Kind: "debian"}}
	j := &job{}
	j.s.Steps = steps(r)
	j.phase(stepPartition)
	j.bytes(50, 200)
	if s := j.status(); s.Steps[s.Step] != stepPartition || s.Percent != 25 || s.Total != 200 {
		t.Errorf("%+v", s)
	}
	at := j.status().Step
	j.phase("something the list does not know")
	if s := j.status(); s.Step != at || s.Percent != -1 || s.Total != 0 || s.Left != -1 {
		t.Errorf("%+v", s)
	}
	r.edition = &osinst.Edition{}
	if slices.Contains(steps(r), "Removing unneeded apps") {
		t.Error("shows a step that is turned off")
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
