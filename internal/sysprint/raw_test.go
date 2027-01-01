package sysprint

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"olfe.tr/disksentinel-pro/internal/printers"
)

func TestAddresses(t *testing.T) {
	good := map[string]string{
		"192.168.1.50":         "raw:192.168.1.50:9100|zpl@300",
		" 192.168.1.50:6101 ":  "raw:192.168.1.50:6101|zpl@300",
		"Printer-1.local":      "raw:printer-1.local:9100|zpl@300",
		"[fe80::1]:9100":       "raw:[fe80::1]:9100|zpl@300",
		"2001:db8::5":          "raw:[2001:db8::5]:9100|zpl@300",
		"win:Zebra | ZD421":    "raw:win:Zebra | ZD421|zpl@300",
		`win:\\server\printer`: `raw:win:\\server\printer|zpl@300`,
		"com3":                 "raw:COM3:9600|zpl@300",
		"COM12:115200":         "raw:COM12:115200|zpl@300",
	}
	for in, want := range good {
		tg, err := parseTarget(in, "ZPL2@300")
		if err != nil || tg.id() != want {
			t.Errorf("%q: %q %v, want %q", in, tg.id(), err, want)
			continue
		}
		if again, err := parseID(tg.id()); err != nil || again != tg {
			t.Errorf("%q does not survive as id: %+v %v", in, again, err)
		}
	}
	for _, in := range []string{
		"", " ", "host:", "host:0", "host:70000", "host:91a", "a b", "http://host", "host/path", "user@host", "-host", "host-",
		"300.1.1.1", "1.2.3", "0x7f.1", "0x7f000001", "2130706433", "0.0.0.0", "224.0.0.1", "255.255.255.255", "::", "fe80::1%3",
		"[::1", "[::1]9100", "[host]:9100", "[::1]:", "COM0:9600x", "COM3:1", "COM999", "win:", "win: x", "win:a,XcvPort", "win:a\x00b", "win:a\nb",
		"host\nx", strings.Repeat("a", 300),
	} {
		if tg, err := parseTarget(in, "zpl"); err == nil {
			t.Errorf("accepted %q as %+v", in, tg)
		}
	}
	for _, l := range []string{"pcl", "zpl@", "zpl@72", "@300x", "zpl@300@300"} {
		if _, err := parseTarget("host", l); err == nil {
			t.Errorf("accepted language %q", l)
		}
	}
	for _, id := range []string{"", "raw:", "raw:host", "win:x", "raw:host|nope", "raw:|zpl"} {
		if _, err := parseID(id); err == nil {
			t.Errorf("accepted id %q", id)
		}
	}
}

// fakePrinter answers status questions and records the rest.
type fakePrinter struct {
	l       net.Listener
	answers map[string]string
	mu      sync.Mutex
	got     []byte
	conns   int
	closed  chan struct{} // one value per connection that ended
}

func startPrinter(t *testing.T, answers map[string]string, serve func(net.Conn)) *fakePrinter {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakePrinter{l: l, answers: answers, closed: make(chan struct{}, 100)}
	t.Cleanup(func() { l.Close() })
	if serve == nil {
		serve = f.serve
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.conns++
			f.mu.Unlock()
			go func() {
				serve(c)
				c.Close()
				f.closed <- struct{}{}
			}()
		}
	}()
	return f
}

func (f *fakePrinter) serve(c net.Conn) {
	buf := make([]byte, 64*1024)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		if a, ok := f.answers[string(buf[:n])]; ok {
			io.WriteString(c, a)
			continue
		}
		f.mu.Lock()
		f.got = append(f.got, buf[:n]...)
		f.mu.Unlock()
	}
}

func (f *fakePrinter) data() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return bytes.Clone(f.got)
}

func testRaw(stall time.Duration) *Raw {
	r := NewRaw()
	r.wait = 150 * time.Millisecond
	r.open = func(ctx context.Context, tg target) (transport, error) {
		if tg.kind != "tcp" {
			panic("tests only use the network loopback")
		}
		tr, err := dialTCP(ctx, tg.address(), stall)
		if tr != nil {
			tr.(*tcpTransport).drain = 300 * time.Millisecond
		}
		return tr, err
	}
	return r
}

func add(t *testing.T, r *Raw, f *fakePrinter, lang string) string {
	t.Helper()
	d, err := r.Add(f.l.Addr().String(), lang)
	if err != nil {
		t.Fatal(err)
	}
	return d.ID
}

func TestAddContactsNothing(t *testing.T) {
	f := startPrinter(t, nil, nil)
	r := testRaw(time.Second)
	id := add(t, r, f, "auto")
	if again := add(t, r, f, "auto"); again != id {
		t.Error("id changed")
	}
	devs, err := r.Scan(context.Background())
	if err != nil || len(devs) != 1 || devs[0].ID != id || !r.Owns(id) || r.Owns("win:x") {
		t.Errorf("scan: %+v %v", devs, err)
	}
	time.Sleep(50 * time.Millisecond)
	f.mu.Lock()
	if f.conns != 0 {
		t.Error("contacted the printer")
	}
	f.mu.Unlock()
	r.Remove(id)
	if devs, _ := r.Scan(context.Background()); len(devs) != 0 {
		t.Error("not removed")
	}
}

func TestDetectLanguage(t *testing.T) {
	cases := []struct {
		name, lang, want, model string
		dpi                     int
		paper, lid              any
		answers                 map[string]string
	}{
		{"zebra", "auto", langZPL, "ZD421-300dpi", 300, false, true, map[string]string{
			"~HI": "\x02ZD421-300dpi,V93.21.07Z,12,8192KB\x03\r\n",
			"~HS": "\x02030,1,0,1245,000,0,0,0,000,0,0,0\x03\r\n\x02000,0,0,0,0,2,4,0,00000000,1,000\x03\r\n\x021234,0\x03\r\n"}},
		{"zebra, resolution by hand", "zpl@203", langZPL, "ZD421-300dpi", 203, nil, nil, map[string]string{
			"~HI": "\x02ZD421-300dpi,V93.21.07Z,12,8192KB\x03\r\n"}},
		{"tsc", "auto", langTSPL, "TTP-244 Pro", 203, false, true, map[string]string{"~!T\r\n": "TTP-244 Pro\r\n", "\x1b!?": "\x04"}},
		{"receipt", "auto@300", langESCPOS, "ESCPOS", 300, true, false, map[string]string{
			"\x10\x04\x02": "\x16", "\x10\x04\x04": "\x12"}},
		{"silent epl", "epl", langEPL, "EPL", 203, nil, nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := startPrinter(t, c.answers, nil)
			r := testRaw(time.Second)
			id := add(t, r, f, c.lang)
			info, err := r.Connect(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			if k := r.known[id]; k.lang != c.want || info.Model != c.model || info.DPI != c.dpi {
				t.Errorf("got %s %q %d", k.lang, info.Model, info.DPI)
			}
			same := func(name string, got *bool, want any) {
				if (got == nil) != (want == nil) || got != nil && *got != want.(bool) {
					t.Errorf("%s: %v, want %v", name, got, want)
				}
			}
			same("paper", info.PaperInserted, c.paper)
			same("lid", info.LidClosed, c.lid)
			if _, ok := r.Info(id); !ok {
				t.Error("not connected")
			}
			r.Disconnect(id)
			if _, ok := r.Info(id); ok {
				t.Error("still connected")
			}
		})
	}
	f := startPrinter(t, nil, nil)
	r := testRaw(time.Second)
	if _, err := r.Connect(context.Background(), add(t, r, f, "auto")); err == nil {
		t.Error("a silent printer got a language")
	}
}

func bigJob() printers.Job {
	return printers.Job{Image: sample(800, 1200), WidthMm: 100, HeightMm: 150, Copies: 2}
}

func TestPrintOverNetwork(t *testing.T) {
	for lang := range decoders {
		f := startPrinter(t, nil, nil)
		r := testRaw(time.Second)
		id := add(t, r, f, lang)
		if _, err := r.Connect(context.Background(), id); err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		f.got = nil
		f.mu.Unlock()
		last := 0
		err := r.Print(context.Background(), id, bigJob(), func(n, total int) {
			if last = n; total != 2 {
				t.Error("total", total)
			}
		})
		if err != nil || last != 2 {
			t.Fatal(lang, err, last)
		}
		<-f.closed // the connection of Connect
		<-f.closed
		want, _ := encode(lang, mustPage(t, bigJob()), 203)
		if !bytes.Equal(f.data(), want.bytes()) {
			t.Errorf("%s: %d bytes arrived, want %d", lang, len(f.data()), len(want.bytes()))
		}
	}
}

func hugeJob() printers.Job {
	// Noise does not compress and is far more than the socket buffers hold.
	j := bigJob()
	j.Copies = 200
	return j
}

func TestPrinterStopsReading(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	hang := func(net.Conn) { <-release }
	r := testRaw(300 * time.Millisecond)
	id := add(t, r, startPrinter(t, nil, hang), "escpos")
	if err := r.Print(context.Background(), id, hugeJob(), nil); err == nil || err.Error() != errStalled().Error() {
		t.Errorf("got %v", err)
	}

	r = testRaw(time.Minute)
	id = add(t, r, startPrinter(t, nil, hang), "escpos")
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := r.Print(ctx, id, hugeJob(), nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("cancel took %v", d)
	}
}

func TestPrinterClosesEarly(t *testing.T) {
	r := testRaw(time.Second)
	f := startPrinter(t, nil, func(c net.Conn) {
		io.ReadFull(c, make([]byte, 5000))
		c.(*net.TCPConn).SetLinger(0)
	})
	if err := r.Print(context.Background(), add(t, r, f, "escpos"), hugeJob(), nil); err == nil || err.Error() != errClosed().Error() {
		t.Errorf("got %v", err)
	}
	addr := f.l.Addr().String()
	f.l.Close()
	d, _ := r.Add(addr, "zpl")
	if err := r.Print(context.Background(), d.ID, bigJob(), nil); err == nil {
		t.Error("printed to a closed port")
	}
}

// cutTransport cancels the job after a number of bytes.
type cutTransport struct {
	got    []byte
	limit  int
	cancel func()
}

func (c *cutTransport) write(ctx context.Context, b []byte) (int, error) {
	n := min(len(b), c.limit-len(c.got))
	c.got = append(c.got, b[:n]...)
	if len(c.got) >= c.limit {
		c.cancel()
		return n, ctx.Err()
	}
	return n, nil
}
func (c *cutTransport) query(context.Context, []byte, time.Duration, func([]byte) bool) ([]byte, bool) {
	return nil, false
}
func (c *cutTransport) finish(context.Context) error { return nil }
func (c *cutTransport) abort(tail []byte)            { c.got = append(c.got, tail...) }
func (c *cutTransport) close()                       {}

// After a cancel the printer must be back at the start of a command, without
// having been told to print.
func TestCancelLeavesPrinterReady(t *testing.T) {
	pg := mustPage(t, printers.Job{Image: sample(400, 240), WidthMm: 50, HeightMm: 30})
	for lang, end := range map[string]string{langZPL: "~JX", langTSPL: "\r\nCLS\r\n", langEPL: "\nN\n", langESCPOS: "\x1b@", langCPCL: "\r\nABORT\r\n"} {
		p, _ := encode(lang, pg, 203)
		size := len(p.bytes())
		for _, limit := range []int{1, size / 3, size / 2, size * 2 / 3} {
			ctx, cancel := context.WithCancel(context.Background())
			tr := &cutTransport{limit: limit, cancel: cancel}
			if err := send(ctx, tr, p, 1, nil); !errors.Is(err, context.Canceled) {
				t.Fatalf("%s: %v", lang, err)
			}
			if !bytes.HasSuffix(tr.got, []byte(end)) {
				t.Errorf("%s cut at %d ends with %q", lang, limit, tr.got[max(0, len(tr.got)-12):])
			}
			if len(tr.got) > limit+2*bandBytes+len(end) {
				t.Errorf("%s: %d bytes after the cancel", lang, len(tr.got)-limit)
			}
			if lang == langTSPL && limit > 200 {
				head := decodeBinaryHead(t, tr.got)
				if strings.Contains(head, "PRINT") || !strings.HasSuffix(head, "CLS\n") {
					t.Errorf("after cancel: %q", head)
				}
			}
		}
	}
}

func decodeBinaryHead(t *testing.T, b []byte) string {
	return decodeBinary(t, b, tsplGraphic).head
}

func TestQueueIsCheckedFirst(t *testing.T) {
	r := NewRaw()
	r.open = func(context.Context, target) (transport, error) { panic("opened a queue") }
	q := queueInfo{name: "Zebra", driver: "ZDesigner ZD421"}
	r.queue = func(context.Context, string) (queueInfo, error) { return q, nil }
	d, err := r.Add("win:Zebra", "auto")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Connect(context.Background(), d.ID); err != nil || r.known[d.ID].lang != langZPL {
		t.Errorf("connect: %v %v", err, r.known)
	}
	q.attributes = attrWorkOffline
	if err := r.Print(context.Background(), d.ID, printers.Job{Image: image.NewGray(image.Rect(0, 0, 1, 1)), WidthMm: 10, HeightMm: 10}, nil); err == nil {
		t.Error("printed to an offline queue")
	}
	q = queueInfo{name: "Office", driver: "Some Laser PCL6"}
	if _, err := r.Connect(context.Background(), d.ID); err == nil {
		t.Error("guessed a language for a laser printer")
	}
}

func TestMissingSerialPort(t *testing.T) {
	if _, err := openSerial(context.Background(), 256, 9600, time.Second); err == nil {
		t.Error("opened COM256")
	}
}
