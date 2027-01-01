package niimbot

import (
	"context"
	"io"
	"log"
	"os"
	"slices"
	"sync"
	"time"
)

// packetGap is the shortest time from one packet to the next. Without it the
// printer drops data.
const packetGap = 10 * time.Millisecond

// usbGap is the same for new printers on a USB cable, where the printer slows
// the computer down by itself. A B21 Pro answered 400 of 400 packets without
// any pause.
const usbGap = time.Millisecond

var trace = os.Getenv("DISKSENTINEL_NIIMBOT_DEBUG") == "1"

// conn exchanges packets over an open link. Only one goroutine may call ask and
// send at a time; close may be called by anyone.
type conn struct {
	rw     io.ReadWriteCloser
	gap    time.Duration
	last   time.Time     // when the last packet was started, used by send only
	closed chan struct{} // closed when the link is gone
	reader chan struct{} // closed when the read goroutine has ended

	mu      sync.Mutex
	once    sync.Once
	want    []byte
	got     chan Packet // receives the answer to the running exchange
	failure error       // error the printer reported while nobody was asking
	page    int         // last page number the printer announced by itself
}

func newConn(rw io.ReadWriteCloser, gap time.Duration) *conn {
	c := &conn{rw: rw, gap: gap, closed: make(chan struct{}), reader: make(chan struct{})}
	go c.read()
	return c
}

func (c *conn) close() {
	c.once.Do(func() {
		close(c.closed)
		c.rw.Close()
	})
}

func (c *conn) alive() bool {
	select {
	case <-c.closed:
		return false
	default:
		return true
	}
}

func (c *conn) read() {
	defer close(c.reader)
	defer c.close()
	var dec decoder
	buf := make([]byte, 1024)
	for {
		n, err := c.rw.Read(buf)
		for _, p := range dec.feed(buf[:n], time.Now()) {
			c.receive(p)
		}
		if err != nil {
			return
		}
	}
}

func (c *conn) receive(p Packet) {
	if trace {
		log.Printf("niimbot < %02x % x", p.Cmd, p.Data)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.got != nil && (slices.Contains(c.want, p.Cmd) || p.Cmd == rspPrintError || p.Cmd == rspNotSupported) {
		c.got <- p // has room for one and is removed right away
		c.got = nil
		return
	}
	switch p.Cmd {
	case rspPrintError:
		if len(p.Data) > 0 {
			c.failure = printerError(p.Data[0])
		}
	case rspPageIndex:
		if len(p.Data) >= 2 {
			c.page = u16(p.Data)
		}
	}
}

// takeFailure returns an error the printer reported on its own, once.
func (c *conn) takeFailure() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	err := c.failure
	c.failure = nil
	return err
}

func (c *conn) resetPage() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.page, c.failure = 0, nil
}

func (c *conn) pageIndex() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.page
}

// send writes a packet without waiting for an answer.
func (c *conn) send(ctx context.Context, p Packet) error {
	// Writing over Bluetooth takes longer than the gap, then there is no need to wait.
	if err := c.sleep(ctx, c.gap-time.Since(c.last)); err != nil {
		return err
	}
	c.last = time.Now()
	if trace {
		log.Printf("niimbot > %02x % x", p.Cmd, p.Data)
	}
	if _, err := c.rw.Write(p.Bytes()); err != nil {
		c.close()
		return ErrLost
	}
	return nil
}

// ask sends a packet and waits for its answer.
func (c *conn) ask(ctx context.Context, p Packet, timeout time.Duration) (Packet, error) {
	got := make(chan Packet, 1)
	c.mu.Lock()
	c.want, c.got = p.answers(), got
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.got = nil
		c.mu.Unlock()
	}()
	if err := c.send(ctx, p); err != nil {
		return Packet{}, err
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case r := <-got:
		switch r.Cmd {
		case rspNotSupported:
			return Packet{}, errUnsupported
		case rspPrintError:
			if len(r.Data) > 0 {
				return Packet{}, printerError(r.Data[0])
			}
			return Packet{}, codeError(0)
		}
		return r, nil
	case <-t.C:
		return Packet{}, errTimeout
	case <-c.closed:
		return Packet{}, ErrLost
	case <-ctx.Done():
		return Packet{}, ctx.Err()
	}
}

// sleep waits, but not longer than the link or the context lasts.
func (c *conn) sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !c.alive() {
		return ErrLost
	}
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-c.closed:
		return ErrLost
	case <-ctx.Done():
		return ctx.Err()
	}
}
