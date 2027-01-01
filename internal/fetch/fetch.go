// Package fetch downloads large files in several parts at once.
package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	parts   = 6
	segment = 32 << 20
)

var client = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 20 * time.Second}).DialContext,
	TLSHandshakeTimeout:   20 * time.Second,
	ResponseHeaderTimeout: 30 * time.Second,
	MaxIdleConnsPerHost:   parts,
	// HTTP/2 would put all parts on one connection; we want separate ones.
	TLSNextProto: nil,
	Protocols:    http1(),
}}

func http1() *http.Protocols { p := new(http.Protocols); p.SetHTTP1(true); return p }

// File downloads url to dst. If sum is not empty, it must match the SHA-256. The
// file only gets the name dst when it is complete and verified. The check runs
// along with the download, while Windows still has the data in memory: reading
// a large file again from a slow disk takes longer than downloading it.
func File(ctx context.Context, url, dst, sum string, progress func(done, checked, total int64)) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	size, ranges, err := probe(ctx, url)
	if err != nil {
		return err
	}
	tmp := dst + ".downloading"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	sparse(f)
	if err := f.Truncate(size); err != nil {
		return fmt.Errorf("not enough space on the drive: %w", err)
	}
	seg := int64(segment)
	if !ranges {
		seg = size
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var next, done, checked atomic.Int64
	errs := make(chan error, parts)
	var wg sync.WaitGroup
	ready := make([]chan struct{}, (size+seg-1)/seg) // closed when a segment is on the disk
	for i := range ready {
		ready[i] = make(chan struct{})
	}
	type result struct {
		sum string
		err error
	}
	hashed := make(chan result, 1)
	if sum != "" {
		go func() {
			s, err := follow(ctx, f, ready, seg, size, func(n int64) { c := checked.Add(n); progress(done.Load(), c, size) })
			hashed <- result{s, err}
		}()
	}
	for range parts {
		wg.Go(func() {
			for {
				from := next.Add(seg) - seg
				if from >= size {
					return
				}
				if err := piece(ctx, url, f, from, min(from+seg, size), size, ranges, func(n int64) { c := checked.Load(); progress(done.Add(n), c, size) }); err != nil {
					errs <- err
					cancel()
					return
				}
				close(ready[from/seg])
			}
		})
	}
	wg.Wait()
	var check result
	if sum != "" {
		check = <-hashed // the file must not be closed before the check has ended
	}
	select {
	case err := <-errs:
		return err
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if sum != "" {
		if check.err != nil {
			return fmt.Errorf("cannot read the downloaded file: %w", check.err)
		}
		if !strings.EqualFold(check.sum, sum) {
			return errors.New("the downloaded file is damaged (wrong SHA-256), download it again")
		}
	}
	// Errors of writes that Windows still holds back show up here.
	if err := f.Sync(); err != nil {
		return fmt.Errorf("cannot write to the drive: %w", err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	ok = true
	return nil
}

// follow calculates the SHA-256 in the order of the file, as far as it is there.
func follow(ctx context.Context, f io.ReaderAt, ready []chan struct{}, seg, size int64, add func(int64)) (string, error) {
	h, buf := sha256.New(), make([]byte, 4<<20)
	for i, c := range ready {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-c:
		}
		for at, end := int64(i)*seg, min(int64(i+1)*seg, size); at < end; {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			n, err := f.ReadAt(buf[:min(int64(len(buf)), end-at)], at)
			if n == 0 && err != nil {
				return "", err
			}
			_, _ = h.Write(buf[:n])
			at += int64(n)
			add(int64(n))
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func probe(ctx context.Context, url string) (int64, bool, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, false, err
	}
	r.Header.Set("Range", "bytes=0-0")
	s, err := client.Do(r)
	if err != nil {
		return 0, false, fmt.Errorf("cannot reach the server: %w", err)
	}
	defer s.Body.Close()
	var a, b, n int64
	if s.StatusCode == http.StatusPartialContent {
		if _, err := fmt.Sscanf(s.Header.Get("Content-Range"), "bytes %d-%d/%d", &a, &b, &n); err == nil && n > 0 {
			return n, true, nil
		}
	}
	if s.StatusCode == http.StatusOK && s.ContentLength > 0 {
		return s.ContentLength, false, nil
	}
	return 0, false, fmt.Errorf("cannot download the file (HTTP %d)", s.StatusCode)
}

// piece downloads one range and continues where a lost connection stopped.
func piece(ctx context.Context, url string, f *os.File, from, to, size int64, ranges bool, add func(int64)) error {
	var last error
	buf := make([]byte, 1<<20)
	for try := 0; try < 8 && from < to; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(try) * time.Second):
			}
		}
		before := from
		last = func() error {
			c, cancel := context.WithCancel(ctx)
			defer cancel()
			stall := time.AfterFunc(45*time.Second, cancel)
			defer stall.Stop()
			r, err := http.NewRequestWithContext(c, http.MethodGet, url, nil)
			if err != nil {
				return err
			}
			want := http.StatusOK
			if ranges {
				r.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to-1))
				want = http.StatusPartialContent
			}
			s, err := client.Do(r)
			if err != nil {
				return err
			}
			defer s.Body.Close()
			if s.StatusCode != want {
				return fmt.Errorf("HTTP %d", s.StatusCode)
			}
			if ranges && s.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", from, to-1, size) {
				return errors.New("the server sent the wrong range")
			}
			for from < to {
				n, err := s.Body.Read(buf[:min(int64(len(buf)), to-from)])
				if n > 0 {
					stall.Reset(45 * time.Second)
					if _, e := f.WriteAt(buf[:n], from); e != nil {
						return fmt.Errorf("cannot write to the drive: %w", e)
					}
					from += int64(n)
					add(int64(n))
				}
				if err != nil && from < to {
					return err
				}
			}
			return nil
		}()
		if last != nil && !ranges && from > before {
			return fmt.Errorf("the download was interrupted: %w", last)
		}
		if from > before {
			try = 0
		}
	}
	if from < to {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("the download was interrupted: %w", last)
	}
	return nil
}
