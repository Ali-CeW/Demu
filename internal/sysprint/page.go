// Package sysprint prints labels on printers other than NIIMBOT: every printer
// installed in Windows (System) and printers that are driven directly in their
// own command language (Raw).
package sysprint

import (
	"errors"
	"image"
	"image/draw"
	"math"

	"olfe.tr/disksentinel-pro/internal/printers"
)

const (
	maxLabelMm   = 2000
	maxOffsetMm  = 200
	maxCopies    = 999
	maxSourcePx  = 120_000_000
	maxTargetPx  = 400_000_000
	blackBelow   = 128 // luminance
	mmPerInch    = 25.4
	labelGap     = 1 // label types as in printers.Job
	labelMark    = 2
	labelEndless = 3
)

// page is one job after checking and turning: the image exactly covers
// wMm x hMm as it leaves the printer.
type page struct {
	img            *image.RGBA
	wMm, hMm       float64
	offXMm, offYMm float64
	copies         int
	density        int // 1..5
	labelType      int
}

func inRange(v, lo, hi float64) bool { return v >= lo && v <= hi } // false for NaN

func newPage(job printers.Job) (page, error) {
	if job.Image == nil || job.Image.Bounds().Empty() {
		return page{}, errors.New("The label image is empty")
	}
	b := job.Image.Bounds()
	if int64(b.Dx())*int64(b.Dy()) > maxSourcePx {
		return page{}, errors.New("The label image is too large")
	}
	if !inRange(job.WidthMm, 1, maxLabelMm) || !inRange(job.HeightMm, 1, maxLabelMm) {
		return page{}, errors.New("The label size is not valid")
	}
	if !inRange(job.OffsetXMm, -maxOffsetMm, maxOffsetMm) || !inRange(job.OffsetYMm, -maxOffsetMm, maxOffsetMm) {
		return page{}, errors.New("The print offset is not valid")
	}
	if job.Copies > maxCopies {
		return page{}, errors.New("Too many copies")
	}
	turns := 0
	switch job.Rotate {
	case 0, 90, 180, 270:
		turns = job.Rotate / 90
	default:
		return page{}, errors.New("The rotation must be 0, 90, 180 or 270 degrees")
	}
	p := page{
		img: turn(flatten(job.Image), turns),
		wMm: job.WidthMm, hMm: job.HeightMm,
		offXMm: job.OffsetXMm, offYMm: job.OffsetYMm,
		copies: max(job.Copies, 1), density: job.Density, labelType: job.LabelType,
	}
	if turns%2 == 1 {
		p.wMm, p.hMm = p.hMm, p.wMm
	}
	if p.density < 1 {
		p.density = 3
	}
	p.density = min(p.density, 5)
	return p, nil
}

// flatten puts the image on white paper.
func flatten(img image.Image) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Over)
	return out
}

// turn rotates clockwise by quarter turns.
func turn(src *image.RGBA, turns int) *image.RGBA {
	if turns == 0 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	ow, oh := w, h
	if turns%2 == 1 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := range oh {
		for x := range ow {
			var sx, sy int
			switch turns {
			case 1:
				sx, sy = y, h-1-x
			case 2:
				sx, sy = w-1-x, h-1-y
			case 3:
				sx, sy = w-1-y, x
			}
			copy(out.Pix[y*out.Stride+x*4:][:4], src.Pix[sy*src.Stride+sx*4:][:4])
		}
	}
	return out
}

// bitmap is a 1 bit image, most significant bit first, 1 is black.
type bitmap struct {
	w, h, stride int
	bits         []byte
}

func newBitmap(w, h int) *bitmap {
	stride := (w + 7) / 8
	return &bitmap{w: w, h: h, stride: stride, bits: make([]byte, stride*h)}
}

func (b *bitmap) black(x, y int) bool { return b.bits[y*b.stride+x/8]&(0x80>>(x&7)) != 0 }

func (b *bitmap) rows(from, to int) []byte { return b.bits[from*b.stride : to*b.stride] }

// scaleMono draws src into the rectangle dst of a w x h canvas. Nearest
// neighbour and a fixed threshold keep bars and text edges sharp.
func scaleMono(src *image.RGBA, dst image.Rectangle, w, h int) *bitmap {
	out := newBitmap(w, h)
	clip := dst.Intersect(image.Rect(0, 0, w, h))
	if clip.Empty() {
		return out
	}
	sw, sh := int64(src.Rect.Dx()), int64(src.Rect.Dy())
	dw, dh := int64(dst.Dx()), int64(dst.Dy())
	cols := make([]int, clip.Dx())
	for i := range cols {
		x := int64(clip.Min.X + i - dst.Min.X)
		cols[i] = int((2*x+1)*sw/(2*dw)) * 4
	}
	for y := clip.Min.Y; y < clip.Max.Y; y++ {
		sy := (2*int64(y-dst.Min.Y) + 1) * sh / (2 * dh)
		row := src.Pix[int(sy)*src.Stride:]
		line := out.bits[y*out.stride:]
		for i, c := range cols {
			lum := (299*int(row[c]) + 587*int(row[c+1]) + 114*int(row[c+2])) / 1000
			if lum < blackBelow {
				x := clip.Min.X + i
				line[x/8] |= 0x80 >> (x & 7)
			}
		}
	}
	return out
}

// dotsPerMm gives the real pitch of common print heads: 203 dpi heads have
// exactly 8 dots per mm.
func dotsPerMm(dpi int) float64 {
	if dpi == 203 {
		return 8
	}
	return float64(dpi) / mmPerInch
}

func roundInt(v float64) int { return int(math.Round(v)) }

// labelBitmap renders the page at the resolution of a raw printer.
func labelBitmap(p page, dpi int) (*bitmap, error) {
	k := dotsPerMm(dpi)
	w, h := max(roundInt(p.wMm*k), 1), max(roundInt(p.hMm*k), 1)
	if int64(w)*int64(h) > maxTargetPx {
		return nil, errors.New("The label size is not valid")
	}
	dst := image.Rect(0, 0, w, h).Add(image.Pt(roundInt(p.offXMm*k), roundInt(p.offYMm*k)))
	return scaleMono(p.img, dst, w, h), nil
}
