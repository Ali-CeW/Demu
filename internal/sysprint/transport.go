package sysprint

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// transport carries bytes to a raw printer. Used by one goroutine at a time.
type transport interface {
	// write sends all of b, or returns how much was sent and why it stopped.
	write(ctx context.Context, b []byte) (int, error)
	// query sends cmd and collects the answer until done accepts it or the
	// time is over. ok is false when the transport cannot be read.
	query(ctx context.Context, cmd []byte, wait time.Duration, done func([]byte) bool) (answer []byte, ok bool)
	// finish waits until the data is handed over.
	finish(ctx context.Context) error
	// abort sends the closing bytes of a cancelled job, for a short time.
	abort(tail []byte)
	close()
}

const (
	pieceSize  = 4096
	abortGrace = 2 * time.Second
	lateGrace  = 3 * time.Second
)

// detached runs fn on its own goroutine, because Windows calls and drivers can
// hang. After a cancel it waits a little for fn to clean up, then leaves it.
func detached[T any](ctx context.Context, fn func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := fn()
		ch <- result{v, err}
	}()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-ctx.Done():
	}
	t := time.NewTimer(lateGrace)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-t.C:
		var zero T
		return zero, ctx.Err()
	}
}

func errStalled() error { return errors.New("The printer stopped accepting data") }
func errClosed() error  { return errors.New("The printer closed the connection") }

// tcpTransport is a printer on port 9100 (or another raw port).
type tcpTransport struct {
	c     net.Conn
	stall time.Duration // longest time without progress
	drain time.Duration // how long finish waits for the printer to hang up
}

func dialTCP(ctx context.Context, address string, stall time.Duration) (transport, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	c, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		var ne net.Error
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case errors.As(err, &ne) && ne.Timeout():
			return nil, errors.New("The printer did not answer in time")
		case errors.Is(err, windows.WSAECONNREFUSED):
			return nil, errors.New("The printer refused the connection")
		}
		return nil, errors.New("The printer could not be reached")
	}
	return &tcpTransport{c: c, stall: stall, drain: time.Second}, nil
}

// guarded runs one read or write that ends early when ctx does.
func (t *tcpTransport) guarded(ctx context.Context, limit time.Duration, op func() (int, error)) (int, error) {
	t.c.SetDeadline(time.Now().Add(limit))
	fired := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		t.c.SetDeadline(time.Unix(1, 0))
		close(fired)
	})
	n, err := op()
	if !stop() {
		<-fired
	}
	return n, err
}

func (t *tcpTransport) write(ctx context.Context, b []byte) (int, error) {
	sent := 0
	for sent < len(b) {
		if ctx.Err() != nil {
			return sent, ctx.Err()
		}
		part := b[sent:min(sent+pieceSize, len(b))]
		n, err := t.guarded(ctx, t.stall, func() (int, error) { return t.c.Write(part) })
		sent += n
		if err != nil {
			if ctx.Err() != nil {
				return sent, ctx.Err()
			}
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return sent, errStalled()
			}
			return sent, errClosed()
		}
	}
	return sent, nil
}

func (t *tcpTransport) query(ctx context.Context, cmd []byte, wait time.Duration, done func([]byte) bool) ([]byte, bool) {
	if _, err := t.write(ctx, cmd); err != nil {
		return nil, true
	}
	var got []byte
	buf := make([]byte, 1024)
	end := time.Now().Add(wait)
	for len(got) < 64*1024 && ctx.Err() == nil {
		left := time.Until(end)
		if left <= 0 {
			break
		}
		n, err := t.guarded(ctx, left, func() (int, error) { return t.c.Read(buf) })
		got = append(got, buf[:n]...)
		if err != nil || done(got) {
			break
		}
	}
	return got, true
}

// finish half closes and waits for the printer to hang up. Closing at once
// could reset the connection and lose the end of the job.
func (t *tcpTransport) finish(ctx context.Context) error {
	if c, ok := t.c.(*net.TCPConn); ok {
		if c.CloseWrite() != nil {
			return errClosed()
		}
	}
	buf := make([]byte, 1024)
	end := time.Now().Add(t.drain)
	for time.Now().Before(end) {
		_, err := t.guarded(ctx, time.Until(end), func() (int, error) { return t.c.Read(buf) })
		switch {
		case err == nil:
		case ctx.Err() != nil, errors.Is(err, os.ErrDeadlineExceeded), errors.Is(err, io.EOF):
			return nil // everything was sent, the printer may keep the line open
		default:
			return errClosed()
		}
	}
	return nil
}

func (t *tcpTransport) abort(tail []byte) {
	t.c.SetDeadline(time.Now().Add(abortGrace))
	if _, err := t.c.Write(tail); err != nil {
		return
	}
	if c, ok := t.c.(*net.TCPConn); ok {
		c.CloseWrite()
		t.c.SetDeadline(time.Now().Add(300 * time.Millisecond))
		io.Copy(io.Discard, io.LimitReader(c, 64*1024))
	}
}

func (t *tcpTransport) close() { t.c.Close() }

// send transmits a job. When ctx ends it completes the graphics block that
// was cut, tells the printer to forget the job and returns ctx.Err().
func send(ctx context.Context, tr transport, p *payload, total int, progress func(page, total int)) error {
	for _, c := range p.chunks {
		for off := 0; off < len(c.data); {
			n, err := 0, ctx.Err()
			if err == nil {
				n, err = tr.write(ctx, c.data[off:min(off+pieceSize, len(c.data))])
				off += n
			}
			if err == nil {
				continue
			}
			if ctx.Err() == nil {
				return err
			}
			var tail []byte
			if c.fill >= 0 {
				tail = make([]byte, len(c.data)-off, len(c.data)-off+len(p.abort))
				for i := range tail {
					tail[i] = byte(c.fill)
				}
			}
			tr.abort(append(tail, p.abort...))
			return ctx.Err()
		}
		if c.pageDone > 0 && progress != nil {
			progress(c.pageDone, total)
		}
	}
	return tr.finish(ctx)
}
