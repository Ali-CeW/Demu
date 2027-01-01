package niimbot

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TestSerialLink runs the overlapped calls on a named pipe, because a test
// machine has no serial printer.
func TestSerialLink(t *testing.T) {
	path := fmt.Sprintf(`\\.\pipe\niimbot-test-%d`, os.Getpid())
	p, _ := windows.UTF16PtrFromString(path)
	server, err := windows.CreateNamedPipe(p, windows.PIPE_ACCESS_DUPLEX, 0, 1, 4096, 4096, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(server)
	h, err := createOverlapped(path)
	if err != nil {
		t.Fatal(err)
	}
	l, err := newSerialLink(h)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		n   int
		err error
	}
	buf := make([]byte, 16)
	got := make(chan result, 1)
	read := func() { n, err := l.Read(buf); got <- result{n, err} }

	go read()
	time.Sleep(20 * time.Millisecond) // the read is waiting now
	if n, err := l.Write([]byte("hello")); n != 5 || err != nil {
		t.Errorf("write during a read: %d %v", n, err)
	}
	var n uint32
	in := make([]byte, 16)
	if err := windows.ReadFile(server, in, &n, nil); err != nil || string(in[:n]) != "hello" {
		t.Errorf("server got %q %v", in[:n], err)
	}
	if err := windows.WriteFile(server, []byte("abc"), &n, nil); err != nil {
		t.Error(err)
	}
	if r := <-got; r.err != nil || string(buf[:r.n]) != "abc" {
		t.Errorf("read %q %v", buf[:r.n], r.err)
	}
	go read()
	time.Sleep(20 * time.Millisecond)
	l.Close()
	select {
	case r := <-got:
		if r.err == nil {
			t.Error("the read went on after close")
		}
	case <-time.After(2 * time.Second):
		t.Error("close does not end a read")
	}
	if _, err := l.Write([]byte("x")); err == nil {
		t.Error("write after close")
	}
}

func TestSerialErrors(t *testing.T) {
	_, err := openSerial(context.Background(), "COM4999")
	if err == nil || err.Error() != "port COM4999 does not exist" {
		t.Errorf("got %v", err)
	}
	if _, err := openSerial(context.Background(), `..\C:`); err != ErrUnknownPrinter {
		t.Errorf("got %v", err)
	}
}
