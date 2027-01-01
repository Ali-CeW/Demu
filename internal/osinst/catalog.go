package osinst

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultMirror is the server the ISO catalogue is read from.
const DefaultMirror = "https://mirror.olfe.tr"

var mirror atomic.Value // string, empty until SetMirror is called

// Mirror returns the base address of the ISO catalogue.
func Mirror() string {
	if s, ok := mirror.Load().(string); ok {
		return s
	}
	return DefaultMirror
}

// SetMirror changes the base address of the ISO catalogue; "" restores the
// default. The server must offer the same folders and the same list API
// (GET <base>/api/list/?path=...) as the default one, see docs/mirror.md.
func SetMirror(base string) error {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = DefaultMirror
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(base, "#") {
		return errors.New("the mirror address must start with https:// and contain no user name, query or fragment")
	}
	mirror.Store(base)
	return nil
}

// debianHost is the Debian package server of the installed system. Another ISO
// mirror does not have to carry packages, so Debian's own server is used then.
func debianHost() string {
	if Mirror() == DefaultMirror {
		return strings.TrimPrefix(DefaultMirror, "https://")
	}
	return "deb.debian.org"
}

// client refuses to leave https.
var client = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if r.URL.Scheme != "https" || len(via) > 5 {
		return errors.New("the mirror redirected to an address that is not allowed")
	}
	return nil
}}

// Remote is an ISO on the mirror that can be installed unattended.
type Remote struct {
	ID     string `json:"id"` // path on the mirror
	Group  string `json:"group"`
	Name   string `json:"name"`
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA256 string `json:"-"`

	base string // mirror it was found on
}

// URL is the download address.
func (r *Remote) URL() string {
	b := r.base
	if b == "" {
		b = Mirror()
	}
	return b + (&url.URL{Path: r.ID}).EscapedPath()
}

// A source with an empty name offers every file, the others only the newest one.
var sources = []struct{ group, dir, re, name string }{
	{"Virtualization", "/virtualization/proxmox/ve/9", `^proxmox-ve_([\d.]+-\d+)\.iso$`, "Proxmox VE %s"},
	{"Linux", "/linux/debian/13/netinst", `^debian-([\d.]+)-amd64-netinst\.iso$`, "Debian %s"},
	{"Linux", "/linux/debian/12/netinst", `^debian-([\d.]+)-amd64-netinst\.iso$`, "Debian %s"},
	{"Linux", "/linux/ubuntu/26.04/server", `^ubuntu-([\d.]+)-live-server-amd64\.iso$`, "Ubuntu Server %s"},
	{"Linux", "/linux/ubuntu/24.04/server", `^ubuntu-([\d.]+)-live-server-amd64\.iso$`, "Ubuntu Server %s"},
	{"Linux", "/linux/almalinux/10", `^AlmaLinux-([\d.]+)-x86_64-minimal\.iso$`, "AlmaLinux %s"},
	{"Linux", "/linux/almalinux/9", `^AlmaLinux-([\d.]+)-x86_64-minimal\.iso$`, "AlmaLinux %s"},
	{"Linux", "/linux/rocky-linux/10", `^Rocky-([\d.]+)-x86_64-minimal\.iso$`, "Rocky Linux %s"},
	{"Linux", "/linux/rocky-linux/9", `^Rocky-([\d.]+)-x86_64-minimal\.iso$`, "Rocky Linux %s"},
	{"Windows", "/windows/windows-10", `^(Windows_10_\w+)\.iso$`, ""},
	{"Windows", "/windows/windows-11", `^(Windows_11_\w+)\.iso$`, ""},
	{"Windows Server (evaluation)", "/windows/windows-server/2025", `(?i)^.*()SERVER_EVAL_x64.*\.iso$`, "Windows Server 2025%s"},
	{"Windows Server (evaluation)", "/windows/windows-server/2022", `(?i)^.*()SERVER_EVAL_x64.*\.iso$`, "Windows Server 2022%s"},
	{"Windows Server (evaluation)", "/windows/windows-server/2019", `(?i)^.*()SERVER_EVAL_x64.*\.iso$`, "Windows Server 2019%s"},
	{"Windows Server (evaluation)", "/windows/windows-server/2016", `(?i)^.*()Server_2016.*\.iso$`, "Windows Server 2016%s"},
}

var reNum = regexp.MustCompile(`\d+`)

func newer(a, b string) bool {
	x, y := reNum.FindAllString(a, -1), reNum.FindAllString(b, -1)
	for i := 0; i < len(x) && i < len(y); i++ {
		p, _ := strconv.Atoi(x[i])
		q, _ := strconv.Atoi(y[i])
		if p != q {
			return p > q
		}
	}
	return len(x) > len(y)
}

// Catalog returns the ISO files of the mirror that this program can install.
func Catalog(ctx context.Context) ([]Remote, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	base := Mirror()
	res := make([][]Remote, len(sources))
	var mu sync.Mutex
	var last error
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3) // the mirror blocks many requests in a row
	for i, s := range sources {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			var r []Remote
			var err error
			for try := range 3 {
				if r, err = files(ctx, base, s.dir, regexp.MustCompile(s.re)); err == nil || ctx.Err() != nil {
					break
				}
				time.Sleep(time.Duration(try+1) * time.Second)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				last = err
			}
			if s.name != "" {
				r = r[:min(len(r), 1)]
			}
			for k := range r {
				r[k].Group = s.group
				if s.name != "" {
					r[k].Name = fmt.Sprintf(s.name, r[k].Name)
				} else {
					r[k].Name = strings.ReplaceAll(r[k].Name, "_", " ")
				}
			}
			res[i] = r
		})
	}
	wg.Wait()
	out := []Remote{}
	for _, r := range res {
		out = append(out, r...)
	}
	if len(out) == 0 && last != nil {
		return nil, fmt.Errorf("cannot read the list of %s: %w", strings.TrimPrefix(base, "https://"), last)
	}
	return out, nil
}

// files lists the matching files of a folder, the newest first.
func files(ctx context.Context, base, dir string, re *regexp.Regexp) ([]Remote, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/list/?path="+url.QueryEscape(dir), nil)
	if err != nil {
		return nil, err
	}
	r, err := client.Do(q)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode == http.StatusNotFound { // the mirror does not have this system
		return nil, nil
	}
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	var l struct {
		Entries []struct {
			Name, Type, SHA256 string
			Size               int64
		}
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&l); err != nil {
		return nil, err
	}
	var c []Remote
	for _, e := range l.Entries {
		// A file without a checksum cannot be verified, so it is not offered.
		if m := re.FindStringSubmatch(e.Name); m != nil && len(e.SHA256) == 64 {
			c = append(c, Remote{ID: dir + "/" + e.Name, Name: m[1], File: e.Name, Size: e.Size, SHA256: e.SHA256, base: base})
		}
	}
	sort.Slice(c, func(i, j int) bool { return newer(c[i].Name, c[j].Name) })
	return c, nil
}
