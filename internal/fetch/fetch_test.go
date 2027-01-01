package fetch

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestFile(t *testing.T) {
	data := make([]byte, 100<<20+123)
	_, _ = rand.Read(data)
	h := sha256.Sum256(data)
	sum := hex.EncodeToString(h[:])
	var n atomic.Int32
	mode := "range"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode == "plain" {
			r.Header.Del("Range")
			w.Header().Set("Content-Length", "104857723")
			_, _ = w.Write(data)
			return
		}
		if k := n.Add(1); k == 3 { // server error
			w.WriteHeader(503)
			return
		} else if k == 4 { // connection lost half way
			w = &cut{ResponseWriter: w, left: 5 << 20}
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	}))
	defer s.Close()
	for _, m := range []string{"range", "plain"} {
		mode = m
		dst := filepath.Join(t.TempDir(), "a", "x.iso")
		if err := File(context.Background(), s.URL, dst, sum, func(int64, int64) {}); err != nil {
			t.Fatal(m, err)
		}
		if b, _ := os.ReadFile(dst); !bytes.Equal(b, data) {
			t.Fatal(m, "content differs")
		}
	}
	mode = "range"
	dst := filepath.Join(t.TempDir(), "x.iso")
	if err := File(context.Background(), s.URL, dst, "00", func(int64, int64) {}); err == nil {
		t.Fatal("accepted a damaged file")
	}
	if l, _ := os.ReadDir(filepath.Dir(dst)); len(l) != 0 {
		t.Fatal("left a partial file behind")
	}
}

type cut struct {
	http.ResponseWriter
	left int
}

func (c *cut) Write(b []byte) (int, error) {
	if c.left -= len(b); c.left < 0 {
		panic(http.ErrAbortHandler)
	}
	return c.ResponseWriter.Write(b)
}
