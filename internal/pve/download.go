package pve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
)

const isoBase = "https://enterprise.proxmox.com/iso/"

var reISO = regexp.MustCompile(`(?m)^([0-9a-f]{64})\s+\*?(proxmox-ve_(\d+)\.(\d+)-(\d+)\.iso)\s*$`)

func cpuCount() int { return runtime.NumCPU() }

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if r.StatusCode != 200 {
		r.Body.Close()
		return nil, fmt.Errorf("server response: %s", r.Status)
	}
	return r, nil
}

func latest(sums string) (name, sum string) {
	best := -1
	for _, m := range reISO.FindAllStringSubmatch(sums, -1) {
		a, _ := strconv.Atoi(m[3])
		b, _ := strconv.Atoi(m[4])
		c, _ := strconv.Atoi(m[5])
		if v := a*1_000_000 + b*1000 + c; v > best {
			best, name, sum = v, m[2], m[1]
		}
	}
	return
}

// Download fetches the newest Proxmox VE ISO from the official server and
// verifies its SHA-256 checksum.
func Download(ctx context.Context, dir string, progress func(done, total int64)) (string, error) {
	r, err := get(ctx, isoBase+"SHA256SUMS")
	if err != nil {
		return "", fmt.Errorf("cannot reach the Proxmox server: %w", err)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	r.Body.Close()
	if err != nil {
		return "", err
	}
	name, want := latest(string(b))
	if name == "" {
		return "", errors.New("found no Proxmox VE release to download")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, name)
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	if r, err = get(ctx, isoBase+name); err != nil {
		return "", err
	}
	defer r.Body.Close()
	f, err := os.CreateTemp(dir, name+".*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for done := int64(0); ; {
		n, rerr := r.Body.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			if _, err := f.Write(buf[:n]); err != nil {
				return "", err
			}
			done += int64(n)
			progress(done, r.ContentLength)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return "", rerr
		}
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return "", errors.New("the downloaded ISO is damaged (wrong SHA-256), try again")
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return dst, os.Rename(f.Name(), dst)
}
