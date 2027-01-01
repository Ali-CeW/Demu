package health

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testService(t *testing.T, config string, disks ...Disk) (*Service, *atomic.Int32) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	if config != "" {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(config), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	runs := new(atomic.Int32)
	s.timeout = 200 * time.Millisecond
	s.volumes = func() (volumeInfo, error) {
		runs.Add(1)
		return volumeInfo{letters: map[int][]string{0: {"C:"}}, system: map[int]bool{0: true}}, nil
	}
	s.probe = func(i int, _ func(Disk) bool) (Disk, bool) {
		for _, d := range disks {
			if d.Index == i {
				return d, true
			}
		}
		return Disk{}, false
	}
	return s, runs
}

func TestHideKeepsUnknownFields(t *testing.T) {
	s, _ := testService(t, "\xEF\xBB\xBF"+`{"printer":{"port":"COM5"},"hidden":[{"key":"OLD","addedAt":"2026-12-01T05:46:46+03:00","extra":7}]}`,
		Disk{Index: 0, Serial: "A1", Model: "ACME", SizeBytes: 1}, Disk{Index: 5, Serial: "B2", SizeBytes: 1, aliases: []string{"OLD"}})
	ctx := context.Background()
	if got := s.Snapshot(ctx, false, false); len(got.Disks) != 1 || got.Disks[0].Key != "A1" || !got.Disks[0].IsSystem || got.Disks[0].DriveLetters[0] != "C:" {
		t.Fatalf("%+v", got)
	}
	if err := s.Hide("A1", "boot"); err != nil {
		t.Fatal(err)
	}
	all := s.Snapshot(ctx, true, false)
	if len(all.Disks) != 2 || !all.Disks[0].Hidden || all.Disks[0].HiddenNote != "boot" || len(s.Snapshot(ctx, false, false).Disks) != 0 {
		t.Fatalf("%+v", all)
	}
	b, _ := os.ReadFile(s.store.path)
	for _, want := range []string{`"COM5"`, `"extra": 7`, `"model": "ACME"`, `"note": "boot"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s is missing in %s", want, b)
		}
	}
	if err := s.Unhide("B2"); err != nil { // stored under its other serial
		t.Fatal(err)
	}
	if err := s.Unhide("B2"); err == nil {
		t.Error("second unhide worked")
	}
	if files, _ := os.ReadDir(filepath.Dir(s.store.path)); len(files) != 1 {
		t.Error("temporary files left")
	}
}

func TestDamagedConfigIsNotOverwritten(t *testing.T) {
	s, _ := testService(t, `{"hidden":`, Disk{Serial: "A1"})
	if s.Hide("A1", "") == nil {
		t.Error("hide worked on a damaged file")
	}
	if b, _ := os.ReadFile(s.store.path); string(b) != `{"hidden":` {
		t.Errorf("file changed: %s", b)
	}
	if got := s.Snapshot(context.Background(), true, false); len(got.Disks) != 1 || len(got.Errors) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestHangingDisk(t *testing.T) {
	s, _ := testService(t, "")
	stop := make(chan struct{})
	var starts atomic.Int32
	s.probe = func(i int, publish func(Disk) bool) (Disk, bool) {
		switch i {
		case 1:
			starts.Add(1)
			d := Disk{Index: 1, Serial: "STUCK", SizeBytes: 1}
			publish(d)
			<-stop
			d.Status, d.Health = StatusGood, 100
			return d, true
		case 2:
			return Disk{Index: 2, Serial: "FINE", SizeBytes: 1, Status: StatusGood}, true
		case 3:
			publish(Disk{Index: 3, Serial: "ODD", SizeBytes: 1})
			panic("bad data")
		}
		return Disk{}, false
	}
	for range 2 {
		got := s.Snapshot(context.Background(), true, true)
		if len(got.Disks) != 3 || got.Disks[0].SmartError == "" || got.Disks[0].Status != StatusUnknown || got.Disks[1].Status != StatusGood || got.Disks[2].Health != -1 {
			t.Fatalf("%+v", got.Disks)
		}
	}
	close(stop)
	time.Sleep(50 * time.Millisecond)
	if got := s.Snapshot(context.Background(), true, true); got.Disks[0].Status != StatusGood || starts.Load() != 1 {
		t.Errorf("late result lost: %+v, %d starts", got.Disks[0], starts.Load())
	}
}

func TestCacheAndSharedRun(t *testing.T) {
	s, runs := testService(t, "", Disk{Serial: "A1"})
	base := s.probe
	s.probe = func(i int, p func(Disk) bool) (Disk, bool) { time.Sleep(50 * time.Millisecond); return base(i, p) }
	done := make(chan int)
	for range 8 {
		go func() { done <- len(s.Snapshot(context.Background(), true, true).Disks) }()
	}
	for range 8 {
		if n := <-done; n != 1 {
			t.Errorf("%d disks", n)
		}
	}
	s.Snapshot(context.Background(), true, false)
	if n := runs.Load(); n > 2 {
		t.Errorf("%d collections", n)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := s.Snapshot(ctx, true, true); got.Disks == nil || len(got.Errors) == 0 {
		t.Errorf("%+v", got)
	}
}

func TestKeys(t *testing.T) {
	d := []Disk{{Index: 1, Serial: "S", SizeBytes: 1}, {Index: 2, Serial: "S"}, {Index: 3, Serial: "D", SizeBytes: 1},
		{Index: 4, Serial: "D", SizeBytes: 2}, {Index: 5, Model: "Stick", SizeBytes: 9}}
	assignKeys(d)
	for i, want := range []string{"S", "S#2", "D#3", "D#4", "Stick|9"} {
		if d[i].Key != want {
			t.Errorf("%s, want %s", d[i].Key, want)
		}
	}
}

func TestUnknownSystemDiskIsSafe(t *testing.T) {
	s, _ := testService(t, "", Disk{Serial: "A", Index: 3})
	s.volumes = func() (volumeInfo, error) { return volumeInfo{}, errAdmin }
	got := s.Snapshot(context.Background(), true, true)
	if !got.Disks[0].IsSystem || len(got.Errors) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestHandler(t *testing.T) {
	s, _ := testService(t, "", Disk{Serial: "A1", SizeBytes: 1})
	call := func(method, url, body string, code int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(method, url, strings.NewReader(body)))
		if w.Code != code {
			t.Errorf("%s %s: %d %s", method, url, w.Code, w.Body)
		}
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	if m := call("GET", "/api/disks?all=1", "", 200); len(m["disks"].([]any)) != 1 {
		t.Error(m)
	}
	call("POST", "/api/hide", `{"key":"A1","note":"x"}`, 200)
	if m := call("GET", "/api/disks", "", 200); m["disks"] == nil || len(m["disks"].([]any)) != 0 {
		t.Error(m)
	}
	call("POST", "/api/unhide", `{"key":"A1"}`, 200)
	for _, body := range []string{`{"key":"A1"}`, `{}`, `{`} {
		if m := call("POST", "/api/unhide", body, 400); m["error"] == nil {
			t.Error(m)
		}
	}
	call("GET", "/api/hide", "", 405)
}

// The real machine, read only: must work without administrator rights.
func TestThisPC(t *testing.T) {
	s, err := New(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	got := s.Snapshot(context.Background(), true, true)
	if len(got.Disks) == 0 {
		t.Skip("no physical disks here")
	}
	system := 0
	for _, d := range got.Disks {
		if d.Key == "" || d.Status == "" {
			t.Errorf("incomplete: disk %d", d.Index)
		}
		if d.IsSystem {
			system++
		}
	}
	if system == 0 {
		t.Error("no Windows disk found")
	}
}

// While an installation runs, known disks are not read again, but new ones are.
func TestQuiet(t *testing.T) {
	s, _ := testService(t, "")
	var reads [3]atomic.Int32
	second := Disk{}
	s.probe = func(i int, publish func(Disk) bool) (Disk, bool) {
		d := Disk{Index: i, Serial: "A", SizeBytes: 5}
		if i == 2 {
			d = second
		}
		if i == 0 || i > 2 || d.Serial == "" {
			return Disk{}, false
		}
		if !publish(d) {
			return d, true
		}
		reads[i].Add(1)
		d.Status, d.Health = StatusGood, 90
		return d, true
	}
	quiet := false
	s.Quiet = func() bool { return quiet }
	s.Snapshot(context.Background(), true, true)
	quiet = true
	for n, want := range []string{"B", "B", "C"} {
		second = Disk{Index: 2, Serial: want, SizeBytes: 7}
		got := s.Snapshot(context.Background(), true, true).Disks
		if len(got) != 2 || got[0].Health != 90 || got[1].Serial != want || got[1].Health != 90 {
			t.Fatalf("round %d: %+v", n, got)
		}
	}
	if a, b := reads[1].Load(), reads[2].Load(); a != 1 || b != 2 {
		t.Errorf("%d and %d reads, want 1 and 2", a, b)
	}
	second = Disk{}
	if got := s.Snapshot(context.Background(), true, true).Disks; len(got) != 1 {
		t.Errorf("unplugged disk stays: %+v", got)
	}
}
