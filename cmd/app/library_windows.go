package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"olfe.tr/demu/internal/fetch"
	"olfe.tr/demu/internal/osinst"
	"olfe.tr/demu/internal/rate"
	"olfe.tr/demu/internal/raw"
)

// library manages the installation images on this computer and on the mirror.
type library struct {
	path string // settings file
	def  string // download folder when nothing else is chosen

	mu  sync.Mutex
	set struct {
		Dir   string   `json:"dir"`
		Files []string `json:"files"`
	}
	known map[string]*osinst.Image // path and date -> what the file is
	dl    map[string]*download
	cat   []osinst.Remote
	turn  chan struct{} // held by the download that is running
}

type download struct {
	Done    int64  `json:"done"`
	Checked int64  `json:"checked"`
	Total   int64  `json:"total"`
	Waiting bool   `json:"waiting"`
	Speed   int64  `json:"speed"` // bytes per second from the server
	Write   int64  `json:"write"` // bytes per second to the drive
	Left    int64  `json:"left"`  // seconds, -1: unknown
	Running bool   `json:"running"`
	Error   string `json:"error"`
	cancel  context.CancelFunc
	ended   time.Time // only after an error
}

func newLibrary(path, def string) *library {
	l := &library{path: path, def: def, known: map[string]*osinst.Image{}, dl: map[string]*download{}, turn: make(chan struct{}, 1)}
	if b, err := os.ReadFile(l.path); err == nil {
		_ = json.Unmarshal(b, &l.set)
	}
	return l
}

func (l *library) save() error {
	if err := writeJSONFile(l.path, l.set); err != nil {
		return fmt.Errorf("cannot save the settings: %w", err)
	}
	return nil
}

// folders finds the OlfeISO folder on every fixed or external drive.
func folders() []string {
	var out []string
	m, _ := windows.GetLogicalDrives()
	for i := range 26 {
		if m&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, _ := windows.UTF16PtrFromString(root)
		if t := windows.GetDriveType(p); t != windows.DRIVE_FIXED && t != windows.DRIVE_REMOVABLE {
			continue
		}
		if st, err := os.Stat(root + "OlfeISO"); err == nil && st.IsDir() {
			out = append(out, root+"OlfeISO")
		}
	}
	return out
}

func (l *library) dir() string {
	if st, err := os.Stat(l.set.Dir); l.set.Dir != "" && err == nil && st.IsDir() {
		return l.set.Dir
	}
	if f := folders(); len(f) > 0 {
		return f[0]
	}
	return l.def
}

// folder is where downloads go.
func (l *library) folder() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.dir()
}

func (l *library) forgetCatalog() {
	l.mu.Lock()
	l.cat = nil
	l.mu.Unlock()
}

func isoFiles(dir string, depth int) []string {
	var out []string
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		p := filepath.Join(dir, e.Name())
		if e.IsDir() && depth > 0 {
			out = append(out, isoFiles(p, depth-1)...)
		} else if !e.IsDir() && strings.EqualFold(filepath.Ext(p), ".iso") {
			out = append(out, p)
		}
	}
	return out
}

// list finds the images that can be installed. Unknown files are skipped.
func (l *library) list(exeDir string) []*osinst.Image {
	l.mu.Lock()
	defer l.mu.Unlock()
	home, _ := os.UserHomeDir()
	dirs := append([]string{l.dir(), exeDir, filepath.Join(exeDir, "iso"), filepath.Join(home, "Downloads")}, folders()...)
	files := append([]string{}, l.set.Files...)
	// Subfolders of the image folders count as well, such as Normal and Debloat.
	deep := append(folders(), l.dir())
	for _, d := range dirs {
		depth := 0
		if slices.Contains(deep, d) {
			depth = 2
		}
		files = append(files, isoFiles(d, depth)...)
	}
	out, seen := []*osinst.Image{}, map[string]bool{}
	for _, f := range files {
		k := strings.ToLower(filepath.Clean(f))
		st, err := os.Stat(f)
		if seen[k] || err != nil {
			continue
		}
		seen[k] = true
		id := k + st.ModTime().String()
		im, ok := l.known[id]
		if !ok {
			im, _ = osinst.Identify(f)
			l.known[id] = im
		}
		if im != nil {
			out = append(out, im)
		}
	}
	return out
}

func (l *library) catalog(ctx context.Context) ([]osinst.Remote, error) {
	l.mu.Lock()
	c := l.cat
	l.mu.Unlock()
	if c != nil {
		return c, nil
	}
	c, err := osinst.Catalog(ctx)
	if err == nil {
		l.mu.Lock()
		l.cat = c
		l.mu.Unlock()
	}
	return c, err
}

func (l *library) downloads() map[string]download {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]download{}
	for k, d := range l.dl {
		out[k] = *d
	}
	return out
}

func (l *library) start(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var r *osinst.Remote
	for i := range l.cat {
		if l.cat[i].ID == id {
			r = &l.cat[i]
		}
	}
	if r == nil {
		return errors.New("this system is not in the list of the mirror")
	}
	if d := l.dl[id]; d != nil && d.Running {
		return errors.New("this file is already being downloaded")
	}
	dir := l.dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	need := uint64(r.Size) + 1<<30
	for _, d := range l.dl {
		if d.Running {
			need += uint64(d.Total - d.Done) // not on the disk yet
		}
	}
	var free uint64
	p, _ := windows.UTF16PtrFromString(dir)
	if windows.GetDiskFreeSpaceEx(p, &free, nil, nil) == nil && free < need {
		return fmt.Errorf("there is not enough free space in %s, choose another folder", dir)
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &download{Running: true, Waiting: true, Left: -1, Total: r.Size, cancel: cancel}
	l.dl[id] = d
	url, sum, dst := r.URL(), r.SHA256, filepath.Join(dir, r.File)
	// Some files on the mirror have no version in their name and would collide.
	if strings.Contains(id, "/windows-server/") {
		dst = filepath.Join(dir, strings.ReplaceAll(r.Name, " ", "_")+"_EVAL.iso")
	}
	go func() {
		// One file at a time: several at once make a hard disk jump back and
		// forth, and all of them together take much longer.
		err := context.Canceled
		select {
		case <-ctx.Done():
		case l.turn <- struct{}{}:
			l.mu.Lock()
			d.Waiting = false
			l.mu.Unlock()
			go l.watch(ctx, d, filepath.VolumeName(dir))
			err = fetch.File(ctx, url, dst, sum, func(done, checked, total int64) {
				l.mu.Lock()
				d.Done, d.Checked, d.Total = max(d.Done, done), max(d.Checked, checked), total
				l.mu.Unlock()
			})
			<-l.turn
		}
		cancel()
		l.mu.Lock()
		defer l.mu.Unlock()
		d.Running = false
		if errors.Is(err, context.Canceled) {
			delete(l.dl, id)
		} else if err != nil {
			d.Error, d.ended = err.Error(), time.Now()
		}
	}()
	return nil
}

// watch measures the speed of a running download until ctx ends.
func (l *library) watch(ctx context.Context, d *download, drive string) {
	var load, check, write rate.Meter
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		now := time.Now()
		n, err := raw.Written(`\\.\` + drive)
		l.mu.Lock()
		if err == nil {
			d.Write = int64(write.Add(now, n))
		}
		a, b := load.Add(now, d.Done), check.Add(now, d.Checked)
		d.Speed, d.Left = int64(a), rate.Left(d.Total-d.Done, a)
		if d.Done >= d.Total {
			d.Left = rate.Left(d.Total-d.Checked, b)
		}
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (l *library) stop(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := l.dl[id]; d != nil && d.cancel != nil {
		d.cancel()
	}
}

// failed tells whether a download ended with an error since t.
func (l *library) failed(t time.Time) bool {
	for _, d := range l.downloads() {
		if !d.Running && d.Error != "" && d.ended.After(t) {
			return true
		}
	}
	return false
}

func (l *library) busy() bool {
	for _, d := range l.downloads() {
		if d.Running {
			return true
		}
	}
	return false
}

// pick opens the file or folder dialog of Windows.
func pick(folder bool) (string, error) {
	q := func(s string) string { return "'" + strings.ReplaceAll(tr(s), "'", "''") + "'" }
	s := `$d=New-Object Windows.Forms.OpenFileDialog; $d.Title=` + q("Choose an installation ISO") + `; $d.Filter='ISO (*.iso)|*.iso'; if($d.ShowDialog($o) -eq 'OK'){$d.FileName}`
	if folder {
		s = `$d=New-Object Windows.Forms.FolderBrowserDialog; $d.Description=` + q("Choose the folder for downloaded ISO files") + `; if($d.ShowDialog($o) -eq 'OK'){$d.SelectedPath}`
	}
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-STA", "-Command",
		`[Console]::OutputEncoding=[Text.Encoding]::UTF8; Add-Type -AssemblyName System.Windows.Forms; $o=New-Object Windows.Forms.Form -Property @{TopMost=$true;ShowInTaskbar=$false;Opacity=0;StartPosition='CenterScreen'}; $o.Show(); $o.Activate(); `+s+`; $o.Close()`)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	b, err := c.Output()
	return strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff")), err
}

func (l *library) add(path string) (*osinst.Image, error) {
	im, err := osinst.Identify(path)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.set.Files {
		if strings.EqualFold(f, path) {
			return im, nil
		}
	}
	l.set.Files = append(l.set.Files, path)
	return im, l.save()
}

func (l *library) setDir(d string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.set.Dir = d
	return l.save()
}
