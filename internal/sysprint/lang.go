package sysprint

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
)

const (
	langAuto   = "auto"
	langZPL    = "zpl"
	langTSPL   = "tspl"
	langEPL    = "epl"
	langESCPOS = "escpos"
	langCPCL   = "cpcl"
)

// bandBytes limits one graphics command. A cancelled job has to complete the
// command it is in, so this also bounds what is sent after a cancel.
const bandBytes = 2048

// chunk is a piece of a job. fill is the byte that completes a graphics block
// harmlessly when the job is cancelled inside it, or -1 for plain commands.
type chunk struct {
	data     []byte
	fill     int
	pageDone int // pages complete once this chunk is sent, 0 for none
}

// payload is a complete job in a printer language.
type payload struct {
	chunks []chunk
	abort  []byte // makes the printer forget a job that was cut off
}

func (p *payload) text(format string, args ...any) {
	p.chunks = append(p.chunks, chunk{data: fmt.Appendf(nil, format, args...), fill: -1})
}

func (p *payload) block(data []byte, fill byte) {
	p.chunks = append(p.chunks, chunk{data: data, fill: int(fill)})
}

func (p *payload) bytes() []byte {
	var out []byte
	for _, c := range p.chunks {
		out = append(out, c.data...)
	}
	return out
}

// encode builds the job for one language.
func encode(lang string, pg page, dpi int) (*payload, error) {
	bm, err := labelBitmap(pg, dpi)
	if err != nil {
		return nil, err
	}
	p := &payload{}
	switch lang {
	case langZPL:
		encodeZPL(p, bm, pg)
	case langTSPL:
		encodeTSPL(p, bm, pg)
	case langEPL:
		encodeEPL(p, bm, pg, dpi)
	case langESCPOS:
		encodeESCPOS(p, bm, pg, dpi)
	case langCPCL:
		encodeCPCL(p, bm, pg)
	default:
		return nil, errors.New("Unknown printer language")
	}
	return p, nil
}

// bands calls fn for every strip of rows that is at most limit bytes big.
func bands(bm *bitmap, limit int, skipBlank bool, fn func(y, rows int, data []byte)) {
	step := max(limit/bm.stride, 1)
	for y := 0; y < bm.h; y += step {
		n := min(step, bm.h-y)
		data := bm.rows(y, y+n)
		if skipBlank && len(bytes.Trim(data, "\x00")) == 0 {
			continue
		}
		fn(y, n, data)
	}
}

// inverted returns the data with 0 as black, as TSPL and EPL want it.
func inverted(data []byte) []byte {
	out := make([]byte, len(data))
	for i, b := range data {
		out[i] = ^b
	}
	return out
}

func encodeZPL(p *payload, bm *bitmap, pg page) {
	media := "^MNY"
	switch pg.labelType {
	case labelMark:
		media = "^MNM"
	case labelEndless:
		media = "^MNN"
	}
	// ^MD is relative to the darkness set on the printer, 3 keeps it as it is.
	p.text("^XA%s^PW%d^LL%d^LH0,0^LS0^LT0^PON^PMN^LRN^MD%d\r\n", media, bm.w, bm.h, (pg.density-3)*5)
	// Older firmware takes at most 99999 bytes in one graphic field.
	bands(bm, 64*1024, true, func(y, rows int, data []byte) {
		p.text("^FO0,%d^GFA,%d,%d,%d,", y, len(data), len(data), bm.stride)
		p.text("%s", zplCompress(data, bm.stride))
		p.text("^FS\r\n")
	})
	p.text("^PQ%d,0,1,Y^XZ\r\n", pg.copies)
	p.chunks[len(p.chunks)-1].pageDone = pg.copies
	p.abort = []byte("~JX") // drops only the format being received
}

// zplCompress writes hex with the ZPL run length scheme: G-Y repeat 1-19
// times, g-z 20-400 times, a comma fills the line with zeros, a colon repeats
// the previous line.
func zplCompress(data []byte, stride int) []byte {
	var out, prev []byte
	line := make([]byte, stride*2)
	for i := 0; i < len(data); i += stride {
		row := data[i : i+stride]
		if prev != nil && bytes.Equal(prev, row) {
			out = append(out, ':')
			continue
		}
		prev = row
		hex.Encode(line, row)
		line = bytes.ToUpper(line)
		body := bytes.TrimRight(line, "0")
		for j := 0; j < len(body); {
			n := 1
			for j+n < len(body) && body[j+n] == body[j] {
				n++
			}
			for left := n; left > 0; {
				if left < 3 {
					out = append(out, body[j:j+left]...)
					break
				}
				c := min(left, 419)
				if c >= 20 {
					out = append(out, byte('g'+c/20-1))
				}
				if c%20 > 0 {
					out = append(out, byte('G'+c%20-1))
				}
				out = append(out, body[j])
				left -= c
			}
			j += n
		}
		if len(body) < len(line) {
			out = append(out, ',')
		}
	}
	return out
}

func mm(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func encodeTSPL(p *payload, bm *bitmap, pg page) {
	gap := "GAP 2 mm,0 mm"
	switch pg.labelType {
	case labelMark:
		gap = "BLINE 3 mm,0 mm"
	case labelEndless:
		gap = "GAP 0 mm,0 mm"
	}
	p.text("\r\nSIZE %s mm,%s mm\r\n%s\r\nDIRECTION 0,0\r\nREFERENCE 0,0\r\nDENSITY %d\r\nCLS\r\n",
		mm(float64(roundInt(pg.wMm*100))/100), mm(float64(roundInt(pg.hMm*100))/100), gap, 2+2*pg.density)
	bands(bm, bandBytes, true, func(y, rows int, data []byte) {
		p.text("BITMAP 0,%d,%d,%d,0,", y, bm.stride, rows)
		p.block(inverted(data), 0xFF)
		p.text("\r\n")
	})
	p.text("PRINT 1,%d\r\n", pg.copies)
	p.chunks[len(p.chunks)-1].pageDone = pg.copies
	p.abort = []byte("\r\nCLS\r\n")
}

func encodeEPL(p *payload, bm *bitmap, pg page, dpi int) {
	feed := strconv.Itoa(roundInt(3 * dotsPerMm(dpi)))
	switch pg.labelType {
	case labelMark:
		feed = "B" + feed
	case labelEndless:
		feed = "0"
	}
	p.text("\nN\nq%d\nQ%d,%s\nR0,0\nD%d\nZT\n", bm.stride*8, bm.h, feed, []int{4, 6, 8, 11, 14}[pg.density-1])
	bands(bm, bandBytes, true, func(y, rows int, data []byte) {
		p.text("GW0,%d,%d,%d,", y, bm.stride, rows)
		p.block(inverted(data), 0xFF)
		p.text("\n")
	})
	p.text("P%d\n", pg.copies)
	p.chunks[len(p.chunks)-1].pageDone = pg.copies
	p.abort = []byte("\nN\n")
}

func encodeESCPOS(p *payload, bm *bitmap, pg page, dpi int) {
	for i := range pg.copies {
		p.text("\x1b@")
		if pg.density != 3 {
			// Not every printer knows this command, so the default sends nothing.
			level := []byte{0xFC, 0xFE, 0, 2, 4}[pg.density-1]
			p.chunks = append(p.chunks, chunk{data: []byte{0x1d, '(', 'K', 2, 0, '1', level}, fill: -1})
		}
		bands(bm, bandBytes, false, func(y, rows int, data []byte) {
			p.chunks = append(p.chunks, chunk{data: []byte{0x1d, 'v', '0', 0,
				byte(bm.stride), byte(bm.stride >> 8), byte(rows), byte(rows >> 8)}, fill: -1})
			p.block(data, 0)
		})
		if pg.labelType == labelEndless {
			p.text("\x1dV\x42\x00") // feed to the cutter and cut, where there is one
		} else {
			p.text("\x1d\x0c") // feed to the next label
		}
		p.chunks[len(p.chunks)-1].pageDone = i + 1
	}
	p.abort = []byte("\x1b@")
}

func encodeCPCL(p *payload, bm *bitmap, pg page) {
	sense := "GAP-SENSE"
	switch pg.labelType {
	case labelMark:
		sense = "BAR-SENSE"
	case labelEndless:
		sense = "JOURNAL"
	}
	p.text("! 0 200 200 %d %d\r\nPAGE-WIDTH %d\r\n%s\r\nTONE %d\r\n", bm.h, pg.copies, bm.w, sense, (pg.density-3)*40)
	bands(bm, bandBytes, true, func(y, rows int, data []byte) {
		p.text("EG %d %d 0 %d ", bm.stride, rows, y)
		p.block(bytes.ToUpper(hex.AppendEncode(nil, data)), '0')
		p.text("\r\n")
	})
	p.text("FORM\r\nPRINT\r\n")
	p.chunks[len(p.chunks)-1].pageDone = pg.copies
	p.abort = []byte("\r\nABORT\r\n")
}
