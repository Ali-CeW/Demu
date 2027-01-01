package niimbot

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"olfe.tr/disksentinel-pro/internal/printers"
)

// other is a second kind of printer that takes manual addresses.
type other struct {
	scan    func(context.Context) ([]printers.Device, error)
	mu      sync.Mutex
	added   []string
	printed int
}

func (o *other) Scan(ctx context.Context) ([]printers.Device, error) { return o.scan(ctx) }
func (o *other) Owns(id string) bool                                 { return strings.HasPrefix(id, "raw:") }
func (o *other) Connect(context.Context, string) (printers.Info, error) {
	return printers.Info{Model: "Other"}, nil
}
func (o *other) Disconnect(string) {}
func (o *other) Print(_ context.Context, _ string, _ printers.Job, progress func(int, int)) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.printed++
	progress(1, 1)
	return nil
}
func (o *other) Add(address, language string) (printers.Device, error) {
	if !strings.Contains(address, ".") {
		return printers.Device{}, errors.New("bad address")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.added = append(o.added, address+" "+language)
	return printers.Device{ID: "raw:" + address, Name: address, Kind: printers.KindRaw}, nil
}

func newTestManager(t *testing.T, path, old string, b ...printers.Backend) *Manager {
	t.Helper()
	m, err := NewManager(path, old, b...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

// post sends a request and returns the status code and the decoded answer.
func post(t *testing.T, h http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(b)))
	var v map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("%s %s: %v in %q", method, path, err, w.Body)
	}
	return w.Code, v
}

func pngText(t *testing.T) string {
	var b bytes.Buffer
	if err := png.Encode(&b, pattern(591, 354)); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestHTTP(t *testing.T) {
	f := b21pro()
	path := filepath.Join(t.TempDir(), "sub", "printer.json")
	o := &other{scan: func(context.Context) ([]printers.Device, error) { return nil, errors.New("spooler is off") }}
	m := newTestManager(t, path, "", testBackend(t, f), o)
	h := m.Handler()

	if c, v := post(t, h, "POST", "/api/printer/print", map[string]any{"png": pngText(t)}); c != 400 || v["error"] != ErrNoSelection.Error() {
		t.Errorf("print without printer: %d %v", c, v)
	}
	c, v := post(t, h, "GET", "/api/printer/scan?seconds=1", nil)
	if c != 200 || len(v["devices"].([]any)) != 1 || len(v["warnings"].([]any)) != 1 || v["warnings"].([]any)[0] != "spooler is off" {
		t.Errorf("scan: %d %v", c, v)
	}
	if c, v := post(t, h, "POST", "/api/printer/connect", map[string]any{"id": "nope"}); c != 400 || v["error"] != ErrUnknownPrinter.Error() {
		t.Errorf("connect to nothing: %d %v", c, v)
	}
	if c, v := post(t, h, "POST", "/api/printer/connect", map[string]any{"id": "ble:AA"}); c != 200 || v["connected"] != true || v["name"] != "B21_Pro-H123456789" || v["info"].(map[string]any)["model"] != "B21 Pro" {
		t.Errorf("connect: %d %v", c, v)
	}
	if c, v := post(t, h, "POST", "/api/printer/disconnect", nil); c != 200 || v["connected"] != false {
		t.Errorf("disconnect: %d %v", c, v)
	}
	if c, v := post(t, h, "POST", "/api/printer/settings", map[string]any{"density": 4, "rotate": 180, "offsetXMm": 1.5, "manual": []any{"x"}}); c != 400 {
		t.Errorf("manual list of a wrong type: %d %v", c, v)
	}
	if c, v := post(t, h, "POST", "/api/printer/settings", map[string]any{"density": 4, "rotate": 180, "offsetXMm": 1.5}); c != 200 || v["density"] != 4.0 || v["id"] != "ble:AA" || v["copies"] != 1.0 {
		t.Errorf("settings: %d %v", c, v)
	}
	for _, bad := range []map[string]any{{"copies": 0}, {"rotate": 45}, {"labelWidthMm": 1}, {"density": 99}, {"offsetYMm": 1e9}} {
		if c, _ := post(t, h, "POST", "/api/printer/settings", bad); c != 400 {
			t.Errorf("%v was accepted", bad)
		}
	}
	// Prints to the remembered printer without an explicit connect.
	if c, v := post(t, h, "POST", "/api/printer/print", map[string]any{"png": "data:image/png;base64," + pngText(t), "widthMm": 50, "heightMm": 30, "copies": 2}); c != 200 || v["connected"] != true {
		t.Errorf("print: %d %v", c, v)
	} else if j := v["job"].(map[string]any); j["running"] != false || j["page"] != 2.0 || j["total"] != 2.0 || j["error"] != "" {
		t.Errorf("job: %v", j)
	}
	f.check(t)
	if f.density != 4 {
		t.Errorf("density %d", f.density)
	}
	if c, _ := post(t, h, "POST", "/api/printer/print", map[string]any{"png": "AAAA"}); c != 400 {
		t.Error("a damaged picture was accepted")
	}

	if c, v := post(t, h, "POST", "/api/printer/add", map[string]any{"address": "nowhere"}); c != 400 || v["error"] != "bad address" {
		t.Errorf("bad add: %d %v", c, v)
	}
	if c, v := post(t, h, "POST", "/api/printer/add", map[string]any{"address": "10.0.0.5", "language": "zpl"}); c != 200 || v["id"] != "raw:10.0.0.5" {
		t.Errorf("add: %d %v", c, v)
	}

	// A new manager knows everything again.
	o2 := &other{scan: func(ctx context.Context) ([]printers.Device, error) { <-ctx.Done(); return nil, ctx.Err() }}
	m2 := newTestManager(t, path, "", testBackend(t, b1()), o2)
	if s := m2.Settings(); s.ID != "ble:AA" || s.Rotate != 180 || len(s.Manual) != 1 || s.Manual[0].Language != "zpl" {
		t.Errorf("stored settings: %+v", s)
	}
	r := m2.Scan(context.Background(), 50*time.Millisecond)
	if len(r.Devices) != 2 || len(r.Warnings) != 0 || len(o2.added) != 1 {
		t.Errorf("second scan: %+v, added %v", r, o2.added)
	}
	if err := m2.Connect(context.Background(), "raw:10.0.0.5"); err != nil {
		t.Error(err)
	}
	if err := m2.Print(context.Background(), testJob()); err != nil || o2.printed != 1 {
		t.Errorf("print on the other backend: %v", err)
	}
	h2 := m2.Handler()
	if c, v := post(t, h2, "POST", "/api/printer/remove", map[string]any{"id": "raw:10.0.0.5"}); c != 200 {
		t.Errorf("remove: %d %v", c, v)
	}
	if s := m2.Settings(); s.ID != "" || len(s.Manual) != 0 {
		t.Errorf("after remove: %+v", s)
	}
}

func TestBusyAndCancel(t *testing.T) {
	f := b1()
	f.stuck = true
	m := newTestManager(t, filepath.Join(t.TempDir(), "p.json"), "", testBackend(t, f))
	if err := m.Connect(context.Background(), "ble:AA"); err != nil {
		t.Fatal(err)
	}
	h := m.Handler()
	result := make(chan error, 1)
	go func() { result <- m.Print(context.Background(), testJob()) }()
	wait(t, "the job", func() bool { return m.Status().Job.Running && f.saw(cmdPageEnd) })
	if err := m.Print(context.Background(), testJob()); !errors.Is(err, ErrBusy) {
		t.Errorf("second job: %v", err)
	}
	if c, _ := post(t, h, "POST", "/api/printer/cancel", nil); c != 200 {
		t.Error("cancel failed")
	}
	if err := <-result; !errors.Is(err, ErrCancelled) {
		t.Errorf("cancelled job: %v", err)
	}
	if s := m.Status(); s.Job.Running || s.Job.Error != ErrCancelled.Error() || !s.Connected {
		t.Errorf("status: %+v", s)
	}
}

func TestDisconnectWhileConnecting(t *testing.T) {
	f := b1()
	f.silent = true
	b := testBackend(t, f)
	b.t.answer = time.Minute
	m := newTestManager(t, filepath.Join(t.TempDir(), "p.json"), "", b)
	result := make(chan error, 1)
	go func() { result <- m.Connect(context.Background(), "ble:AA") }()
	wait(t, "connecting", func() bool { return m.Status().Connecting })
	m.Disconnect(context.Background())
	if err := <-result; err == nil {
		t.Error("connected")
	}
	if s := m.Status(); s.Connecting || s.Connected {
		t.Errorf("%+v", s)
	}
}

func TestScanWithHangingBackend(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	hang := &other{scan: func(context.Context) ([]printers.Device, error) { <-release; return nil, nil }}
	m := newTestManager(t, filepath.Join(t.TempDir(), "p.json"), "", hang, testBackend(t, b1()))
	r := m.Scan(context.Background(), 10*time.Millisecond)
	if len(r.Devices) != 1 || len(r.Warnings) != 1 {
		t.Errorf("%+v", r)
	}
}

func TestConcurrentUse(t *testing.T) {
	m := newTestManager(t, filepath.Join(t.TempDir(), "p.json"), "", testBackend(t, b1()))
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			switch i % 6 {
			case 0:
				_ = m.Connect(ctx, "ble:AA")
			case 1:
				_ = m.Print(ctx, testJob())
			case 2:
				m.Disconnect(ctx)
			case 3:
				m.Scan(ctx, 5*time.Millisecond)
			case 4:
				m.Status()
			case 5:
				_, _ = m.update(func(s *Settings) error { s.Density = 2; return nil })
			}
		})
	}
	wg.Wait()
	if s := m.Status(); s.Connecting || s.Job.Running {
		t.Errorf("%+v", s)
	}
	if err := m.Connect(context.Background(), "ble:AA"); err != nil {
		t.Error(err)
	}
}

func TestOldConfigAndDamage(t *testing.T) {
	dir := t.TempDir()
	old, path := filepath.Join(dir, "config.json"), filepath.Join(dir, "printer.json")
	os.WriteFile(old, []byte(`{"hidden":[],"printer":{"port":"COM7","density":5,"labelType":77,"labelWidthMm":40,"labelHeightMm":20}}`), 0o644)
	s := newTestManager(t, path, old).Settings()
	if s.ID != "serial:COM7" || s.Density != 5 || s.LabelType != 1 || s.Copies != 1 || s.LabelWidthMm != 40 || s.LabelHeightMm != 20 {
		t.Errorf("%+v", s)
	}
	os.WriteFile(path, []byte(`{"id":`), 0o644)
	if s := newTestManager(t, path, old).Settings(); s.LabelWidthMm != 50 {
		t.Errorf("%+v", s)
	}
	if _, err := os.Stat(path + ".damaged"); err != nil {
		t.Error("the damaged file is gone")
	}
}
