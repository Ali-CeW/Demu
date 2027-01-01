package health

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxDisks  = 64
	cacheTime = 15 * time.Second
)

// volumeInfo tells which disks hold drive letters and Windows.
type volumeInfo struct {
	letters map[int][]string
	system  map[int]bool
}

// probeJob reads one disk in the background. A disk that hangs keeps its job,
// so no second one is started for it.
type probeJob struct {
	done     chan struct{}
	mu       sync.Mutex
	disk     *Disk // basics first, then the full result
	finished time.Time
	late     bool // missed a deadline before
}

func (j *probeJob) ready() bool {
	select {
	case <-j.done:
		return true
	default:
		return false
	}
}

func (j *probeJob) publish(d Disk) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.disk = &d
}

func (d *Disk) sameAs(o *Disk) bool {
	return d.Index == o.Index && d.Model == o.Model && d.Serial == o.Serial && d.Firmware == o.Firmware && d.SizeBytes == o.SizeBytes
}

// Service reads the disks and keeps the hidden list.
type Service struct {
	// Quiet reports that an installation is running. Disks that are already known
	// are then recognised by their identity and keep their last values, so that no
	// health command disturbs the disk or its dock. New disks are read as usual.
	Quiet func() bool

	store    *Store
	elevated bool
	hostname string

	// replaced by tests
	probe   func(index int, publish func(Disk) bool) (Disk, bool)
	volumes func() (volumeInfo, error)
	timeout time.Duration

	mu     sync.Mutex
	last   *Snapshot     // without hidden marks
	flight chan struct{} // closed when the running collection ends

	// used only by the running collection
	jobs    [maxDisks]*probeJob
	volJob  chan volumeResult
	lastVol *volumeInfo
}

type volumeResult struct {
	info volumeInfo
	err  error
}

// New opens the engine. An empty path means the default config file.
func New(configPath string) (*Service, error) {
	if configPath == "" {
		configPath = DefaultConfigPath()
	}
	if st, err := os.Stat(configPath); err == nil && st.IsDir() {
		return nil, fmt.Errorf("settings path is a folder: %s", configPath)
	}
	host, _ := os.Hostname()
	return &Service{store: &Store{path: configPath}, hostname: host, elevated: isElevated(),
		probe: probeDisk, volumes: readVolumes, timeout: 20 * time.Second}, nil
}

// Store gives access to the config file shared with other packages.
func (s *Service) Store() *Store { return s.store }

// Snapshot returns the state of all disks. With refresh the cache is skipped.
// Hidden disks are left out unless all is set.
func (s *Service) Snapshot(ctx context.Context, all, refresh bool) Snapshot {
	s.mu.Lock()
	if s.last == nil || refresh || time.Since(s.last.Time) > cacheTime {
		if s.flight == nil {
			done := make(chan struct{})
			s.flight = done
			go func() {
				snap := s.collect()
				s.mu.Lock()
				s.last, s.flight = &snap, nil
				s.mu.Unlock()
				close(done)
			}()
		}
		wait := s.flight
		s.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
		}
		s.mu.Lock()
	}
	out := Snapshot{Hostname: s.hostname, Elevated: s.elevated, Time: time.Now()}
	if s.last != nil {
		out = *s.last
	}
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		out.Errors = append(slices.Clone(out.Errors), "Reading the disks was interrupted")
	}

	hidden, err := s.store.Hidden()
	if err != nil {
		out.Errors = append(slices.Clone(out.Errors), err.Error())
	}
	disks := make([]Disk, 0, len(out.Disks))
	for _, d := range out.Disks {
		for _, h := range hidden {
			if d.knownAs(h.Key) {
				d.Hidden, d.HiddenNote = true, h.Note
				break
			}
		}
		if all || !d.Hidden {
			disks = append(disks, d)
		}
	}
	out.Disks = disks
	return out
}

func (d *Disk) knownAs(key string) bool {
	return key != "" && (d.Key == key || slices.Contains(d.aliases, key))
}

func (s *Service) collect() Snapshot {
	snap := Snapshot{Hostname: s.hostname, Elevated: s.elevated, Time: time.Now(), Disks: []Disk{}}
	if s.volJob == nil {
		c := make(chan volumeResult, 1)
		s.volJob = c
		go func() {
			v, err := s.volumes()
			c <- volumeResult{v, err}
		}()
	}
	var known []Disk
	if s.Quiet != nil && s.Quiet() {
		s.mu.Lock()
		if s.last != nil {
			known = s.last.Disks
		}
		s.mu.Unlock()
	}
	for i := range s.jobs {
		if j := s.jobs[i]; j != nil {
			// Still running, or a slow disk that finished after the last deadline:
			// its result is used once.
			if !j.ready() || time.Since(j.finished) < cacheTime {
				continue
			}
		}
		j := &probeJob{done: make(chan struct{})}
		s.jobs[i] = j
		go func() {
			defer close(j.done)
			defer func() { // one odd disk must not end the program, its basics stay listed
				if recover() != nil {
					j.finished = time.Now()
					if j.disk != nil {
						setSmartError(j.disk, errNoData)
					}
				}
			}()
			var before *Disk
			d, ok := s.probe(i, func(d Disk) bool {
				if n := slices.IndexFunc(known, func(k Disk) bool { return k.sameAs(&d) }); n >= 0 {
					before = &known[n]
					d = *before
				}
				j.publish(d)
				return before == nil
			})
			if before != nil {
				d, ok = *before, true
			}
			j.mu.Lock()
			defer j.mu.Unlock()
			j.disk, j.finished = nil, time.Now()
			if ok {
				j.disk = &d
			}
		}()
	}

	deadline := time.After(s.timeout)
	expired := false
	for i, j := range s.jobs {
		limit := deadline
		if j.late && !expired { // known to be stuck, do not wait long again
			limit = time.After(min(time.Second, s.timeout))
		}
		ok := j.ready()
		if !ok && !expired {
			select {
			case <-j.done:
				ok = true
			case <-limit:
				expired = !j.late
			}
		}
		j.mu.Lock()
		if j.disk != nil {
			d := *j.disk
			if !ok {
				setSmartError(&d, errTimeout)
			}
			snap.Disks = append(snap.Disks, d)
		}
		j.mu.Unlock()
		if ok {
			s.jobs[i] = nil
		} else {
			j.late = true
		}
	}

	select {
	case r := <-s.volJob:
		s.volJob = nil
		if len(r.info.system) == 0 {
			if s.lastVol != nil {
				r.info.system = s.lastVol.system
			}
			if r.err == nil {
				r.err = errNoData
			}
		}
		if r.err != nil {
			snap.Errors = append(snap.Errors, fmt.Sprintf("Drive letters could not be read: %v", r.err))
		}
		s.lastVol = &r.info
	case <-time.After(3 * time.Second):
		snap.Errors = append(snap.Errors, fmt.Sprintf("Drive letters could not be read: %v", errTimeout))
	}
	for i := range snap.Disks {
		d := &snap.Disks[i]
		// Without this information every disk counts as the Windows disk, so
		// that nothing can be erased by mistake.
		d.IsSystem = s.lastVol == nil || len(s.lastVol.system) == 0 || s.lastVol.system[d.Index]
		if s.lastVol != nil {
			d.DriveLetters = s.lastVol.letters[d.Index]
		}
	}
	assignKeys(snap.Disks)
	return snap
}

// assignKeys gives each disk a unique key. Docks may report one serial for
// all slots; then the disk number is added, and empty slots never take the
// plain serial away from a real disk.
func assignKeys(disks []Disk) {
	base := func(d *Disk) string {
		if d.Serial != "" {
			return d.Serial
		}
		return fmt.Sprintf("%s|%d", d.Model, d.SizeBytes)
	}
	real, total := map[string]int{}, map[string]int{}
	for i := range disks {
		k := base(&disks[i])
		total[k]++
		if disks[i].SizeBytes > 0 {
			real[k]++
		}
	}
	for i := range disks {
		d := &disks[i]
		k := base(d)
		d.Key = k
		if total[k] > 1 && (d.SizeBytes == 0 || real[k] > 1) {
			d.Key = fmt.Sprintf("%s#%d", k, d.Index)
		}
	}
}

func (s *Service) find(key string) *Disk {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last != nil {
		for i := range s.last.Disks {
			if d := s.last.Disks[i]; d.Key == key {
				return &d
			}
		}
	}
	return nil
}

var errNoKey = errors.New("disk key is missing")

// Hide puts a disk on the hidden list or changes its note.
func (s *Service) Hide(key, note string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errNoKey
	}
	h := HiddenDisk{Key: key, Note: strings.TrimSpace(note), AddedAt: time.Now()}
	if d := s.find(key); d != nil {
		h.Serial, h.Model = d.Serial, d.Model
	}
	return s.store.hide(h)
}

// Unhide removes a disk from the hidden list.
func (s *Service) Unhide(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errNoKey
	}
	d := s.find(key)
	return s.store.unhide(func(k string) bool { return k == key || d != nil && d.knownAs(k) })
}

// Handler serves /api/disks, /api/hidden, /api/hide and /api/unhide.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/disks", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		writeJSON(w, http.StatusOK, s.Snapshot(r.Context(), q.Get("all") == "1", q.Get("refresh") == "1"))
	})
	mux.HandleFunc("GET /api/hidden", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.store.Hidden()
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, list)
	})
	change := func(f func(key, note string) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var in struct{ Key, Note string }
			err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in)
			if err != nil {
				err = fmt.Errorf("invalid request: %w", err)
			} else {
				err = f(in.Key, in.Note)
			}
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"ok": "1"})
		}
	}
	mux.HandleFunc("POST /api/hide", change(s.Hide))
	mux.HandleFunc("POST /api/unhide", change(func(key, _ string) error { return s.Unhide(key) }))
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
