package sysprint

import (
	"image"
	"math"
	"slices"
)

const paperUser = 256 // DMPAPER_USER

// paper is a size the driver offers, portrait as the driver sees it.
type paper struct {
	id   int16
	name string
	w, h float64 // mm
}

// choice is one way to put a label on paper. w and h are the paper before
// the driver turns it for landscape.
type choice struct {
	id        int16
	w, h      float64
	landscape bool
	exact     bool // the page must come out in this size, else try the next
}

func near(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

// paperChoices orders the ways to print a w x h label: a listed size, then a
// custom size, then the nearest bigger one. standard is the paper currently
// set in the driver, maxW and maxH the custom limits, 0 when unknown.
func paperChoices(papers []paper, standard paper, w, h, maxW, maxH float64, labelPrinter bool) []choice {
	var out []choice
	const same = 0.6 // mm, sizes in inches are rounded
	best, bestOff := choice{}, math.Inf(1)
	for _, p := range papers {
		if p.id == paperUser || p.w <= 0 || p.h <= 0 {
			continue
		}
		if off := math.Abs(p.w-w) + math.Abs(p.h-h); near(p.w, w, same) && near(p.h, h, same) && off < bestOff {
			best, bestOff = choice{id: p.id, w: p.w, h: p.h}, off
		}
		// The small penalty prefers the unturned paper for square labels.
		if off := math.Abs(p.w-h) + math.Abs(p.h-w) + 0.1; near(p.w, h, same) && near(p.h, w, same) && off < bestOff {
			best, bestOff = choice{id: p.id, w: p.w, h: p.h, landscape: true}, off
		}
	}
	if !math.IsInf(bestOff, 1) {
		out = append(out, best)
	}
	fits := func(w, h float64) bool { return (maxW <= 0 || w <= maxW+same) && (maxH <= 0 || h <= maxH+same) }
	if fits(w, h) {
		out = append(out, choice{id: paperUser, w: w, h: h, exact: true})
	}
	if fits(h, w) {
		out = append(out, choice{id: paperUser, w: h, h: w, landscape: true, exact: true})
	}

	slack := same
	holds := func(p paper, w, h float64) bool { return p.w+slack >= w && p.h+slack >= h }
	add := func(p paper) bool {
		switch {
		case holds(p, w, h):
			out = append(out, choice{id: p.id, w: p.w, h: p.h})
		case holds(p, h, w):
			out = append(out, choice{id: p.id, w: p.w, h: p.h, landscape: true})
		default:
			return false
		}
		return true
	}
	if !labelPrinter && standard.w > 0 && add(standard) {
		return out // an office printer keeps the paper that is in it
	}
	sorted := slices.Clone(papers)
	slices.SortStableFunc(sorted, func(a, b paper) int {
		if d := a.w*a.h - b.w*b.h; d != 0 {
			return int(math.Copysign(1, d))
		}
		return 0
	})
	// Paper that is a little too small comes last: the edge of a label is
	// rarely printed.
	for _, slack = range []float64{same, 3} {
		for _, p := range sorted {
			if p.id != paperUser && p.w > 0 && p.h > 0 && add(p) {
				return out
			}
		}
	}
	return out
}

// surface is what the device context reports, in device pixels.
type surface struct {
	dpiX, dpiY     int
	physW, physH   int // whole sheet
	offX, offY     int // where printing can start
	printW, printH int // printable area
	mono           bool
}

func (s surface) valid() bool {
	return s.dpiX > 0 && s.dpiY > 0 && s.printW > 0 && s.printH > 0
}

func (s surface) sizeMm() (w, h float64) {
	return float64(s.physW) * mmPerInch / float64(s.dpiX), float64(s.physH) * mmPerInch / float64(s.dpiY)
}

// labelRect places a label at the corner of the sheet in exact size. The
// origin of the device is the corner of the printable area.
func (s surface) labelRect(wMm, hMm, offXMm, offYMm float64) image.Rectangle {
	px := func(mm float64, dpi int) int { return roundInt(mm * float64(dpi) / mmPerInch) }
	x, y := px(offXMm, s.dpiX)-s.offX, px(offYMm, s.dpiY)-s.offY
	return image.Rect(x, y, x+max(px(wMm, s.dpiX), 1), y+max(px(hMm, s.dpiY), 1))
}
