package sysprint

import (
	"context"
	"errors"
	"image"
	"os"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
	"olfe.tr/disksentinel-pro/internal/printers"
)

func TestStructSizes(t *testing.T) {
	if s := unsafe.Sizeof(devMode{}); s != 220 {
		t.Error("DEVMODEW", s)
	}
	if s := unsafe.Sizeof(printerInfo2{}); s != 136 {
		t.Error("PRINTER_INFO_2", s)
	}
	if o := unsafe.Offsetof(devMode{}.formName); o != 102 {
		t.Error("dmFormName", o)
	}
}

func TestPaperChoices(t *testing.T) {
	a4 := paper{id: 9, w: 210, h: 297}
	a6 := paper{id: 70, w: 105, h: 148}
	dymo := paper{id: 300, w: 28, h: 89}
	shipping := paper{id: 301, w: 101.6, h: 152.4}
	user := paper{id: paperUser, w: 50, h: 30}
	cases := []struct {
		name       string
		papers     []paper
		standard   paper
		w, h       float64
		maxW, maxH float64
		label      bool
		want       []choice
	}{
		{"listed", []paper{dymo, shipping}, dymo, 28, 89, 56, 0, true, []choice{{id: 300, w: 28, h: 89}}},
		{"listed, turned", []paper{dymo, shipping}, dymo, 89, 28, 0, 0, true, []choice{{id: 300, w: 28, h: 89, landscape: true}}},
		{"inch size in mm", []paper{dymo, shipping}, dymo, 102, 152, 0, 0, true, []choice{{id: 301, w: 101.6, h: 152.4}}},
		{"custom first", []paper{dymo, shipping, user}, dymo, 50, 30, 0, 0, true, []choice{
			{id: paperUser, w: 50, h: 30, exact: true}, {id: paperUser, w: 30, h: 50, landscape: true, exact: true}, {id: 301, w: 101.6, h: 152.4}}},
		{"too wide for the head", []paper{dymo}, dymo, 100, 50, 56, 500, true, []choice{{id: paperUser, w: 50, h: 100, landscape: true, exact: true}}},
		{"office printer keeps its paper", []paper{a6, a4}, a4, 50, 30, 0, 0, false, []choice{
			{id: paperUser, w: 50, h: 30, exact: true}, {id: paperUser, w: 30, h: 50, landscape: true, exact: true}, {id: 9, w: 210, h: 297}}},
		{"nothing fits", []paper{dymo}, dymo, 300, 300, 56, 56, true, nil},
	}
	for _, c := range cases {
		got := paperChoices(c.papers, c.standard, c.w, c.h, c.maxW, c.maxH, c.label)
		if len(got) < len(c.want) || len(c.want) == 0 && len(got) > 0 {
			t.Errorf("%s: %+v", c.name, got)
			continue
		}
		for i := range c.want {
			if got[i] != c.want[i] {
				t.Errorf("%s: choice %d is %+v, want %+v", c.name, i, got[i], c.want[i])
			}
		}
	}
}

func TestSetChoice(t *testing.T) {
	d := devMode{fields: dmFormName | dmScale | dmDuplex, scale: 50, duplex: 2, copies: 7}
	d.formName[0] = 'A'
	setChoice(&d, choice{id: paperUser, w: 50, h: 30.5, landscape: true})
	if d.paperWidth != 500 || d.paperLength != 305 || d.orientation != 2 || d.copies != 1 || d.scale != 100 || d.duplex != 1 ||
		d.formName[0] != 0 || d.fields&dmFormName != 0 || d.fields&(dmPaperLength|dmPaperWidth) != dmPaperLength|dmPaperWidth {
		t.Errorf("%+v", d)
	}
}

func TestLabelRect(t *testing.T) {
	s := surface{dpiX: 600, dpiY: 300, offX: 100, offY: 50}
	// 25.4 mm is one inch; the unprintable edge moves the origin.
	if r := s.labelRect(25.4, 50.8, 0, 0); r != image.Rect(-100, -50, 500, 550) {
		t.Error(r)
	}
	if r := s.labelRect(25.4, 50.8, 12.7, -2.54); r != image.Rect(200, -80, 800, 520) {
		t.Error(r)
	}
}

// memoryDC is a drawing surface that is not connected to any device.
func memoryDC(t *testing.T, w, h, bitCount int) (hdc uintptr, black func(x, y int) bool) {
	t.Helper()
	create, section := gdi32.NewProc("CreateCompatibleDC"), gdi32.NewProc("CreateDIBSection")
	selectObject, deleteObject, flush := gdi32.NewProc("SelectObject"), gdi32.NewProc("DeleteObject"), gdi32.NewProc("GdiFlush")
	hdc, _, _ = create.Call(0)
	bi := bitmapInfo{size: 40, width: int32(w), height: -int32(h), planes: 1, bitCount: uint16(bitCount), palette: [2]uint32{0, 0xFFFFFF}}
	var bits unsafe.Pointer
	bmp, _, _ := section.Call(hdc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hdc == 0 || bmp == 0 {
		t.Fatal("no memory DC")
	}
	old, _, _ := selectObject.Call(hdc, bmp)
	stride := (w*bitCount + 31) / 32 * 4
	mem := unsafe.Slice((*byte)(bits), stride*h)
	for i := range mem {
		mem[i] = 0xFF
	}
	t.Cleanup(func() {
		selectObject.Call(hdc, old)
		deleteObject.Call(bmp)
		pDeleteDC.Call(hdc)
	})
	return hdc, func(x, y int) bool {
		flush.Call()
		if bitCount == 1 {
			return mem[y*stride+x/8]&(0x80>>(x&7)) == 0
		}
		return mem[y*stride+x*bitCount/8] < 128
	}
}

func TestDrawLabelInMemory(t *testing.T) {
	for _, c := range []struct {
		bits  int
		crisp bool
	}{{1, true}, {24, true}, {24, false}} {
		// 200 dpi: the label is 400 x 200 px, moved 20 right and 10/5 to the
		// left and up by the unprintable edge.
		s := surface{dpiX: 200, dpiY: 200, physW: 440, physH: 220, offX: 10, offY: 5, printW: 420, printH: 210, mono: c.bits == 1}
		src := mustPage(t, printers.Job{Image: sample(400, 200), WidthMm: 50.8, HeightMm: 25.4, OffsetXMm: 2.54})
		hdc, black := memoryDC(t, s.printW, s.printH, c.bits)
		if err := drawLabel(hdc, s, src, c.crisp); err != nil {
			t.Fatal(err)
		}
		wrong := 0
		for y := range s.printH {
			for x := range s.printW {
				p := image.Pt(x-10, y+5)
				want := p.In(src.img.Rect) && src.img.RGBAAt(p.X, p.Y).R < 128
				if black(x, y) != want {
					wrong++
				}
			}
		}
		if wrong > 0 {
			t.Errorf("%+v: %d wrong pixels", c, wrong)
		}
		// A solid image of any size covers exactly the area of the label.
		solid := src
		solid.img = flatten(image.NewGray(image.Rect(0, 0, 3, 7)))
		hdc, black = memoryDC(t, s.printW, s.printH, c.bits)
		if err := drawLabel(hdc, s, solid, c.crisp); err != nil {
			t.Fatal(err)
		}
		for y := range s.printH {
			for x := range s.printW {
				if black(x, y) != image.Pt(x-10, y+5).In(image.Rect(0, 0, 400, 200)) {
					t.Fatalf("%+v: wrong edge at %d,%d", c, x, y)
				}
			}
		}
	}
	s := surface{dpiX: 200, dpiY: 200, printW: 100, printH: 100}
	pg := mustPage(t, printers.Job{Image: sample(40, 20), WidthMm: 50, HeightMm: 25, OffsetXMm: 150})
	hdc, _ := memoryDC(t, 100, 100, 1)
	if drawLabel(hdc, s, pg, true) == nil {
		t.Error("drew a label outside the paper")
	}
}

// fakeDoc records the steps of a print job.
type fakeDoc struct {
	steps  []string
	failAt string
	hook   func(step string)
}

func (f *fakeDoc) do(s string) error {
	f.steps = append(f.steps, s)
	if f.hook != nil {
		f.hook(s)
	}
	if s == f.failAt {
		return errors.New("failed")
	}
	return nil
}
func (f *fakeDoc) startDoc() error  { return f.do("start") }
func (f *fakeDoc) startPage() error { return f.do("page") }
func (f *fakeDoc) paint() error     { return f.do("paint") }
func (f *fakeDoc) endPage() error   { return f.do("endpage") }
func (f *fakeDoc) endDoc() error    { return f.do("end") }
func (f *fakeDoc) abortDoc()        { f.do("abort") }

func TestRunDoc(t *testing.T) {
	run := func(f *fakeDoc, ctx context.Context) (string, error) {
		err := runDoc(ctx, f, 2, nil)
		return strings.Join(f.steps, " "), err
	}
	if s, err := run(&fakeDoc{}, context.Background()); err != nil || s != "start page paint endpage page paint endpage end" {
		t.Error(s, err)
	}
	if s, err := run(&fakeDoc{failAt: "paint"}, context.Background()); err == nil || s != "start page paint abort" {
		t.Error(s, err)
	}
	if s, err := run(&fakeDoc{failAt: "start"}, context.Background()); err == nil || s != "start" {
		t.Error(s, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if s, err := run(&fakeDoc{hook: func(s string) {
		if s == "endpage" {
			cancel()
		}
	}}, ctx); !errors.Is(err, context.Canceled) || s != "start page paint endpage abort" {
		t.Error(s, err)
	}
}

func TestDeviceList(t *testing.T) {
	got := deviceList([]queueInfo{
		{name: "Microsoft Print to PDF", driver: "Microsoft Print To PDF", port: "PORTPROMPT:"},
		{name: "Office", driver: "HP LaserJet"},
		{name: "Brother QL-820NWB", driver: "Brother QL-820NWB"},
		{name: "OneNote (Desktop)", driver: "Send to Microsoft OneNote 16 Driver", port: "nul:"},
	})
	if got[0].Name != "Brother QL-820NWB" || !got[0].Likely || got[1].Name != "Office" || got[1].Likely || got[2].Likely || got[3].Likely {
		t.Errorf("%+v", got)
	}
}

func TestQueueStatus(t *testing.T) {
	if (queueInfo{}).offline() || (queueInfo{}).paper() != nil {
		t.Error("idle printer")
	}
	if q := (queueInfo{status: statusOffline | statusPaperOut | statusDoorOpen}); !q.offline() || *q.paper() || *q.lid() {
		t.Error("broken printer")
	}
}

func TestUnknownQueueIsRefused(t *testing.T) {
	_, err := NewSystem().Connect(context.Background(), "win:sysprint test, no such printer")
	if !errors.Is(err, errQueueNotInstalled) && !errors.Is(err, windows.RPC_S_SERVER_UNAVAILABLE) {
		t.Error(err)
	}
}

// TestEnumerate only reads the list of printers. It runs on request and
// prints counts, no names.
func TestEnumerate(t *testing.T) {
	if os.Getenv("SYSPRINT_ENUMERATE") == "" {
		t.Skip("set SYSPRINT_ENUMERATE=1 to list the installed printers")
	}
	devs, err := NewSystem().Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	label, virtual := 0, 0
	for _, d := range devs {
		if d.Likely {
			label++
		} else if isVirtual(d.Name, d.Model, "") {
			virtual++
		}
	}
	t.Logf("%d printers: %d label, %d virtual, %d other", len(devs), label, virtual, len(devs)-label-virtual)
}
