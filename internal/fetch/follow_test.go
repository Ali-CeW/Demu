package fetch

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"testing"
)

// A drive that loses data must be noticed, and the lost part is written again.
func TestFollow(t *testing.T) {
	const seg = 64 << 10
	good := make([]byte, 3*seg+777)
	_, _ = rand.Read(good)
	sum := sha256.Sum256(good)
	run := func(repair func(disk []byte, i int)) (string, int, error) {
		disk := bytes.Clone(good)
		clear(disk[seg+4096 : seg+8192])
		var got []state
		for at := 0; at < len(good); at += seg {
			s := state{ready: make(chan struct{}), crc: crc32.Checksum(good[at:min(at+seg, len(good))], castagnoli)}
			close(s.ready)
			got = append(got, s)
		}
		n := 0
		h, err := follow(context.Background(), bytes.NewReader(disk), got, seg, int64(len(good)), func(i int) error { n++; repair(disk, i); return nil }, func(int64) {})
		return h, n, err
	}
	h, n, err := run(func(d []byte, i int) { copy(d[i*seg:(i+1)*seg], good[i*seg:]) })
	if err != nil || n != 1 || h != hex.EncodeToString(sum[:]) {
		t.Error("lost data was not repaired:", n, err)
	}
	if _, _, err := run(func([]byte, int) {}); !errors.Is(err, ErrDrive) {
		t.Error("lost data was not noticed:", err)
	}
}
