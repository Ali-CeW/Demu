package sysprint

import (
	"errors"
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	gdi32           = windows.NewLazySystemDLL("gdi32.dll")
	pCreateDC       = gdi32.NewProc("CreateDCW")
	pCreateIC       = gdi32.NewProc("CreateICW")
	pDeleteDC       = gdi32.NewProc("DeleteDC")
	pGetDeviceCaps  = gdi32.NewProc("GetDeviceCaps")
	pStartDoc       = gdi32.NewProc("StartDocW")
	pEndDoc         = gdi32.NewProc("EndDoc")
	pAbortDoc       = gdi32.NewProc("AbortDoc")
	pStartPage      = gdi32.NewProc("StartPage")
	pEndPage        = gdi32.NewProc("EndPage")
	pStretchDIBits  = gdi32.NewProc("StretchDIBits")
	pSetStretchMode = gdi32.NewProc("SetStretchBltMode")
	pSetBrushOrg    = gdi32.NewProc("SetBrushOrgEx")
)

const docName = "Label"

// devMode is DEVMODEW for printers. The driver keeps private data behind it.
type devMode struct {
	deviceName                                                                [32]uint16
	specVersion, driverVersion, size, driverExtra                             uint16
	fields                                                                    uint32
	orientation, paperSize, paperLength, paperWidth, scale                    int16
	copies, defaultSource, printQuality, color, duplex, yResolution, ttOption int16
	collate                                                                   int16
	formName                                                                  [32]uint16
	logPixels                                                                 uint16
	rest                                                                      [13]uint32
}

const (
	dmOrientation = 0x1
	dmPaperSize   = 0x2
	dmPaperLength = 0x4
	dmPaperWidth  = 0x8
	dmScale       = 0x10
	dmCopies      = 0x100
	dmDuplex      = 0x1000
	dmFormName    = 0x10000
	dmOutBuffer   = 2
	dmInBuffer    = 8

	dcPapers     = 2
	dcPaperSize  = 3
	dcMaxExtent  = 5
	dcPaperNames = 16
)

func documentProperties(h windows.Handle, name *uint16, out, in []byte, mode uintptr) int32 {
	var po, pi unsafe.Pointer
	if out != nil {
		po = unsafe.Pointer(&out[0])
	}
	if in != nil {
		pi = unsafe.Pointer(&in[0])
	}
	r, _, _ := pDocumentProperties.Call(0, uintptr(h), uintptr(unsafe.Pointer(name)), uintptr(po), uintptr(pi), mode)
	return int32(r)
}

// driverSettings returns the user's settings for a printer.
func driverSettings(h windows.Handle, name *uint16) ([]byte, error) {
	size := documentProperties(h, name, nil, nil, 0)
	if size < int32(unsafe.Offsetof(devMode{}.logPixels)) || size > 1<<20 {
		return nil, errors.New("The printer settings could not be read")
	}
	buf := aligned(max(int(size), int(unsafe.Sizeof(devMode{}))))
	if documentProperties(h, name, buf, nil, dmOutBuffer) != 1 {
		return nil, errors.New("The printer settings could not be read")
	}
	return buf, nil
}

// applyChoice writes paper and orientation into a copy of the settings and
// lets the driver check them.
func applyChoice(h windows.Handle, name *uint16, settings []byte, c choice) ([]byte, bool) {
	in := aligned(len(settings))
	copy(in, settings)
	setChoice((*devMode)(unsafe.Pointer(&in[0])), c)
	out := aligned(len(settings))
	if documentProperties(h, name, out, in, dmInBuffer|dmOutBuffer) != 1 {
		return nil, false
	}
	return out, true
}

func setChoice(d *devMode, c choice) {
	d.fields &^= dmFormName | dmPaperLength | dmPaperWidth
	d.formName = [32]uint16{}
	d.fields |= dmOrientation | dmPaperSize | dmCopies
	d.orientation = 1
	if c.landscape {
		d.orientation = 2
	}
	d.paperSize, d.copies = c.id, 1
	d.paperWidth, d.paperLength = 0, 0
	if c.id == paperUser {
		d.fields |= dmPaperLength | dmPaperWidth
		d.paperWidth, d.paperLength = int16(min(roundInt(c.w*10), 32767)), int16(min(roundInt(c.h*10), 32767))
	}
	if d.fields&dmScale != 0 {
		d.scale = 100
	}
	if d.fields&dmDuplex != 0 {
		d.duplex = 1
	}
}

func deviceCapability(name, port *uint16, what uintptr, out unsafe.Pointer) int32 {
	r, _, _ := pDeviceCapabilities.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(port)), what, uintptr(out), 0)
	return int32(r)
}

// listPapers asks the driver for its paper sizes and largest custom size.
func listPapers(name, port *uint16) (papers []paper, maxW, maxH float64) {
	if v := deviceCapability(name, port, dcMaxExtent, nil); v != -1 && v != 0 {
		maxW, maxH = float64(uint16(v))/10, float64(uint16(uint32(v)>>16))/10
	}
	n := int(deviceCapability(name, port, dcPapers, nil))
	if n <= 0 || n > 10000 {
		return nil, maxW, maxH
	}
	// Room to spare, in case a form is added between the calls.
	room := n + 64
	ids := make([]uint16, room)
	sizes := make([]struct{ x, y int32 }, room)
	names := make([][64]uint16, room)
	n = min(n, int(deviceCapability(name, port, dcPapers, unsafe.Pointer(&ids[0]))))
	n = min(n, int(deviceCapability(name, port, dcPaperSize, unsafe.Pointer(&sizes[0]))))
	named := int(deviceCapability(name, port, dcPaperNames, unsafe.Pointer(&names[0])))
	for i := range max(n, 0) {
		p := paper{id: int16(ids[i]), w: float64(sizes[i].x) / 10, h: float64(sizes[i].y) / 10}
		if i < named {
			p.name = windows.UTF16ToString(names[i][:])
		}
		papers = append(papers, p)
	}
	return papers, maxW, maxH
}

// openDC opens a printer for drawing, or only for questions. Neither prints.
func openDC(name *uint16, settings []byte, infoOnly bool) (uintptr, error) {
	proc := pCreateDC
	if infoOnly {
		proc = pCreateIC
	}
	hdc, _, _ := proc.Call(uintptr(unsafe.Pointer(wide("WINSPOOL"))), uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&settings[0])))
	if hdc == 0 {
		return 0, errors.New("The printer could not be opened")
	}
	return hdc, nil
}

func readSurface(hdc uintptr) surface {
	caps := func(i uintptr) int {
		r, _, _ := pGetDeviceCaps.Call(hdc, i)
		return int(int32(r))
	}
	s := surface{
		printW: caps(8), printH: caps(10), dpiX: caps(88), dpiY: caps(90),
		physW: caps(110), physH: caps(111), offX: caps(112), offY: caps(113),
		mono: caps(12)*caps(14) == 1,
	}
	if s.physW <= 0 || s.physH <= 0 { // not a printer, or a driver that does not tell
		s.physW, s.physH = s.printW, s.printH
	}
	return s
}

type bitmapInfo struct {
	size                        uint32
	width, height               int32
	planes, bitCount            uint16
	compression, sizeImage      uint32
	xPerMeter, yPerMeter        int32
	colorsUsed, colorsImportant uint32
	palette                     [2]uint32
}

func stretch(hdc uintptr, dst image.Rectangle, w, h, bitCount int, bits []byte) error {
	bi := bitmapInfo{
		size: 40, width: int32(w), height: int32(h), planes: 1, bitCount: uint16(bitCount),
		sizeImage: uint32(len(bits)), palette: [2]uint32{0xFFFFFF, 0},
	}
	if bitCount == 1 {
		bi.colorsUsed = 2
	}
	const srcCopy = 0x00CC0020
	r, _, _ := pStretchDIBits.Call(hdc, uintptr(dst.Min.X), uintptr(dst.Min.Y), uintptr(dst.Dx()), uintptr(dst.Dy()),
		0, 0, uintptr(w), uintptr(h), uintptr(unsafe.Pointer(&bits[0])), uintptr(unsafe.Pointer(&bi)), 0, srcCopy)
	if n := int32(r); n == 0 || n == -1 {
		return errors.New("The label could not be drawn")
	}
	return nil
}

// drawLabel paints the label. Monochrome output is scaled here to the exact
// device pixels, so the driver has nothing left to blur or dither.
func drawLabel(hdc uintptr, s surface, pg page, crisp bool) error {
	dst := s.labelRect(pg.wMm, pg.hMm, pg.offXMm, pg.offYMm)
	clip := dst.Intersect(image.Rect(0, 0, s.printW, s.printH))
	if clip.Empty() {
		return errors.New("The label lies outside the printable area")
	}
	if crisp {
		if int64(clip.Dx())*int64(clip.Dy()) > maxTargetPx*4 {
			return errors.New("The label image is too large")
		}
		pSetStretchMode.Call(hdc, 3) // COLORONCOLOR
		bm := scaleMono(pg.img, dst.Sub(clip.Min), clip.Dx(), clip.Dy())
		stride := (bm.w + 31) / 32 * 4
		bits := make([]byte, stride*bm.h)
		for y := range bm.h { // bottom up, which every driver understands
			copy(bits[(bm.h-1-y)*stride:], bm.rows(y, y+1))
		}
		return stretch(hdc, clip, bm.w, bm.h, 1, bits)
	}
	w, h := pg.img.Rect.Dx(), pg.img.Rect.Dy()
	mode := uintptr(3)
	if w > dst.Dx() || h > dst.Dy() {
		mode = 4 // HALFTONE averages when shrinking
	}
	pSetStretchMode.Call(hdc, mode)
	pSetBrushOrg.Call(hdc, 0, 0, 0)
	stride := (w*3 + 3) / 4 * 4
	bits := make([]byte, stride*h)
	for y := range h {
		src, out := pg.img.Pix[y*pg.img.Stride:], bits[(h-1-y)*stride:]
		for x := range w {
			out[x*3], out[x*3+1], out[x*3+2] = src[x*4+2], src[x*4+1], src[x*4]
		}
	}
	return stretch(hdc, dst, w, h, 24, bits)
}

// isGray tells whether the image has no colour at all.
func isGray(img *image.RGBA) bool {
	for i := 0; i+3 < len(img.Pix); i += 4 {
		if img.Pix[i] != img.Pix[i+1] || img.Pix[i] != img.Pix[i+2] {
			return false
		}
	}
	return true
}
