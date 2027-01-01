package niimbot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"olfe.tr/disksentinel-pro/internal/printers"
)

const (
	connectLimit = 45 * time.Second
	printLimit   = 20 * time.Minute
)

// JobStatus is the progress of the running or last job.
type JobStatus struct {
	Running bool   `json:"running"`
	Page    int    `json:"page"`
	Total   int    `json:"total"`
	Error   string `json:"error"`
}

// Status is what the interface shows about the printer.
type Status struct {
	Connected  bool          `json:"connected"`
	Connecting bool          `json:"connecting"`
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Kind       string        `json:"kind"`
	Info       printers.Info `json:"info"`
	Job        JobStatus     `json:"job"`
	Error      string        `json:"error"` // why the last connection failed
}

// ScanResult holds the printers found by all backends and what went wrong.
type ScanResult struct {
	Devices  []printers.Device `json:"devices"`
	Warnings []string          `json:"warnings"`
}

// Manager keeps the chosen printer and runs one job at a time on any backend.
// It is safe for concurrent use.
type Manager struct {
	path     string
	backends []printers.Backend
	restore  sync.Once
	op       chan struct{} // held while connecting or printing

	mu         sync.Mutex
	set        Settings
	seen       map[string]printers.Device
	notes      []string // manual printers that could not be restored
	be         printers.Backend
	dev        printers.Device // the connected printer, or the last one tried
	info       printers.Info
	connected  bool
	connecting bool
	job        JobStatus
	lastErr    string
	stop       context.CancelFunc // ends the running operation
}

// NewManager loads the settings from path. oldConfig is the config.json of the
// old program, used for defaults while path does not exist; it may be empty.
func NewManager(path, oldConfig string, backends ...printers.Backend) (*Manager, error) {
	set, err := loadSettings(path, oldConfig)
	if err != nil {
		return nil, err
	}
	return &Manager{path: path, backends: backends, op: make(chan struct{}, 1),
		set: set, seen: map[string]printers.Device{}}, nil
}

// Settings returns the stored settings.
func (m *Manager) Settings() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.set
	s.Manual = slices.Clone(s.Manual)
	if s.Manual == nil {
		s.Manual = []Manual{}
	}
	return s
}

// update changes the settings and stores them, or leaves them as they were.
func (m *Manager) update(change func(*Settings) error) (Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.set
	s.Manual = slices.Clone(s.Manual)
	if err := change(&s); err != nil {
		return m.set, err
	}
	if err := s.check(); err != nil {
		return m.set, err
	}
	if err := s.save(m.path); err != nil {
		return m.set, err
	}
	m.set = s
	return s, nil
}

// prepare tells the backends about the remembered manual printers, once.
func (m *Manager) prepare() {
	m.restore.Do(func() {
		for _, p := range m.Settings().Manual {
			if _, err := m.add(p.Address, p.Language); err != nil {
				m.mu.Lock()
				m.notes = append(m.notes, err.Error())
				m.mu.Unlock()
			}
		}
	})
}

// add asks the backends that take manual printers, in order.
func (m *Manager) add(address, language string) (printers.Device, error) {
	err := errors.New("printers cannot be added by hand")
	for _, b := range m.backends {
		if a, ok := b.(printers.Adder); ok {
			var d printers.Device
			if d, err = a.Add(address, language); err == nil {
				return d, nil
			}
		}
	}
	return printers.Device{}, err
}

// Add remembers a printer entered by hand.
func (m *Manager) Add(address, language string) (printers.Device, error) {
	address, language = strings.TrimSpace(address), strings.TrimSpace(language)
	if address == "" {
		return printers.Device{}, errors.New("the printer address is missing")
	}
	if len(address) > 300 || len(language) > 50 {
		return printers.Device{}, errors.New("a value is too long")
	}
	m.prepare()
	d, err := m.add(address, language)
	if err != nil {
		return d, err
	}
	_, err = m.update(func(s *Settings) error {
		s.Manual = slices.DeleteFunc(s.Manual, func(p Manual) bool { return p.ID == d.ID })
		if len(s.Manual) >= maxManual {
			return errors.New("there are too many printers in the list")
		}
		s.Manual = append(s.Manual, Manual{Device: d, Address: address, Language: language})
		return nil
	})
	return d, err
}

// Remove forgets a printer entered by hand.
func (m *Manager) Remove(ctx context.Context, id string) error {
	m.prepare()
	if !slices.ContainsFunc(m.Settings().Manual, func(p Manual) bool { return p.ID == id }) {
		return ErrUnknownPrinter
	}
	if m.Status().ID == id {
		m.Disconnect(ctx)
	}
	_, err := m.update(func(s *Settings) error {
		s.Manual = slices.DeleteFunc(s.Manual, func(p Manual) bool { return p.ID == id })
		if s.ID == id {
			s.ID, s.Name = "", ""
		}
		return nil
	})
	if err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.seen, id)
	if m.dev.ID == id {
		m.dev, m.info, m.lastErr = printers.Device{}, printers.Info{}, ""
	}
	m.mu.Unlock()
	if r, ok := m.owner(id).(printers.Remover); ok {
		r.Remove(id)
	}
	return nil
}

func (m *Manager) owner(id string) printers.Backend {
	for _, b := range m.backends {
		if b.Owns(id) {
			return b
		}
	}
	return nil
}

// Scan asks all backends at once for d and merges what they find. A backend
// that fails or hangs only adds a warning.
func (m *Manager) Scan(ctx context.Context, d time.Duration) ScanResult {
	m.prepare()
	ctx, stop := context.WithTimeout(ctx, d)
	defer stop()
	type answer struct {
		devices []printers.Device
		err     error
	}
	answers := make([]chan answer, len(m.backends))
	for i, b := range m.backends {
		answers[i] = make(chan answer, 1)
		go func() {
			devices, err := b.Scan(ctx)
			answers[i] <- answer{devices, err}
		}()
	}
	res := ScanResult{Devices: []printers.Device{}, Warnings: []string{}}
	grace := time.NewTimer(d + 4*time.Second)
	defer grace.Stop()
	late := false
	byID := map[string]bool{}
	for _, c := range answers {
		var a answer
		if late {
			select {
			case a = <-c:
			default:
				a.err = errors.New("a printer search did not finish in time")
			}
		} else {
			select {
			case a = <-c:
			case <-grace.C:
				late = true
				a.err = errors.New("a printer search did not finish in time")
			}
		}
		res.Warnings = append(res.Warnings, messages(a.err)...)
		for _, p := range a.devices {
			if p.ID != "" && !byID[p.ID] {
				byID[p.ID] = true
				res.Devices = append(res.Devices, p)
			}
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.set.Manual {
		if !byID[p.ID] {
			byID[p.ID] = true
			res.Devices = append(res.Devices, p.Device)
		}
	}
	if m.connected && !byID[m.dev.ID] {
		// A connected printer does not advertise, so the scan misses it.
		d := m.dev
		d.Likely = true
		res.Devices = append(res.Devices, d)
	}
	for _, p := range res.Devices {
		if len(m.seen) > 1000 {
			clear(m.seen)
		}
		m.seen[p.ID] = p
	}
	res.Warnings = append(res.Warnings, m.notes...)
	slices.SortStableFunc(res.Devices, func(a, b printers.Device) int {
		if a.Likely != b.Likely {
			if a.Likely {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return res
}

// messages splits joined errors into one text each.
func messages(err error) []string {
	if err == nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return nil
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []string
		for _, e := range j.Unwrap() {
			out = append(out, messages(e)...)
		}
		return out
	}
	return []string{err.Error()}
}

// Status returns the current state without asking the printer.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refresh()
	s := Status{Connected: m.connected, Connecting: m.connecting, ID: m.dev.ID, Name: m.dev.Name,
		Kind: m.dev.Kind, Info: m.info, Job: m.job, Error: m.lastErr}
	if s.ID == "" {
		s.ID, s.Name = m.set.ID, m.set.Name
	}
	return s
}

// refresh takes over live data from the backend. The caller holds mu.
func (m *Manager) refresh() {
	if !m.connected {
		return
	}
	if i, ok := m.be.(printers.Informer); ok {
		info, up := i.Info(m.dev.ID)
		if !up {
			m.connected = false
			return
		}
		m.info = info
	}
}

// begin waits for its turn. Nothing waits behind a running print job.
func (m *Manager) begin(ctx context.Context, limit time.Duration) (context.Context, func(), error) {
	select {
	case m.op <- struct{}{}:
	default:
		m.mu.Lock()
		printing := m.job.Running
		m.mu.Unlock()
		if printing {
			return nil, nil, ErrBusy
		}
		select {
		case m.op <- struct{}{}:
		case <-ctx.Done():
			return nil, nil, ErrBusy
		}
	}
	ctx, stop := context.WithTimeout(ctx, limit)
	m.mu.Lock()
	m.stop = stop
	m.mu.Unlock()
	return ctx, func() {
		stop()
		m.mu.Lock()
		m.stop = nil
		m.mu.Unlock()
		<-m.op
	}, nil
}

// Connect opens a printer from a scan result and remembers it.
func (m *Manager) Connect(ctx context.Context, id string) error {
	m.prepare()
	if m.owner(id) == nil {
		return ErrUnknownPrinter
	}
	ctx, done, err := m.begin(ctx, connectLimit)
	if err != nil {
		return err
	}
	defer done()
	return m.connect(ctx, id)
}

// device returns what is known about an id. The caller holds mu.
func (m *Manager) device(id string) printers.Device {
	if d, ok := m.seen[id]; ok {
		return d
	}
	for _, p := range m.set.Manual {
		if p.ID == id {
			return p.Device
		}
	}
	d := printers.Device{ID: id}
	if m.set.ID == id {
		d.Name = m.set.Name
	}
	if kind, _, ok := strings.Cut(id, ":"); ok {
		d.Kind = kind
	}
	return d
}

// connect does the work of Connect. The caller holds op.
func (m *Manager) connect(ctx context.Context, id string) error {
	be := m.owner(id)
	if be == nil {
		return ErrUnknownPrinter
	}
	m.mu.Lock()
	m.refresh()
	if m.connected && m.dev.ID == id {
		m.mu.Unlock()
		return nil
	}
	oldBe, oldID := m.be, m.dev.ID
	wasConnected := m.connected
	m.be, m.dev, m.info = be, m.device(id), printers.Info{}
	m.connected, m.connecting, m.lastErr = false, true, ""
	m.mu.Unlock()

	if wasConnected {
		oldBe.Disconnect(oldID)
	}
	info, err := be.Connect(ctx, id)
	switch {
	case errors.Is(err, context.Canceled):
		err = errors.New("connecting was cancelled")
	case errors.Is(err, context.DeadlineExceeded):
		err = errors.New("the printer did not answer in time")
	}

	m.mu.Lock()
	m.connecting = false
	if err != nil {
		m.lastErr = err.Error()
		m.mu.Unlock()
		return err
	}
	m.connected, m.info = true, info
	if m.dev.Name == "" {
		m.dev.Name = info.Model
	}
	if m.dev.Model == "" {
		m.dev.Model = info.Model
	}
	name, same := m.dev.Name, m.set.ID == id && m.set.Name == m.dev.Name
	m.mu.Unlock()
	if !same {
		_, err = m.update(func(s *Settings) error { s.ID, s.Name = id, name; return nil })
	}
	return err
}

// Cancel stops the running print job.
func (m *Manager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job.Running && m.stop != nil {
		m.stop()
	}
}

// Disconnect ends whatever is running and closes the connection.
func (m *Manager) Disconnect(ctx context.Context) {
	m.mu.Lock()
	if m.stop != nil {
		m.stop()
	}
	m.mu.Unlock()
	t := time.NewTimer(8 * time.Second)
	defer t.Stop()
	select {
	case m.op <- struct{}{}:
		defer func() { <-m.op }()
	case <-t.C: // close the connection under the hanging operation
	case <-ctx.Done():
	}
	m.mu.Lock()
	be, id := m.be, m.dev.ID
	m.connected, m.lastErr = false, ""
	m.mu.Unlock()
	if be != nil {
		be.Disconnect(id)
	}
}

// Close disconnects before the program ends.
func (m *Manager) Close() {
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	m.Disconnect(ctx)
}

// Print sends a job to the remembered printer and returns when it is done. It
// connects when needed. Zero values for copies, density and label type mean the
// stored ones.
func (m *Manager) Print(ctx context.Context, job printers.Job) error {
	m.prepare()
	set := m.Settings()
	if job.Copies == 0 {
		job.Copies = set.Copies
	}
	if job.Density == 0 {
		job.Density = set.Density
	}
	if job.LabelType == 0 {
		job.LabelType = set.LabelType
	}
	if job.Image == nil || job.Image.Bounds().Empty() {
		return errors.New("the label picture is missing")
	}
	if err := checkSize(job.WidthMm, job.HeightMm); err != nil {
		return err
	}
	if err := checkOptions(job.Copies, job.Density, job.LabelType, job.Rotate, job.OffsetXMm, job.OffsetYMm); err != nil {
		return err
	}
	if set.ID == "" {
		return ErrNoSelection
	}
	be := m.owner(set.ID)
	if be == nil {
		return ErrUnknownPrinter
	}
	ctx, done, err := m.begin(ctx, printLimit)
	if err != nil {
		return err
	}
	defer done()
	m.mu.Lock()
	m.job = JobStatus{Running: true, Total: job.Copies}
	m.mu.Unlock()

	first, stop := context.WithTimeout(ctx, connectLimit)
	err = m.connect(first, set.ID)
	stop()
	if ctx.Err() != nil {
		err = ErrCancelled
	}
	if err == nil {
		err = m.run(ctx, be, set.ID, job)
	}
	m.mu.Lock()
	m.job.Running = false
	if err != nil {
		m.job.Error = err.Error()
	}
	m.mu.Unlock()
	return err
}

func (m *Manager) run(ctx context.Context, be printers.Backend, id string, job printers.Job) error {
	err := be.Print(ctx, id, job, func(page, total int) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.job.Running {
			m.job.Page, m.job.Total = page, total
		}
	})
	if err != nil && errors.Is(ctx.Err(), context.Canceled) {
		return ErrCancelled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("printing took longer than %d minutes", int(printLimit.Minutes()))
	}
	return err
}
