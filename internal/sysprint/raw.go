package sysprint

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"olfe.tr/disksentinel-pro/internal/printers"
)

// Raw drives printers in their own command language over TCP, a serial port
// or a Windows queue. Nothing is contacted before Connect or Print.
type Raw struct {
	mu    sync.Mutex
	added []printers.Device
	known map[string]resolved

	busy  map[string]chan struct{} // one job at a time per address
	open  func(ctx context.Context, t target) (transport, error)
	queue func(ctx context.Context, name string) (queueInfo, error)
	wait  time.Duration // for each status answer
}

// resolved is what Connect found out.
type resolved struct {
	lang string
	dpi  int
	info printers.Info
}

var (
	_ printers.Backend  = (*Raw)(nil)
	_ printers.Adder    = (*Raw)(nil)
	_ printers.Remover  = (*Raw)(nil)
	_ printers.Informer = (*Raw)(nil)
)

// NewRaw returns the backend for printers added by address.
func NewRaw() *Raw {
	return &Raw{
		known: map[string]resolved{},
		busy:  map[string]chan struct{}{},
		open:  openTransport,
		queue: findQueue,
		wait:  700 * time.Millisecond,
	}
}

func openTransport(ctx context.Context, t target) (transport, error) {
	const stall = 30 * time.Second
	switch t.kind {
	case "tcp":
		return dialTCP(ctx, t.address(), stall)
	case "com":
		return openSerial(ctx, t.com, t.baud, stall)
	}
	return openSpool(ctx, t.queue)
}

// Add checks the address and remembers the printer. Language is auto, zpl,
// tspl, epl, escpos or cpcl, with an optional @203, @300 or @600.
func (r *Raw) Add(address, language string) (printers.Device, error) {
	t, err := parseTarget(address, language)
	if err != nil {
		return printers.Device{}, err
	}
	d := printers.Device{ID: t.id(), Likely: true}
	switch t.kind {
	case "tcp":
		d.Kind, d.Name = printers.KindNetwork, t.address()
	case "com":
		d.Kind, d.Name = printers.KindSerial, t.address()
	default:
		d.Kind, d.Name = printers.KindRaw, t.queue
	}
	if t.lang != langAuto {
		d.Model = strings.ToUpper(t.lang)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.ContainsFunc(r.added, func(o printers.Device) bool { return o.ID == d.ID }) {
		r.added = append(r.added, d)
	}
	return d, nil
}

// Remove forgets an added printer.
func (r *Raw) Remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.added = slices.DeleteFunc(r.added, func(o printers.Device) bool { return o.ID == id })
	delete(r.known, id)
}

// Scan lists the added printers without contacting them.
func (r *Raw) Scan(ctx context.Context) ([]printers.Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.added), nil
}

func (r *Raw) Owns(id string) bool { return strings.HasPrefix(id, rawPrefix) }

func (r *Raw) Info(id string) (printers.Info, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k, ok := r.known[id]
	return k.info, ok
}

func (r *Raw) Disconnect(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.known, id)
}

// Connect opens the printer, asks what it is and closes it again, because
// most printers serve one connection at a time.
func (r *Raw) Connect(ctx context.Context, id string) (printers.Info, error) {
	t, err := parseID(id)
	if err != nil {
		return printers.Info{}, err
	}
	unlock, err := r.lock(ctx, t.address())
	if err != nil {
		return printers.Info{}, err
	}
	defer unlock()
	k, tr, err := r.reach(ctx, t, false)
	if err != nil {
		return printers.Info{}, err
	}
	if tr != nil {
		tr.close()
	}
	r.remember(id, k)
	return k.info, nil
}

func (r *Raw) remember(id string, k resolved) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.known[id] = k
}

func (r *Raw) lock(ctx context.Context, address string) (func(), error) {
	r.mu.Lock()
	ch := r.busy[address]
	if ch == nil {
		ch = make(chan struct{}, 1)
		r.busy[address] = ch
	}
	r.mu.Unlock()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// reach resolves language and resolution. The transport it returns is still
// open. For a Windows queue it is nil unless printing, as opening one starts
// a print job.
func (r *Raw) reach(ctx context.Context, t target, printing bool) (resolved, transport, error) {
	k := resolved{lang: t.lang, dpi: t.dpi}
	if t.kind == "win" {
		q, err := r.queue(ctx, t.queue)
		if err != nil {
			return k, nil, err
		}
		if q.offline() {
			return k, nil, errors.New("The printer is offline")
		}
		if k.lang == langAuto {
			if k.lang = guessLanguage(q.name, q.driver); k.lang == "" {
				return k, nil, errors.New("The language of this printer is not known, choose it by hand")
			}
		}
		k.info.Model = q.driver
		k.info.PaperInserted, k.info.LidClosed = q.paper(), q.lid()
		k.settle()
		if !printing {
			return k, nil, nil
		}
		tr, err := r.open(ctx, t)
		return k, tr, err
	}
	tr, err := r.open(ctx, t)
	if err != nil {
		return k, nil, err
	}
	if err := r.identify(ctx, tr, &k); err != nil {
		tr.close()
		return k, nil, err
	}
	k.settle()
	return k, tr, nil
}

func (k *resolved) settle() {
	if k.dpi == 0 {
		k.dpi = 203
	}
	if k.info.Model == "" {
		k.info.Model = strings.ToUpper(k.lang)
	}
	k.info.DPI = k.dpi
}

// Print sends the job, asking the printer for its language first if needed.
func (r *Raw) Print(ctx context.Context, id string, job printers.Job, progress func(page, total int)) error {
	t, err := parseID(id)
	if err != nil {
		return err
	}
	pg, err := newPage(job)
	if err != nil {
		return err
	}
	unlock, err := r.lock(ctx, t.address())
	if err != nil {
		return err
	}
	defer unlock()
	r.mu.Lock()
	k, ok := r.known[id]
	r.mu.Unlock()
	var tr transport
	if ok && t.kind != "win" {
		tr, err = r.open(ctx, t)
	} else {
		k, tr, err = r.reach(ctx, t, true)
	}
	if err != nil {
		return err
	}
	defer tr.close()
	r.remember(id, k)
	p, err := encode(k.lang, pg, k.dpi)
	if err != nil {
		tr.abort(nil)
		return err
	}
	return send(ctx, tr, p, pg.copies, progress)
}

var (
	zplIdentity = regexp.MustCompile(`\x02([^,\x03]+),([^,\x03]+),(6|8|12|24),`)
	anyLine     = func(b []byte) bool { return bytes.ContainsAny(b, "\r\n") }
)

func printable(b []byte) string {
	s := strings.Map(func(c rune) rune {
		if c < 0x20 || c > 0x7e {
			return -1
		}
		return c
	}, string(b))
	return strings.TrimSpace(s[:min(len(s), 60)])
}

// identify uses only status questions that never print or change anything.
// ESC/POS goes first because such printers would collect the other questions
// as text.
func (r *Raw) identify(ctx context.Context, tr transport, k *resolved) error {
	if k.lang == langAuto || k.lang == langESCPOS {
		one := func(b []byte) bool { return len(b) > 0 }
		// DLE EOT 2 and not 1: on some PCs a network filter swallows a
		// first packet that is exactly 10 04 01.
		if a, _ := tr.query(ctx, []byte{0x10, 4, 2}, r.wait, one); len(a) == 1 && a[0]&0x93 == 0x12 {
			k.lang = langESCPOS
			k.info.LidClosed = ptr(a[0]&0x04 == 0)
			if a, _ := tr.query(ctx, []byte{0x10, 4, 4}, r.wait, one); len(a) == 1 && a[0]&0x93 == 0x12 {
				k.info.PaperInserted = ptr(a[0]&0x60 == 0)
			}
		}
	}
	if k.lang == langAuto || k.lang == langTSPL {
		a, _ := tr.query(ctx, []byte("~!T\r\n"), r.wait, anyLine)
		if s := printable(a); s != "" && !zplIdentity.Match(a) {
			k.lang, k.info.Model = langTSPL, s
			st, _ := tr.query(ctx, []byte("\x1b!?"), r.wait, func(b []byte) bool { return len(b) > 0 })
			if len(st) == 1 {
				k.info.LidClosed = ptr(st[0]&0x01 == 0)
				k.info.PaperInserted = ptr(st[0]&0x04 == 0)
			}
		}
	}
	if k.lang == langAuto || k.lang == langZPL {
		a, _ := tr.query(ctx, []byte("~HI"), r.wait, func(b []byte) bool { return bytes.IndexByte(b, 3) >= 0 })
		if m := zplIdentity.FindSubmatch(a); m != nil {
			k.lang = langZPL
			k.info.Model, k.info.Firmware = printable(m[1]), printable(m[2])
			if k.dpi == 0 {
				k.dpi = map[string]int{"6": 152, "8": 203, "12": 300, "24": 600}[string(m[3])]
			}
			st, _ := tr.query(ctx, []byte("~HS"), r.wait, func(b []byte) bool { return bytes.Count(b, []byte{3}) >= 3 })
			zplStatus(st, &k.info)
		}
	}
	if k.lang == langEPL {
		a, _ := tr.query(ctx, []byte("\nUQ\n"), r.wait, anyLine)
		line, _, _ := bytes.Cut(bytes.TrimLeft(a, "\r\n"), []byte("\n"))
		k.info.Model = printable(line)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if k.lang == langAuto {
		// Clears the questions from the buffer of a silent ESC/POS printer.
		tr.write(ctx, []byte("\x1b@"))
		return errors.New("The printer did not say which language it uses, choose it by hand")
	}
	return nil
}

// zplStatus reads the ~HS answer: three lines framed by STX and ETX.
func zplStatus(b []byte, info *printers.Info) {
	lines := bytes.Split(b, []byte{3})
	field := func(line, n int) (string, bool) {
		if line >= len(lines) {
			return "", false
		}
		f := strings.Split(printable(lines[line]), ",")
		if n >= len(f) {
			return "", false
		}
		return f[n], true
	}
	if v, ok := field(0, 1); ok {
		if n, err := strconv.Atoi(v); err == nil {
			info.PaperInserted = ptr(n == 0)
		}
	}
	if v, ok := field(1, 2); ok {
		if n, err := strconv.Atoi(v); err == nil {
			info.LidClosed = ptr(n == 0)
		}
	}
}

func ptr[T any](v T) *T { return &v }
