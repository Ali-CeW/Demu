package sysprint

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"olfe.tr/disksentinel-pro/internal/printers"
)

// System prints through the drivers installed in Windows.
type System struct {
	mu    sync.Mutex
	known map[string]printers.Info
}

var (
	_ printers.Backend  = (*System)(nil)
	_ printers.Informer = (*System)(nil)
)

// NewSystem returns the backend for installed printers.
func NewSystem() *System { return &System{known: map[string]printers.Info{}} }

func (s *System) Owns(id string) bool { return strings.HasPrefix(id, winPrefix) }

func (s *System) Info(id string) (printers.Info, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.known[id]
	return i, ok
}

func (s *System) Disconnect(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.known, id)
}

// Scan lists the installed printers, label printers first. A printer whose
// details do not arrive in time is listed by name only.
func (s *System) Scan(ctx context.Context) ([]printers.Device, error) {
	names, err := detached(ctx, queueNames)
	if err != nil {
		return nil, err
	}
	found := make([]queueInfo, len(names))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, n := range names {
		found[i] = queueInfo{name: n}
		wg.Go(func() {
			if q, err := readQueue(n); err == nil {
				mu.Lock()
				found[i] = q
				mu.Unlock()
			}
		})
	}
	all := make(chan struct{})
	go func() { wg.Wait(); close(all) }()
	select {
	case <-all:
	case <-ctx.Done():
	case <-time.After(4 * time.Second): // an unreachable print server
	}
	mu.Lock()
	defer mu.Unlock()
	return deviceList(found), nil
}

func deviceList(found []queueInfo) []printers.Device {
	out := make([]printers.Device, 0, len(found))
	rank := map[string]int{}
	for _, q := range found {
		d := printers.Device{
			ID: winPrefix + q.name, Name: q.name, Kind: printers.KindSystem, Model: q.driver,
			Likely: isLabelPrinter(q.name, q.driver, q.port),
		}
		switch {
		case d.Likely:
			rank[d.ID] = 0
		case isVirtual(q.name, q.driver, q.port):
			rank[d.ID] = 2
		default:
			rank[d.ID] = 1
		}
		out = append(out, d)
	}
	slices.SortStableFunc(out, func(a, b printers.Device) int {
		if d := rank[a.ID] - rank[b.ID]; d != 0 {
			return d
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// usable finds an installed printer that is not offline.
func usable(ctx context.Context, id string) (queueInfo, error) {
	name, ok := strings.CutPrefix(id, winPrefix)
	if !ok || name == "" || strings.ContainsRune(name, 0) {
		return queueInfo{}, errors.New("The printer address is not valid")
	}
	q, err := findQueue(ctx, name)
	if err == nil && q.offline() {
		err = errors.New("The printer is offline")
	}
	return q, err
}

// Connect reads what the driver tells. It does not start a print job.
func (s *System) Connect(ctx context.Context, id string) (printers.Info, error) {
	q, err := usable(ctx, id)
	if err != nil {
		return printers.Info{}, err
	}
	info, err := detached(ctx, func() (printers.Info, error) { return describe(q) })
	if err != nil {
		return printers.Info{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.known[id] = info
	return info, nil
}

func describe(q queueInfo) (printers.Info, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	info := printers.Info{Model: q.driver, PaperInserted: q.paper(), LidClosed: q.lid()}
	name := wide(q.name)
	h, err := openQueue(q.name)
	if err != nil {
		return info, err
	}
	defer closeQueue(h)
	settings, err := driverSettings(h, name)
	if err != nil {
		return info, err
	}
	ic, err := openDC(name, settings, true)
	if err != nil {
		return info, err
	}
	defer pDeleteDC.Call(ic)
	sf := readSurface(ic)
	if !sf.valid() {
		return info, errors.New("The printer settings could not be read")
	}
	info.DPI, info.PrintheadPx = sf.dpiX, sf.printW
	w, h2 := sf.sizeMm()
	info.LabelWidthMm, info.LabelHeightMm = round1(w), round1(h2)
	papers, _, _ := listPapers(name, wide(q.port))
	for _, p := range papers {
		if p.id != paperUser && p.w > 0 && p.h > 0 {
			info.PaperSizes = append(info.PaperSizes, printers.PaperSize{Name: p.name, WidthMm: p.w, HeightMm: p.h})
		}
	}
	return info, nil
}

func round1(v float64) float64 { return float64(roundInt(v*10)) / 10 }

// Print draws the label with the driver of the printer.
func (s *System) Print(ctx context.Context, id string, job printers.Job, progress func(page, total int)) error {
	pg, err := newPage(job)
	if err != nil {
		return err
	}
	q, err := usable(ctx, id)
	if err != nil {
		return err
	}
	if q.paper() != nil {
		return errors.New("The printer is out of paper or jammed")
	}
	// Nothing may be reported once Print has returned.
	var mu sync.Mutex
	over := false
	report := func(n, total int) {
		mu.Lock()
		defer mu.Unlock()
		if !over && progress != nil {
			progress(n, total)
		}
	}
	_, err = detached(ctx, func() (struct{}, error) { return struct{}{}, printPage(ctx, q, pg, report) })
	mu.Lock()
	over = true
	mu.Unlock()
	return err
}

func printPage(ctx context.Context, q queueInfo, pg page, progress func(page, total int)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	name := wide(q.name)
	h, err := openQueue(q.name)
	if err != nil {
		return err
	}
	defer closeQueue(h)
	settings, err := driverSettings(h, name)
	if err != nil {
		return err
	}
	label := isLabelPrinter(q.name, q.driver, q.port)
	hdc, sf, err := choosePaper(h, name, wide(q.port), settings, pg, label)
	if err != nil {
		return err
	}
	defer pDeleteDC.Call(hdc)
	crisp := sf.mono || (label && isGray(pg.img))
	return runDoc(ctx, &gdiDoc{hdc: hdc, draw: func() error { return drawLabel(hdc, sf, pg, crisp) }}, pg.copies, progress)
}

// choosePaper opens the printer with the best paper setting for the page.
func choosePaper(h windows.Handle, name, port *uint16, settings []byte, pg page, label bool) (uintptr, surface, error) {
	papers, maxW, maxH := listPapers(name, port)
	standard := currentPaper((*devMode)(unsafe.Pointer(&settings[0])), papers)
	for _, c := range paperChoices(papers, standard, pg.wMm, pg.hMm, maxW, maxH, label) {
		dm, ok := applyChoice(h, name, settings, c)
		if !ok {
			continue
		}
		hdc, err := openDC(name, dm, false)
		if err != nil {
			continue
		}
		sf := readSurface(hdc)
		w, hh := sf.sizeMm()
		const tolerance = 1.5
		if sf.valid() && (!c.exact || near(w, pg.wMm, tolerance) && near(hh, pg.hMm, tolerance)) {
			return hdc, sf, nil
		}
		pDeleteDC.Call(hdc)
	}
	return 0, surface{}, errors.New("The label does not fit on any paper size of this printer")
}

// currentPaper is the paper set in the driver.
func currentPaper(d *devMode, papers []paper) paper {
	for _, p := range papers {
		if p.id == d.paperSize && p.id != paperUser {
			return p
		}
	}
	return paper{}
}

// document is the sequence every GDI print job goes through.
type document interface {
	startDoc() error
	startPage() error
	paint() error
	endPage() error
	endDoc() error
	abortDoc()
}

// runDoc prints the copies as pages of one job and drops the whole job on an
// error or a cancel.
func runDoc(ctx context.Context, d document, copies int, progress func(page, total int)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.startDoc(); err != nil {
		return err
	}
	for i := range copies {
		for _, step := range []func() error{d.startPage, d.paint, d.endPage} {
			err := ctx.Err()
			if err == nil {
				err = step()
			}
			if err != nil {
				d.abortDoc()
				return err
			}
		}
		if progress != nil {
			progress(i+1, copies)
		}
	}
	if err := ctx.Err(); err != nil {
		d.abortDoc()
		return err
	}
	return d.endDoc()
}

type gdiDoc struct {
	hdc  uintptr
	draw func() error
}

type docInfo struct {
	size             int32
	name             *uint16
	output, datatype *uint16
	kind             uint32
}

func (g *gdiDoc) call(p *windows.LazyProc) error {
	r, _, err := p.Call(g.hdc)
	return jobError(r, err)
}

func jobError(r uintptr, err error) error {
	if int32(r) > 0 {
		return nil
	}
	if errors.Is(err, windows.ERROR_CANCELLED) || errors.Is(err, windows.ERROR_PRINT_CANCELLED) {
		return errors.New("The print job was cancelled in Windows")
	}
	return errors.New("Windows did not accept the print job")
}

func (g *gdiDoc) startDoc() error {
	di := docInfo{name: wide(docName)}
	di.size = int32(unsafe.Sizeof(di))
	r, _, err := pStartDoc.Call(g.hdc, uintptr(unsafe.Pointer(&di)))
	return jobError(r, err)
}

func (g *gdiDoc) startPage() error { return g.call(pStartPage) }
func (g *gdiDoc) paint() error     { return g.draw() }
func (g *gdiDoc) endPage() error   { return g.call(pEndPage) }
func (g *gdiDoc) endDoc() error    { return g.call(pEndDoc) }
func (g *gdiDoc) abortDoc()        { pAbortDoc.Call(g.hdc) }
