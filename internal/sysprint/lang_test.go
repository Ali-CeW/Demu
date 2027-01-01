package sysprint

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"olfe.tr/disksentinel-pro/internal/printers"
)

// sample has thin lines, empty bands, long runs and noise.
func sample(w, h int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	rnd := rand.New(rand.NewSource(7))
	for y := range h {
		for x := range w {
			v := uint8(255)
			switch {
			case x == 0 || y == 0 || x == w-1 || y == h-1:
				v = 0
			case y > h/4 && y < h/2 && x%7 < 3:
				v = 0
			case y > h*3/4 && x > w/2:
				v = uint8(rnd.Intn(256))
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return img
}

// pixels is a decoded page.
type pixels struct {
	w, h   int
	black  map[image.Point]bool
	copies int
	head   string
}

func (p *pixels) plot(x0, y0, stride int, data []byte, blackBit byte) {
	for i, b := range data {
		for bit := range 8 {
			if b>>(7-bit)&1 == blackBit {
				p.black[image.Pt(x0+i%stride*8+bit, y0+i/stride)] = true
			}
		}
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func decodeZPL(t *testing.T, b []byte) []pixels {
	s := string(b)
	if !strings.HasPrefix(s, "^XA") || !strings.HasSuffix(s, "^XZ\r\n") {
		t.Fatalf("no ZPL frame: %.60q", s)
	}
	p := pixels{black: map[image.Point]bool{}}
	m := regexp.MustCompile(`\^PW(\d+)\^LL(\d+)`).FindStringSubmatch(s)
	p.w, p.h = atoi(t, m[1]), atoi(t, m[2])
	p.copies = atoi(t, regexp.MustCompile(`\^PQ(\d+)`).FindStringSubmatch(s)[1])
	p.head, _, _ = strings.Cut(s, "^FO")
	for _, f := range regexp.MustCompile(`\^FO0,(\d+)\^GFA,(\d+),(\d+),(\d+),([^^]*)\^FS`).FindAllStringSubmatch(s, -1) {
		total, stride := atoi(t, f[3]), atoi(t, f[4])
		if total > 99999 {
			t.Errorf("graphic field of %d bytes", total)
		}
		var lines []string
		line, repeat := "", 0
		flush := func() {
			if len(line) > stride*2 {
				t.Fatalf("line overflow %d > %d", len(line), stride*2)
			}
			if len(line) == stride*2 {
				lines, line = append(lines, line), ""
			}
		}
		for _, c := range f[5] {
			switch {
			case c >= 'G' && c <= 'Y':
				repeat += int(c-'G') + 1
			case c >= 'g' && c <= 'z':
				repeat += (int(c-'g') + 1) * 20
			case c == ',':
				line += strings.Repeat("0", stride*2-len(line))
				flush()
			case c == ':':
				lines = append(lines, lines[len(lines)-1])
			default:
				line += strings.Repeat(string(c), max(repeat, 1))
				repeat = 0
				flush()
			}
		}
		data, err := hex.DecodeString(strings.Join(lines, ""))
		if err != nil || len(data) != total || line != "" {
			t.Fatalf("decoded %d of %d bytes, rest %q: %v", len(data), total, line, err)
		}
		p.plot(0, atoi(t, f[1]), stride, data, 1)
	}
	return []pixels{p}
}

// decodeBinary reads TSPL and EPL: text lines with graphics in between.
func decodeBinary(t *testing.T, b []byte, graphic *regexp.Regexp) pixels {
	p := pixels{black: map[image.Point]bool{}}
	for len(b) > 0 {
		if m := graphic.FindSubmatch(b); m != nil {
			y, stride, rows := atoi(t, string(m[1])), atoi(t, string(m[2])), atoi(t, string(m[3]))
			b = b[len(m[0]):]
			p.plot(0, y, stride, b[:stride*rows], 0)
			b = b[stride*rows:]
			if b[0] != '\r' && b[0] != '\n' {
				t.Fatalf("graphic not closed: %q", b[:1])
			}
			continue
		}
		line, rest, _ := bytes.Cut(b, []byte("\n"))
		p.head += strings.TrimRight(string(line), "\r") + "\n"
		b = rest
	}
	return p
}

func decodeTSPL(t *testing.T, b []byte) []pixels {
	p := decodeBinary(t, b, tsplGraphic)
	m := regexp.MustCompile(`SIZE ([\d.]+) mm,([\d.]+) mm`).FindStringSubmatch(p.head)
	w, _ := strconv.ParseFloat(m[1], 64)
	h, _ := strconv.ParseFloat(m[2], 64)
	p.w, p.h = roundInt(w*8), roundInt(h*8)
	p.copies = atoi(t, regexp.MustCompile(`PRINT 1,(\d+)\n$`).FindStringSubmatch(p.head)[1])
	return []pixels{p}
}

func decodeEPL(t *testing.T, b []byte) []pixels {
	p := decodeBinary(t, b, regexp.MustCompile(`^GW0,(\d+),(\d+),(\d+),`))
	p.w = atoi(t, regexp.MustCompile(`\nq(\d+)\n`).FindStringSubmatch(p.head)[1])
	p.h = atoi(t, regexp.MustCompile(`\nQ(\d+),`).FindStringSubmatch(p.head)[1])
	p.copies = atoi(t, regexp.MustCompile(`\nP(\d+)\n$`).FindStringSubmatch(p.head)[1])
	return []pixels{p}
}

func decodeESCPOS(t *testing.T, b []byte) []pixels {
	var out []pixels
	for len(b) > 0 {
		last := len(out) - 1
		switch {
		case bytes.HasPrefix(b, []byte("\x1b@")):
			out = append(out, pixels{black: map[image.Point]bool{}, copies: 1})
			b = b[2:]
		case bytes.HasPrefix(b, []byte("\x1dv0\x00")):
			stride, rows := int(b[4])|int(b[5])<<8, int(b[6])|int(b[7])<<8
			out[last].plot(0, out[last].h, stride, b[8:8+stride*rows], 1)
			out[last].w, out[last].h = stride*8, out[last].h+rows
			b = b[8+stride*rows:]
		case bytes.HasPrefix(b, []byte("\x1d(K\x02\x001")):
			out[last].head += fmt.Sprint("density ", int8(b[6]), " ")
			b = b[7:]
		case bytes.HasPrefix(b, []byte("\x1dVB\x00")):
			out[last].head += "cut"
			b = b[4:]
		case bytes.HasPrefix(b, []byte("\x1d\x0c")):
			out[last].head += "next"
			b = b[2:]
		default:
			t.Fatalf("unknown command %q", b[:min(len(b), 8)])
		}
	}
	return out
}

func decodeCPCL(t *testing.T, b []byte) []pixels {
	p := pixels{black: map[image.Point]bool{}}
	for _, line := range strings.Split(string(b), "\r\n") {
		f := strings.Fields(line)
		if len(f) == 6 && f[0] == "EG" {
			data, err := hex.DecodeString(f[5])
			if err != nil || len(data) != atoi(t, f[1])*atoi(t, f[2]) {
				t.Fatal("bad graphic", err)
			}
			p.plot(atoi(t, f[3]), atoi(t, f[4]), atoi(t, f[1]), data, 1)
			continue
		}
		p.head += line + "\n"
	}
	m := regexp.MustCompile(`^! 0 200 200 (\d+) (\d+)\nPAGE-WIDTH (\d+)\n`).FindStringSubmatch(p.head)
	p.h, p.copies, p.w = atoi(t, m[1]), atoi(t, m[2]), atoi(t, m[3])
	return []pixels{p}
}

var tsplGraphic = regexp.MustCompile(`^BITMAP 0,(\d+),(\d+),(\d+),0,`)

var decoders = map[string]func(*testing.T, []byte) []pixels{
	langZPL: decodeZPL, langTSPL: decodeTSPL, langEPL: decodeEPL, langESCPOS: decodeESCPOS, langCPCL: decodeCPCL,
}

func mustPage(t *testing.T, job printers.Job) page {
	t.Helper()
	p, err := newPage(job)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLanguagesDecodeToTheSameBitmap(t *testing.T) {
	for lang, decode := range decoders {
		for _, size := range [][2]float64{{50, 30}, {33, 12.5}, {100, 150}} {
			t.Run(fmt.Sprint(lang, size), func(t *testing.T) {
				w, h := roundInt(size[0]*8), roundInt(size[1]*8)
				img := sample(w, h) // one pixel per dot, so it must survive as it is
				pg := mustPage(t, printers.Job{Image: img, WidthMm: size[0], HeightMm: size[1], Copies: 3, LabelType: 1})
				p, err := encode(lang, pg, 203)
				if err != nil {
					t.Fatal(err)
				}
				pages, copies := decode(t, p.bytes()), 0
				for _, got := range pages {
					copies += got.copies
					if got.w != w && got.w != (w+7)/8*8 || got.h != h {
						t.Fatalf("size %dx%d, want %dx%d", got.w, got.h, w, h)
					}
					wrong := 0
					for y := range h {
						for x := range (w + 7) / 8 * 8 {
							want := x < w && img.GrayAt(x, y).Y < 128
							if got.black[image.Pt(x, y)] != want {
								wrong++
							}
						}
					}
					if wrong > 0 {
						t.Errorf("%d wrong pixels", wrong)
					}
				}
				if copies != 3 {
					t.Errorf("%d copies", copies)
				}
				done := 0
				for _, c := range p.chunks {
					done = max(done, c.pageDone)
				}
				if done != 3 {
					t.Errorf("progress ends at %d", done)
				}
			})
		}
	}
}

func TestMediaAndDensity(t *testing.T) {
	cases := []struct {
		lang          string
		media, darker int
		want          string
	}{
		{langZPL, 1, 3, "^MNY"}, {langZPL, 2, 1, "^MNM"}, {langZPL, 3, 5, "^MNN"}, {langZPL, 1, 5, "^MD10"}, {langZPL, 1, 0, "^MD0"},
		{langZPL, 1, 1, "^MD-10"},
		{langTSPL, 1, 3, "GAP 2 mm,0 mm"}, {langTSPL, 2, 3, "BLINE 3 mm"}, {langTSPL, 3, 3, "GAP 0 mm,0 mm"}, {langTSPL, 1, 5, "DENSITY 12\n"},
		{langEPL, 1, 3, "Q80,24\n"}, {langEPL, 2, 3, "Q80,B24\n"}, {langEPL, 3, 3, "Q80,0\n"}, {langEPL, 1, 1, "\nD4\n"},
		{langESCPOS, 1, 3, "next"}, {langESCPOS, 3, 3, "cut"}, {langESCPOS, 1, 1, "density -4 next"}, {langESCPOS, 1, 9, "density 4 next"},
		{langCPCL, 1, 3, "GAP-SENSE"}, {langCPCL, 2, 3, "BAR-SENSE"}, {langCPCL, 3, 3, "JOURNAL"}, {langCPCL, 1, 5, "TONE 80\n"},
	}
	for _, c := range cases {
		pg := mustPage(t, printers.Job{Image: sample(40, 20), WidthMm: 20, HeightMm: 10, LabelType: c.media, Density: c.darker})
		p, err := encode(c.lang, pg, 203)
		if err != nil {
			t.Fatal(err)
		}
		if head := decoders[c.lang](t, p.bytes())[0].head; !strings.Contains(head, c.want) {
			t.Errorf("%s media %d density %d: no %q in %q", c.lang, c.media, c.darker, c.want, head)
		}
	}
}

func TestPageChecksAndRotation(t *testing.T) {
	img := image.NewGray(image.Rect(5, 5, 8, 7)) // 3x2, all black
	for _, p := range []image.Point{{6, 5}, {7, 5}, {5, 6}, {6, 6}, {7, 6}} {
		img.SetGray(p.X, p.Y, color.Gray{Y: 255})
	}
	for rot, want := range map[int]image.Point{0: {0, 0}, 90: {1, 0}, 180: {2, 1}, 270: {0, 2}} {
		p := mustPage(t, printers.Job{Image: img, WidthMm: 30, HeightMm: 20, Rotate: rot})
		if (rot%180 == 0) != (p.wMm == 30) {
			t.Errorf("rotate %d: %v x %v mm", rot, p.wMm, p.hMm)
		}
		for y := range p.img.Rect.Dy() {
			for x := range p.img.Rect.Dx() {
				if (p.img.RGBAAt(x, y).R == 0) != (image.Pt(x, y) == want) {
					t.Errorf("rotate %d: wrong pixel at %d,%d", rot, x, y)
				}
			}
		}
	}
	nan := 0.0
	nan /= nan
	for _, j := range []printers.Job{
		{}, {Image: img}, {Image: img, WidthMm: nan, HeightMm: 1}, {Image: img, WidthMm: 10, HeightMm: 1e9},
		{Image: img, WidthMm: 10, HeightMm: 10, Rotate: 45}, {Image: img, WidthMm: 10, HeightMm: 10, Copies: 5000},
		{Image: img, WidthMm: 10, HeightMm: 10, OffsetXMm: 1e9},
	} {
		if _, err := newPage(j); err == nil {
			t.Errorf("accepted %+v", j)
		}
	}
	// Transparent is paper, not black.
	if p := mustPage(t, printers.Job{Image: image.NewNRGBA(image.Rect(0, 0, 2, 2)), WidthMm: 5, HeightMm: 5}); p.img.RGBAAt(0, 0).R != 255 {
		t.Error("transparent became black")
	}
}

func TestScaleAndOffset(t *testing.T) {
	black := image.NewGray(image.Rect(0, 0, 3, 3))
	pg := mustPage(t, printers.Job{Image: black, WidthMm: 10, HeightMm: 10, OffsetXMm: 2, OffsetYMm: -3})
	for dpi, k := range map[int]float64{203: 8, 300: 300 / 25.4, 600: 600 / 25.4} {
		bm, err := labelBitmap(pg, dpi)
		if err != nil {
			t.Fatal(err)
		}
		n := roundInt(10 * k)
		if bm.w != n || bm.h != n {
			t.Errorf("%d dpi: %dx%d", dpi, bm.w, bm.h)
		}
		for y := range bm.h {
			for x := range bm.w {
				want := x >= roundInt(2*k) && y < n-roundInt(3*k)
				if bm.black(x, y) != want {
					t.Fatalf("%d dpi: wrong at %d,%d", dpi, x, y)
				}
			}
		}
	}
}
