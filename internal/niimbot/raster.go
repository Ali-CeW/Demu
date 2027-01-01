package niimbot

import (
	"image"
	"math"
	"math/bits"

	"olfe.tr/disksentinel-pro/internal/printers"
)

// bitmap is a 1 bit picture, rows padded to whole bytes, 1 = black.
type bitmap struct {
	w, h, stride int
	bits         []byte
}

func newBitmap(w, h int) *bitmap {
	stride := (w + 7) / 8
	return &bitmap{w: w, h: h, stride: stride, bits: make([]byte, stride*h)}
}

func (b *bitmap) row(y int) []byte { return b.bits[y*b.stride : (y+1)*b.stride] }

func (b *bitmap) set(x, y int) { b.bits[y*b.stride+x/8] |= 0x80 >> (x % 8) }

func (b *bitmap) get(x, y int) bool {
	return x >= 0 && y >= 0 && x < b.w && y < b.h && b.bits[y*b.stride+x/8]&(0x80>>(x%8)) != 0
}

// remap builds a new bitmap whose pixel x, y comes from from(x, y).
func (b *bitmap) remap(w, h int, from func(x, y int) (int, int)) *bitmap {
	out := newBitmap(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if b.get(from(x, y)) {
				out.set(x, y)
			}
		}
	}
	return out
}

// turn rotates clockwise by 0, 90, 180 or 270 degrees.
func (b *bitmap) turn(degrees int) *bitmap {
	switch degrees {
	case 90:
		return b.remap(b.h, b.w, func(x, y int) (int, int) { return y, b.h - 1 - x })
	case 180:
		return b.remap(b.w, b.h, func(x, y int) (int, int) { return b.w - 1 - x, b.h - 1 - y })
	case 270:
		return b.remap(b.h, b.w, func(x, y int) (int, int) { return b.w - 1 - y, x })
	}
	return b
}

// mmToPx converts a length on the label to whole pixels.
func mmToPx(mm float64, dpi int) int { return int(math.Round(mm * float64(dpi) / 25.4)) }

// grey returns the brightness of every pixel, drawn on white paper.
func grey(img image.Image) ([]uint8, int, int) {
	r := img.Bounds()
	w, h := r.Dx(), r.Dy()
	out := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cr, cg, cb, ca := img.At(r.Min.X+x, r.Min.Y+y).RGBA()
			lum := (299*cr+587*cg+114*cb)/1000 + 0xffff - ca
			out[y*w+x] = uint8(min(lum, 0xffff) >> 8)
		}
	}
	return out, w, h
}

// span is the part of the source pixels that one target pixel covers.
type span struct {
	first, last int
	head, tail  float64 // share of the first and of the last pixel
}

func spans(from, to int) []span {
	out := make([]span, to)
	step := float64(from) / float64(to)
	for i := range out {
		a, b := float64(i)*step, float64(i+1)*step
		first := min(int(a), from-1)
		last := max(first, min(int(math.Ceil(b-1e-9))-1, from-1))
		s := span{first: first, last: last, head: float64(first+1) - a, tail: b - float64(last)}
		if first == last {
			s.head, s.tail = b-a, b-a
		}
		out[i] = s
	}
	return out
}

func (s span) weight(i int) float64 {
	switch i {
	case s.first:
		return s.head
	case s.last:
		return s.tail
	}
	return 1
}

// threshold scales the picture to w x h by the area each dot covers and makes
// it black and white, so no grey edges appear. A picture that already has the
// right size is taken over dot by dot.
func threshold(img image.Image, w, h int) *bitmap {
	src, sw, sh := grey(img)
	out := newBitmap(w, h)
	if sw == w && sh == h {
		for i, v := range src {
			if v < 128 {
				out.set(i%w, i/w)
			}
		}
		return out
	}
	cols, rows := spans(sw, w), spans(sh, h)
	for y, ry := range rows {
		for x, rx := range cols {
			var sum, area float64
			for sy := ry.first; sy <= ry.last; sy++ {
				wy := ry.weight(sy)
				for sx := rx.first; sx <= rx.last; sx++ {
					a := wy * rx.weight(sx)
					sum += a * float64(src[sy*sw+sx])
					area += a
				}
			}
			if sum < 128*area {
				out.set(x, y)
			}
		}
	}
	return out
}

// rasterize turns a job into the rows the print head needs. head is its width
// in pixels, 0 when unknown.
func rasterize(job printers.Job, dpi, head int, sideways bool) *bitmap {
	b := threshold(job.Image, max(1, mmToPx(job.WidthMm, dpi)), max(1, mmToPx(job.HeightMm, dpi)))
	b = b.turn(((job.Rotate % 360) + 360) % 360)
	if dx, dy := mmToPx(job.OffsetXMm, dpi), mmToPx(job.OffsetYMm, dpi); dx != 0 || dy != 0 {
		b = b.remap(b.w, b.h, func(x, y int) (int, int) { return x - dx, y - dy })
	}
	// A label drawn upright already fits the narrow head of a sideways printer.
	upright := head > 0 && b.w <= head && b.h > head
	if sideways && !upright {
		b = b.turn(90)
	}
	cols := (b.w + 7) / 8 * 8
	if head > 0 {
		cols = head / 8 * 8
	}
	if cols != b.w {
		left := (cols - b.w) / 2
		if cols < b.w {
			left = -(b.w - cols) / 2
		}
		b = b.remap(cols, b.h, func(x, y int) (int, int) { return x - left, y })
	}
	return b
}

// checkEvery is the number of rows after which old printers want a check.
const checkEvery = 200

// run is a group of equal rows. data is nil for empty rows.
type run struct {
	y, count int
	data     []byte
	black    int
	check    bool // a check is due after this run
}

func (b *bitmap) runs() []run {
	var out []run
	for y := 0; y < b.h; y++ {
		row, black := b.row(y), 0
		for _, v := range row {
			black += bits.OnesCount8(v)
		}
		if black == 0 {
			row = nil
		}
		if n := len(out); n > 0 && !out[n-1].check && string(out[n-1].data) == string(row) {
			out[n-1].count++
		} else {
			out = append(out, run{y: y, count: 1, data: row, black: black})
		}
		if y%checkEvery == checkEvery-1 {
			out[len(out)-1].check = true
		}
	}
	return out
}

// packet encodes the run for a print head of the given width.
func (r run) packet(head int, total bool) Packet {
	hi, lo := be16(r.y)
	if r.data == nil {
		return pkt(cmdRowEmpty, hi, lo, byte(r.count))
	}
	c := countBytes(r.data, r.black, head, total)
	out := []byte{hi, lo, c[0], c[1], c[2], byte(r.count)}
	if r.black > 6 {
		return Packet{Cmd: cmdRowBitmap, Data: append(out, r.data...)}
	}
	for i, v := range r.data {
		for bit := 0; bit < 8; bit++ {
			if v&(0x80>>bit) != 0 {
				h, l := be16(i*8 + bit)
				out = append(out, h, l)
			}
		}
	}
	return Packet{Cmd: cmdRowIndexed, Data: out}
}

// countBytes describes how many black dots a row has: one count for each third
// of the print head, or the total when asked for or when the row is too wide.
func countBytes(data []byte, black, head int, total bool) [3]byte {
	third := head / 8 / 3
	if total || third == 0 || len(data) > third*3 {
		hi, lo := be16(black)
		return [3]byte{0, lo, hi}
	}
	var n [3]int
	for i, v := range data {
		n[i/third] += bits.OnesCount8(v)
	}
	return [3]byte{byte(n[0]), byte(n[1]), byte(n[2])}
}
