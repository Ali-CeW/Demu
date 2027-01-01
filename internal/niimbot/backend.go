package niimbot

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"olfe.tr/disksentinel-pro/internal/printers"
)

const (
	blePrefix    = "ble:"
	serialPrefix = "serial:"

	beatEvery = 5 * time.Second
	idleAfter = 10 * time.Minute
)

// Backend drives NIIMBOT printers. It keeps one connection open, checks it with
// heartbeats and drops it after ten idle minutes, so that the printer can switch
// itself off and the phone app can reach it.
type Backend struct {
	open  func(ctx context.Context, id string) (io.ReadWriteCloser, error)
	scan  func(ctx context.Context) ([]printers.Device, error)
	t     timing
	beat  time.Duration
	idle  time.Duration
	turn  chan struct{} // held by whoever talks to the printer
	mu    sync.Mutex
	cur   *session
	state printers.Info // copy of cur.info that readers may take
	used  time.Time
}

var (
	_ printers.Backend  = (*Backend)(nil)
	_ printers.Informer = (*Backend)(nil)
)

// NewBackend returns the backend for real printers.
func NewBackend() *Backend {
	return newBackend(openLink, scanAll, defaultTiming)
}

func newBackend(open func(context.Context, string) (io.ReadWriteCloser, error),
	scan func(context.Context) ([]printers.Device, error), t timing) *Backend {
	return &Backend{open: open, scan: scan, t: t, beat: beatEvery, idle: idleAfter, turn: make(chan struct{}, 1)}
}

// openLink opens the transport an id stands for.
func openLink(ctx context.Context, id string) (io.ReadWriteCloser, error) {
	if addr, ok := strings.CutPrefix(id, blePrefix); ok {
		return openBLE(ctx, addr)
	}
	return openSerial(ctx, strings.TrimPrefix(id, serialPrefix))
}

// scanAll lists Bluetooth LE devices around and the serial ports. The same
// printer can appear in both lists; Kind tells them apart.
func scanAll(ctx context.Context) ([]printers.Device, error) {
	ports, portErr := listPorts()
	ble, bleErr := scanBLE(ctx)
	return append(ble, ports...), errors.Join(bleErr, portErr)
}

// Owns implements printers.Backend.
func (b *Backend) Owns(id string) bool {
	return strings.HasPrefix(id, blePrefix) || strings.HasPrefix(id, serialPrefix)
}

// Scan implements printers.Backend. It runs until the context ends.
func (b *Backend) Scan(ctx context.Context) ([]printers.Device, error) { return b.scan(ctx) }

func (b *Backend) lock(ctx context.Context) error {
	select {
	case b.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *Backend) unlock() { <-b.turn }

// publish copies the session info for Info.
func (b *Backend) publish(s *session) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cur == s {
		b.state = s.info
	}
}

func (b *Backend) touch() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.used = time.Now()
}

// Info implements printers.Informer.
func (b *Backend) Info(id string) (printers.Info, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cur == nil || b.cur.id != id || !b.cur.alive() {
		return printers.Info{}, false
	}
	return b.state, true
}

// Disconnect implements printers.Backend. A running job fails.
func (b *Backend) Disconnect(id string) {
	b.mu.Lock()
	s := b.cur
	if s == nil || s.id != id {
		b.mu.Unlock()
		return
	}
	b.cur = nil
	b.mu.Unlock()
	s.close()
}

// Connect implements printers.Backend.
func (b *Backend) Connect(ctx context.Context, id string) (printers.Info, error) {
	if err := b.lock(ctx); err != nil {
		return printers.Info{}, err
	}
	defer b.unlock()
	s, _, err := b.session(ctx, id)
	if err != nil {
		return printers.Info{}, err
	}
	return s.info, nil
}

// session returns the open connection or makes a new one. The caller holds turn.
func (b *Backend) session(ctx context.Context, id string) (s *session, fresh bool, err error) {
	b.mu.Lock()
	old := b.cur
	b.mu.Unlock()
	if old != nil {
		if old.id == id && old.alive() {
			b.touch()
			return old, false, nil
		}
		b.Disconnect(old.id)
	}
	rw, err := b.open(ctx, id)
	if err != nil {
		return nil, false, err
	}
	c := newConn(rw, b.t.gap)
	s, err = handshake(ctx, c, id, b.t)
	if err != nil {
		c.close()
		return nil, false, err
	}
	b.mu.Lock()
	b.cur, b.state, b.used = s, s.info, time.Now()
	b.mu.Unlock()
	go b.watch(s)
	return s, true, nil
}

// watch keeps the state of a connection fresh until it closes.
func (b *Backend) watch(s *session) {
	t := time.NewTicker(b.beat)
	defer t.Stop()
	for missed := 0; ; {
		select {
		case <-s.closed:
			return
		case <-t.C:
		}
		select {
		case b.turn <- struct{}{}:
		default:
			continue // a job is running
		}
		b.mu.Lock()
		idle := time.Since(b.used) > b.idle
		b.mu.Unlock()
		if idle {
			s.close()
			b.unlock()
			return
		}
		before := s.info
		err := s.heartbeat(context.Background())
		if err == nil && (changed(before.LidClosed, s.info.LidClosed) || changed(before.PaperInserted, s.info.PaperInserted)) {
			s.readPaper(context.Background())
		}
		b.unlock()
		if err != nil {
			if missed++; missed >= 3 {
				s.close()
				return
			}
			continue
		}
		missed = 0
		b.publish(s)
	}
}

func changed(a, b *bool) bool { return a != nil && b != nil && *a != *b }

// Print implements printers.Backend.
func (b *Backend) Print(ctx context.Context, id string, job printers.Job, progress func(page, total int)) error {
	if err := b.lock(ctx); err != nil {
		return cancelled(err)
	}
	defer b.unlock()
	s, fresh, err := b.session(ctx, id)
	if err != nil {
		return cancelled(err)
	}
	// The printer may have switched off since the last job: check, then reconnect once.
	if err = s.heartbeat(ctx); err != nil && !fresh && ctx.Err() == nil {
		b.Disconnect(id)
		if s, _, err = b.session(ctx, id); err != nil {
			return cancelled(err)
		}
	}
	defer b.touch()
	b.publish(s)
	if err := s.ready(); err != nil {
		return err
	}
	return cancelled(s.print(ctx, job, progress))
}

// cancelled replaces the error of an ended context by a readable one.
func cancelled(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return ErrCancelled
	case errors.Is(err, context.DeadlineExceeded):
		return ErrStalled
	}
	return err
}
