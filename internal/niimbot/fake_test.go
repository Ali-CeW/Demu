package niimbot

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"math/bits"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"olfe.tr/disksentinel-pro/internal/printers"
)

var fast = timing{answer: 60 * time.Millisecond, page: 200 * time.Millisecond, poll: time.Millisecond, stall: 300 * time.Millisecond}

// fake is a printer at the other end of a pipe. It answers like the real ones
// do, decodes the rows it receives and notes everything that is wrong.
type fake struct {
	modelID   int
	hello     string // data of the connect answer
	status    string // data of the status answer, "" = not supported
	info      string // data of the heartbeat 3 answer, "" = not supported
	paper     string // data of the paper answer, "" = not supported
	head      int
	total     bool // counts black dots in total
	deaf      bool // ignores the packet after print start and print end
	checks    bool // wants a check every 200 rows
	lateEnd   int  // refuses print end this many times
	announces bool // sends page numbers by itself

	mu       sync.Mutex
	silent   bool
	lidOpen  bool
	noPaper  bool
	failRow  int  // reports "no paper" at this row, 0 = never
	stuck    bool // never finishes a page
	problems []string
	order    []byte // commands in the order received, without rows
	pages    []*bitmap
	density  byte
	label    byte
	cols     int
	nextRow  int
	page     *bitmap
	copies   int
	done     int
	skip     bool
	cancels  int
}

func (f *fake) bad(format string, a ...any) {
	f.problems = append(f.problems, fmt.Sprintf(format, a...))
}

func (f *fake) open(context.Context, string) (io.ReadWriteCloser, error) {
	here, there := net.Pipe()
	go f.serve(there)
	return here, nil
}

func (f *fake) serve(c net.Conn) {
	defer c.Close()
	var dec decoder
	buf := make([]byte, 37) // small, so packets arrive split
	for {
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		for _, p := range dec.feed(buf[:n], time.Now()) {
			for _, r := range f.handle(p) {
				// Noise around and a split inside each answer.
				raw := append([]byte{0x00, 0x55}, r.Bytes()...)
				if _, err := c.Write(raw[:5]); err != nil {
					return
				}
				if _, err := c.Write(raw[5:]); err != nil {
					return
				}
			}
		}
	}
}

func unhex(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

func (f *fake) handle(p Packet) []Packet {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.silent {
		return nil
	}
	isRow := p.Cmd == cmdRowBitmap || p.Cmd == cmdRowEmpty || p.Cmd == cmdRowIndexed
	if f.skip {
		f.skip = false
		if isRow || p.Cmd == cmdSetPageSize || p.Cmd == cmdPageStart {
			f.bad("packet %02x got lost after start or end", p.Cmd)
		}
		return nil
	}
	if !isRow && p.Cmd != cmdPrintStatus && p.Cmd != cmdHeartbeat {
		f.order = append(f.order, p.Cmd)
	}
	ok := func(d ...byte) []Packet {
		if len(d) == 0 {
			d = []byte{1}
		}
		return []Packet{{Cmd: p.answers()[0], Data: d}}
	}
	optional := func(s string) []Packet {
		if s == "" {
			return []Packet{pkt(rspNotSupported, 1)}
		}
		return ok(unhex(s)...)
	}
	flag := func(b bool) byte {
		if b {
			return 1
		}
		return 0
	}
	switch p.Cmd {
	case cmdConnect:
		return ok(unhex(f.hello)...)
	case cmdStatusData:
		return optional(f.status)
	case cmdPaperInfo:
		return optional(f.paper)
	case cmdPrinterInfo:
		switch p.Data[0] {
		case infoModel:
			h, l := be16(f.modelID)
			return ok(h, l)
		case infoSerial:
			return ok([]byte("G123456789")...)
		case infoBattery:
			return ok(3)
		case infoFirmware:
			return ok(5, 34)
		}
		return []Packet{pkt(rspNotSupported, 1)}
	case cmdHeartbeat:
		switch p.Data[0] {
		case 3:
			return optional(f.info)
		case 4:
			return []Packet{pkt(0xd9, 0x1d, 0xc7, 2, 0x4d, flag(f.lidOpen), flag(f.noPaper), 1, 0, 0)}
		}
		if f.modelID == 2304 {
			return []Packet{{Cmd: 0xdd, Data: unhex("0fd700640064324d0103")}}
		}
		return []Packet{pkt(0xdd, 0, 0, 0, 0, 0, 0, 0, 0, 0, flag(f.lidOpen), 4, flag(f.noPaper), 1)}
	case cmdSetDensity:
		f.density = p.Data[0]
		return ok()
	case cmdSetLabelType:
		f.label = p.Data[0]
		return ok()
	case cmdPrintStart:
		f.copies, f.done, f.page = 1, 0, nil
		if len(p.Data) >= 2 {
			f.copies = u16(p.Data)
		}
		f.skip = f.deaf
		return ok()
	case cmdQuantity:
		f.copies = u16(p.Data)
		return ok()
	case cmdPageStart, cmdPrintClear:
		return ok()
	case cmdSetPageSize:
		f.cols = f.head
		if len(p.Data) >= 4 {
			f.cols = u16(p.Data[2:])
		}
		if f.cols != f.head {
			f.bad("page is %d columns wide, the head has %d", f.cols, f.head)
		}
		if len(p.Data) >= 6 && u16(p.Data[4:]) != f.copies {
			f.bad("page size has %d copies, start had %d", u16(p.Data[4:]), f.copies)
		}
		f.page, f.nextRow = newBitmap(f.cols, u16(p.Data)), 0
		return ok()
	case cmdRowBitmap, cmdRowEmpty, cmdRowIndexed:
		return f.row(p)
	case cmdCheckLine:
		if !f.checks {
			f.bad("unexpected check line")
			return []Packet{pkt(rspNotSupported, 1)}
		}
		if got := u16(p.Data); got%200 != 199 || got != f.nextRow-1 {
			f.bad("check line %d after row %d", got, f.nextRow-1)
		}
		return ok()
	case cmdPageEnd:
		if f.page == nil {
			f.bad("page end without a page")
			return ok(0)
		}
		if f.nextRow != f.page.h {
			f.bad("got %d of %d rows", f.nextRow, f.page.h)
		}
		f.pages, f.page = append(f.pages, f.page), nil
		if f.announces {
			var out []Packet
			for i := 1; i <= f.copies; i++ {
				out = append(out, pkt(rspPageIndex, 0, byte(i)))
			}
			return append(ok(), out...)
		}
		return ok()
	case cmdPrintStatus:
		if f.done < f.copies && !f.stuck {
			f.done++
		}
		h, l := be16(f.done)
		return ok(h, l, 100, 100, 0, 0, 0, 0, 0, 0)
	case cmdPrintEnd:
		if f.lateEnd > 0 {
			f.lateEnd--
			return ok(0)
		}
		f.skip = f.deaf
		return ok(1)
	case cmdCancelPrint:
		f.cancels++
		return ok()
	}
	return []Packet{pkt(rspNotSupported, 1)}
}

// row decodes one row packet into the page.
func (f *fake) row(p Packet) []Packet {
	if f.page == nil {
		f.bad("row without a page")
		return nil
	}
	y := u16(p.Data)
	if y != f.nextRow {
		f.bad("row %d came instead of row %d", y, f.nextRow)
	}
	line := make([]byte, f.page.stride)
	count := int(p.Data[len(p.Data)-1])
	if p.Cmd != cmdRowEmpty {
		count = int(p.Data[5])
		if p.Cmd == cmdRowBitmap {
			if len(p.Data)-6 != f.page.stride {
				f.bad("row %d has %d bytes", y, len(p.Data)-6)
			}
			copy(line, p.Data[6:])
		} else {
			for d := p.Data[6:]; len(d) > 0; d = d[2:] {
				x := u16(d)
				line[x/8] |= 0x80 >> (x % 8)
			}
		}
		var want [3]byte
		sum := 0
		for i, v := range line {
			n := bits.OnesCount8(v)
			sum += n
			if !f.total {
				want[i/(f.head/24)] += byte(n)
			}
		}
		if f.total {
			want = [3]byte{0, byte(sum), byte(sum >> 8)}
		}
		if !bytes.Equal(want[:], p.Data[2:5]) {
			f.bad("row %d has counts %v, want %v", y, p.Data[2:5], want)
		}
		if (sum <= 6) != (p.Cmd == cmdRowIndexed) {
			f.bad("row %d with %d dots has the wrong form", y, sum)
		}
	}
	for i := 0; i < count; i++ {
		if y+i >= f.page.h {
			f.bad("row %d is below the page", y+i)
			break
		}
		copy(f.page.row(y+i), line)
	}
	f.nextRow = y + count
	if f.failRow > 0 && f.nextRow > f.failRow {
		f.failRow = 0
		return []Packet{pkt(rspPrintError, 2)}
	}
	return nil
}

// Answers taken from real printers.
func b21pro() *fake {
	return &fake{modelID: 785, hello: "03", status: "303007d0006400 00000f01030203f500", info: "0301030d024003020100",
		paper: "0046030B01003C029401D8019000 0000 0000", head: 576, deaf: true}
}
func b1() *fake {
	return &fake{modelID: 4096, hello: "03", status: "303007d00064000000000002 04000000", info: "050a0516018002020100", head: 384}
}
func d110() *fake { return &fake{modelID: 2304, hello: "02", head: 96} }
func b21() *fake {
	return &fake{modelID: 768, hello: "01", head: 384, total: true, checks: true, lateEnd: 3}
}
func d11() *fake { return &fake{modelID: 512, hello: "01", head: 96, announces: true, lateEnd: 1} }
func h1s() *fake { return &fake{modelID: 4352, hello: "02", info: "050a0516006002020100", head: 96} }

func testBackend(t *testing.T, f *fake) *Backend {
	t.Helper()
	scan := func(context.Context) ([]printers.Device, error) {
		return []printers.Device{{ID: "ble:AA", Name: "B21_Pro-H123456789", Kind: printers.KindBLE, Likely: true}}, nil
	}
	b := newBackend(f.open, scan, fast)
	t.Cleanup(func() { b.Disconnect("ble:AA"); b.Disconnect("ble:BB") })
	return b
}

func (f *fake) check(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.problems {
		t.Error(p)
	}
}

func (f *fake) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fake) saw(cmd byte) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.order, cmd)
}
