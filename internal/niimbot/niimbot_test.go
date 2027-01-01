package niimbot

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"io"
	"net"
	"runtime"
	"slices"
	"testing"
	"time"

	"olfe.tr/disksentinel-pro/internal/printers"
)

func TestPacketBytes(t *testing.T) {
	// From a recorded session.
	if got := pkt(cmdConnect, 1).Bytes(); !bytes.Equal(got, unhex("03 5555 c1 01 01 c1 aaaa")) {
		t.Errorf("connect is % x", got)
	}
	if got := pkt(cmdPrinterInfo, 8).Bytes(); !bytes.Equal(got, unhex("5555 40 01 08 49 aaaa")) {
		t.Errorf("info is % x", got)
	}
}

func TestDecoder(t *testing.T) {
	now := time.Now()
	good := []Packet{pkt(0x48, 3, 0x11), pkt(0x55, 0x55, 0x55, 0xaa, 0xaa), pkt(0xd3)}
	var stream []byte
	stream = append(stream, 0xff, 0x55, 0x00, 0xaa)
	for _, p := range good {
		stream = append(stream, p.Bytes()...)
		broken := p.Bytes()
		broken[len(broken)-3] ^= 0xff
		stream = append(stream, broken...)
	}
	stream = append(stream, pkt(1, 2).Bytes()...)
	want := append(slices.Clone(good), pkt(1, 2))
	same := func(got []Packet) bool {
		return slices.EqualFunc(got, want, func(a, b Packet) bool { return a.Cmd == b.Cmd && bytes.Equal(a.Data, b.Data) })
	}
	for _, size := range []int{1, 2, 3, 7, len(stream)} {
		var d decoder
		var got []Packet
		for part := range slices.Chunk(stream, size) {
			got = append(got, d.feed(part, now)...)
		}
		if !same(got) {
			t.Errorf("in parts of %d: got %x", size, got)
		}
	}
	// A cut off packet must not swallow what comes later.
	var d decoder
	d.feed(unhex("5555 48 ff 01"), now)
	if got := d.feed(pkt(1, 2).Bytes(), now.Add(3*time.Second)); len(got) != 1 {
		t.Errorf("after a cut off packet: %x", got)
	}
}

func FuzzDecoder(f *testing.F) {
	f.Add(unhex("5555 48 02 0311 58 aaaa 5555"))
	f.Fuzz(func(t *testing.T, b []byte) {
		var d decoder
		now := time.Now()
		for part := range slices.Chunk(b, 5) {
			d.feed(part, now)
		}
		if len(d.buf) > 262 {
			t.Errorf("%d bytes are kept", len(d.buf))
		}
	})
}

func TestModelFromName(t *testing.T) {
	for name, want := range map[string]string{
		"B21_Pro-H613040618": "B21 Pro", "B1-G327071185": "B1", "D110-G326030306": "D110", "D110_M-H322062548": "D110 M",
		"D11_H-G123456789": "D11 H", "B21-C2B_1234567": "B21 C2B", "NIIMBOT B3S": "B3S", "NIIMBOT X9": "NIIMBOT",
		"B1": "", "Galaxy Watch4 (TW4A)": "", "LE-Bose 700": "", "": "", "B4 speaker": "",
	} {
		if got := modelFromName(name); got != want {
			t.Errorf("%q gives %q, want %q", name, got, want)
		}
	}
}

// pattern is a picture without any symmetry, with empty, thin and full rows.
func pattern(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(3, 5, 3+w, 5+h)) // transparent, counts as white
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if inked(x, y, w, h) {
				img.Set(3+x, 5+y, color.Black)
			}
		}
	}
	return img
}

func inked(x, y, w, h int) bool {
	switch {
	case x < 0 || y < 0 || x >= w || y >= h:
		return false
	case y >= h/2 && y < h/2+h/8:
		return false
	case y < h/10:
		return x > w/5 // equal rows
	case y > h*9/10:
		return x == w/3 || x == w/2
	}
	return (x*7+y*3)%11 < 4 || x < y/3
}

// TestPrint sends a label to each printer family and compares the dots the
// printer received with the picture.
func TestPrint(t *testing.T) {
	for _, c := range []struct {
		name          string
		printer       *fake
		wMm, hMm      float64
		w, h          int
		from          func(col, row int) (x, y int)
		pages, copies int
		density       byte
	}{
		{"B21 Pro", b21pro(), 50, 30, 591, 354, func(c, r int) (int, int) { return c + 7, r }, 1, 3, 5},
		{"B1", b1(), 40, 30, 320, 240, func(c, r int) (int, int) { return c - 32, r }, 1, 2, 5},
		{"D110", d110(), 40, 12, 320, 96, func(c, r int) (int, int) { return r, 95 - c }, 1, 2, 3},
		{"B21", b21(), 50, 30, 400, 240, func(c, r int) (int, int) { return c + 8, r }, 2, 2, 5},
		{"D11", d11(), 30, 12, 240, 96, func(c, r int) (int, int) { return r, 95 - c }, 1, 2, 3},
		{"H1S", h1s(), 30, 12, 240, 96, func(c, r int) (int, int) { return r, 95 - c }, 1, 1, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := testBackend(t, c.printer)
			last := 0
			job := printers.Job{Image: pattern(c.w, c.h), WidthMm: c.wMm, HeightMm: c.hMm, Copies: c.copies, Density: 5, LabelType: 2}
			for round := 0; round < 2; round++ { // the second job uses the same connection
				err := b.Print(context.Background(), "ble:AA", job, func(page, total int) {
					if last = page; total != c.copies || page < 1 || page > total {
						t.Errorf("progress %d of %d", page, total)
					}
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			c.printer.check(t)
			if last != c.copies {
				t.Errorf("progress ends at %d", last)
			}
			if c.printer.density != c.density || c.printer.label != 2 {
				t.Errorf("density %d, label type %d", c.printer.density, c.printer.label)
			}
			if len(c.printer.pages) != 2*c.pages {
				t.Fatalf("%d pages printed", len(c.printer.pages))
			}
			for _, p := range c.printer.pages {
				wrong := 0
				for y := 0; y < p.h; y++ {
					for x := 0; x < p.w; x++ {
						sx, sy := c.from(x, y)
						if p.get(x, y) != inked(sx, sy, c.w, c.h) {
							wrong++
						}
					}
				}
				if wrong > 0 {
					t.Errorf("%d of %d dots are wrong", wrong, p.w*p.h)
				}
			}
		})
	}
}

func TestInfo(t *testing.T) {
	info, err := testBackend(t, b21pro()).Connect(context.Background(), "ble:AA")
	if err != nil {
		t.Fatal(err)
	}
	if info.Model != "B21 Pro" || info.DPI != 300 || info.PrintheadPx != 576 || info.Firmware != "3.13" || info.Serial != "G123456789" ||
		*info.Battery != 50 || !*info.LidClosed || !*info.PaperInserted || info.LabelWidthMm != 40 || info.LabelHeightMm != 60 {
		t.Errorf("%+v", info)
	}
	info, err = testBackend(t, d110()).Connect(context.Background(), "ble:AA")
	if err != nil || info.Model != "D110" || info.DPI != 203 || info.PrintheadPx != 96 || *info.Battery != 75 || !*info.LidClosed || info.PaperInserted != nil {
		t.Errorf("%+v %v", info, err)
	}
}

func testJob() printers.Job {
	return printers.Job{Image: pattern(591, 354), WidthMm: 50, HeightMm: 30, Copies: 1, Density: 3, LabelType: 1}
}

func TestErrors(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		setup func(*fake)
		want  error
	}{
		{"silent", func(f *fake) { f.silent = true }, ErrNoAnswer},
		{"lid", func(f *fake) { f.lidOpen = true }, ErrLidOpen},
		{"paper", func(f *fake) { f.noPaper = true }, ErrNoPaper},
		{"paper ends", func(f *fake) { f.failRow = 100 }, ErrNoPaper},
		{"stuck", func(f *fake) { f.stuck = true }, ErrStalled},
		{"refused", func(f *fake) { f.hello = "00" }, ErrRefused},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := b21pro()
			c.setup(f)
			b := testBackend(t, f)
			if err := b.Print(ctx, "ble:AA", testJob(), nil); !errors.Is(err, c.want) {
				t.Errorf("got %v, want %v", err, c.want)
			}
		})
	}
	// After an error the next job must work on the same printer.
	f := b21pro()
	f.failRow = 100
	b := testBackend(t, f)
	_ = b.Print(ctx, "ble:AA", testJob(), nil)
	f.set(func() { f.problems = nil })
	if err := b.Print(ctx, "ble:AA", testJob(), nil); err != nil {
		t.Error(err)
	}
	f.check(t)
}

func TestCancel(t *testing.T) {
	f := b1()
	f.stuck = true
	b := testBackend(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(40*time.Millisecond, cancel)
	if err := b.Print(ctx, "ble:AA", testJob(), nil); !errors.Is(err, ErrCancelled) {
		t.Errorf("got %v", err)
	}
	if !f.saw(cmdCancelPrint) || !f.saw(cmdPrintEnd) {
		t.Errorf("the printer was not told: % x", f.order)
	}
	f.set(func() { f.stuck = false })
	if err := b.Print(context.Background(), "ble:AA", testJob(), nil); err != nil {
		t.Errorf("next job: %v", err)
	}
}

func TestReconnect(t *testing.T) {
	f := b1()
	b := testBackend(t, f)
	ctx := context.Background()
	if _, err := b.Connect(ctx, "ble:AA"); err != nil {
		t.Fatal(err)
	}
	b.cur.rw.Close() // the printer switched off
	if err := b.Print(ctx, "ble:AA", testJob(), nil); err != nil {
		t.Error(err)
	}
	b.Disconnect("ble:AA")
	if _, ok := b.Info("ble:AA"); ok {
		t.Error("still connected")
	}
}

func TestWatch(t *testing.T) {
	before := runtime.NumGoroutine()
	f := b21pro()
	b := testBackend(t, f)
	b.beat = 5 * time.Millisecond
	if _, err := b.Connect(context.Background(), "ble:AA"); err != nil {
		t.Fatal(err)
	}
	f.set(func() { f.lidOpen = true })
	wait(t, "the open lid", func() bool { i, ok := b.Info("ble:AA"); return ok && !*i.LidClosed })
	f.set(func() { f.silent = true })
	wait(t, "the lost link", func() bool { _, ok := b.Info("ble:AA"); return !ok })

	f.set(func() { f.silent = false })
	b.idle = 20 * time.Millisecond
	if _, err := b.Connect(context.Background(), "ble:AA"); err != nil {
		t.Fatal(err)
	}
	wait(t, "the idle disconnect", func() bool { _, ok := b.Info("ble:AA"); return !ok })
	wait(t, "the goroutines to end", func() bool { return runtime.NumGoroutine() <= before })
}

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited in vain for %s", what)
		}
	}
}

func TestRaster(t *testing.T) {
	// Scaling down by three and up by two keeps solid shapes exact.
	shape := func(k int) *image.Gray {
		g := image.NewGray(image.Rect(0, 0, 80*k, 40*k))
		for i := range g.Pix {
			x, y := i%(80*k)/k, i/(80*k)/k
			if !(x >= 10 && x < 31 && y >= 5 && y < 8) {
				g.Pix[i] = 255
			}
		}
		return g
	}
	want := threshold(shape(2), 160, 80)
	for _, k := range []int{1, 6} {
		if got := threshold(shape(k), 160, 80); !bytes.Equal(got.bits, want.bits) {
			t.Errorf("factor %d differs", k)
		}
	}
	// 10 x 5 mm with offset and rotation, on a printer with unknown head.
	job := printers.Job{Image: shape(1), WidthMm: 10, HeightMm: 5, OffsetXMm: 1, OffsetYMm: -0.5}
	b := rasterize(job, 203, 0, false)
	if b.w != 80 || b.h != 40 || !b.get(18, 1) || b.get(17, 1) || !b.get(38, 3) || b.get(39, 3) || b.get(20, 4) {
		t.Errorf("offset is wrong")
	}
	job.OffsetXMm, job.OffsetYMm, job.Rotate = 0, 0, 90
	b = rasterize(job, 203, 0, false)
	if b.w != 40 || b.h != 80 || !b.get(39-5, 10) || !b.get(39-7, 30) || b.get(39-8, 30) || b.get(39-5, 31) {
		t.Errorf("rotation is wrong")
	}
	job.Rotate = 270
	b = rasterize(job, 203, 0, false)
	if !b.get(5, 79-10) || !b.get(7, 79-30) || b.get(8, 79-30) {
		t.Errorf("rotation by 270 is wrong")
	}
	job.Rotate = 180
	if b = rasterize(job, 203, 0, false); !b.get(79-10, 39-5) || b.get(10, 5) {
		t.Errorf("rotation by 180 is wrong")
	}
	// A label drawn upright for a D11 is not turned again.
	b = rasterize(printers.Job{Image: pattern(96, 320), WidthMm: 12, HeightMm: 40}, 203, 96, true)
	if b.w != 96 || b.h != 320 {
		t.Errorf("upright label became %d x %d", b.w, b.h)
	}
}

// slowPipe takes as long for each write as a Bluetooth connection.
type slowPipe struct {
	io.ReadWriteCloser
	starts []time.Time
	delay  time.Duration
}

func (p *slowPipe) Write(b []byte) (int, error) {
	p.starts = append(p.starts, time.Now())
	time.Sleep(p.delay)
	return len(b), nil
}

// The pause counts from packet to packet, it is not added to a slow write.
func TestPacketGap(t *testing.T) {
	for _, c := range []struct{ delay, least, most time.Duration }{
		{0, 200 * time.Millisecond, 400 * time.Millisecond},
		{25 * time.Millisecond, 250 * time.Millisecond, 400 * time.Millisecond},
	} {
		here, there := net.Pipe()
		p := &slowPipe{ReadWriteCloser: here, delay: c.delay}
		l := newConn(p, 20*time.Millisecond)
		for range 11 {
			if err := l.send(context.Background(), pkt(cmdHeartbeat, 1)); err != nil {
				t.Fatal(err)
			}
		}
		if d := p.starts[10].Sub(p.starts[0]); d < c.least || d > c.most {
			t.Errorf("write time %v: 10 packets took %v", c.delay, d)
		}
		l.close()
		there.Close()
	}
}
