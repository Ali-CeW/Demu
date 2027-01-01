// Package ops runs the actions that write to disks, behind safety checks.
package ops

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"olfe.tr/disksentinel-pro/internal/osinst"
	"olfe.tr/disksentinel-pro/internal/pve"
	"olfe.tr/disksentinel-pro/internal/rate"
	"olfe.tr/disksentinel-pro/internal/raw"
)

// SmartDisk holds the fields used from the disk record of the health engine.
type SmartDisk struct {
	Index    int    `json:"index"`
	Key      string `json:"key"`
	Model    string `json:"model"`
	Serial   string `json:"serial"`
	Size     int64  `json:"sizeBytes"`
	IsSystem bool   `json:"isSystem"`
	Hidden   bool   `json:"hidden"`
	Health   int    `json:"health"`
	Status   string `json:"status"`
	Bus      string `json:"busType"`
}

// Plan is the state that the UI shows before an action.
type Plan struct {
	Smart     SmartDisk  `json:"smart"`
	Disk      *raw.Disk  `json:"disk"`
	Protected string     `json:"protected"`
	Internal  bool       `json:"internal"`
	Confirm   string     `json:"confirm"`
	Bus       string     `json:"bus"`
	Job       *JobStatus `json:"job"`
}

// Request is the action confirmed by the user.
type Request struct {
	Key         string       `json:"key"`
	Fingerprint string       `json:"fingerprint"`
	Confirm     string       `json:"confirm"`
	InternalOK  bool         `json:"internalOk"`
	Action      string       `json:"action"` // delete, clean, zero, format, pve, os
	Offset      int64        `json:"offset"`
	FS          string       `json:"fs"`
	Label       string       `json:"label"`
	VerifyFull  bool         `json:"verifyFull"`
	ISO         string       `json:"iso"`
	PVE         *pve.Options `json:"pve"`

	OS *osinst.Options `json:"os"`

	image   *osinst.Image
	edition *osinst.Edition
}

// JobStatus describes a running or finished job.
type JobStatus struct {
	Key      string    `json:"key"`
	Title    string    `json:"title"`
	Phase    string    `json:"phase"`
	Percent  float64   `json:"percent"`
	Detail   string    `json:"detail"`
	Steps    []string  `json:"steps"`   // all phases of the job, in order
	Step     int       `json:"step"`    // the running one
	Speed    float64   `json:"speed"`   // bytes per second written to the disk
	Written  int64     `json:"written"` // bytes written to the disk so far
	Done     int64     `json:"done"`    // bytes of this phase, when it counts bytes
	Total    int64     `json:"total"`
	Left     int64     `json:"left"` // seconds until this phase ends, -1: unknown
	Log      []string  `json:"log"`
	State    string    `json:"state"` // running, done, failed, canceled
	Message  string    `json:"message"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished"`
}

type job struct {
	mu     sync.Mutex
	s      JobStatus
	cancel context.CancelFunc
	device string // whose write counter is shown
	action string
	since  time.Time // start of the phase
	before int64     // Written at the start of the phase
	meter  rate.Meter
}

func (j *job) set(f func(*JobStatus)) { j.mu.Lock(); f(&j.s); j.mu.Unlock() }
func (j *job) status() JobStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := j.s
	s.Log = append([]string{}, j.s.Log...)
	return s
}
func (j *job) phase(p string) {
	j.mu.Lock()
	j.s.Phase, j.s.Percent, j.s.Detail, j.s.Done, j.s.Total, j.s.Left = p, -1, "", 0, 0, -1
	j.since, j.before, j.meter = time.Now(), j.s.Written, rate.Meter{}
	if i := slices.Index(j.s.Steps, p); i >= 0 {
		j.s.Step = i
	}
	j.mu.Unlock()
}
func (j *job) bytes(done, total int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if total > 0 {
		j.s.Percent = float64(done) * 100 / float64(total)
	}
	j.s.Done, j.s.Total = done, total
	j.s.Speed = j.meter.Add(time.Now(), done)
	j.s.Left = rate.Left(total-done, j.s.Speed)
}

const (
	stepPartition = "Partitioning the disk"
	stepCopy      = "Copying the system to the disk"
)

// watch reads the write counter of the disk while the job runs. It works the
// same way for every installer, also for those in the virtual machine.
func (j *job) watch(ctx context.Context) {
	var m rate.Meter
	var last int64
	start := int64(-1)
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		n, err := raw.Written(j.device)
		if err == nil {
			if start < 0 || n < last {
				start = n - j.status().Written
			}
			last = n
			speed := m.Add(time.Now(), n)
			j.mu.Lock()
			s := &j.s
			s.Written = n - start
			if s.Total == 0 {
				s.Speed = speed
				s.Left = -1
				if el := time.Since(j.since); s.Percent >= 2 && el > 4*time.Second {
					s.Left = int64(el.Seconds() * (100 - s.Percent) / s.Percent)
				}
			}
			// The Linux installers do not say when they start copying.
			copies := s.Phase == stepPartition && slices.Contains(s.Steps, stepCopy) && s.Written-j.before > 200e6
			j.mu.Unlock()
			if copies {
				j.phase(stepCopy)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// steps lists the phases of a request, so that the window can show what is
// done and what is still to come.
func steps(r *Request) []string {
	const prepare, del, check = "Preparing the installation system", "Deleting the partitions", "Checking the installation"
	switch {
	case r.Action == "format":
		return []string{del, fmt.Sprintf("Formatting as %s", r.FS)}
	case r.Action == "zero":
		return []string{del, "Writing zeros to the whole disk", "Checking by reading"}
	case r.Action == "pve":
		return []string{prepare, "Preparing the Proxmox ISO", "Checking the disk again", del, "Installing Proxmox", check}
	case r.Action == "os" && r.edition != nil:
		l := []string{del, "Opening the Windows ISO", stepPartition, "Copying Windows to the disk"}
		if r.OS.Clean > osinst.LevelNone {
			l = append(l, "Removing unneeded apps")
		}
		if r.OS.Clean >= osinst.LevelStandard {
			l = append(l, "Removing extra parts of Windows")
		}
		return append(l, "Writing settings", "Preparing startup")
	case r.Action == "os":
		l := []string{prepare, del, "Starting the installer", stepPartition, stepCopy}
		if r.image.Kind == "debian" {
			l = append(l, "Adding hardware drivers")
		}
		l = append(l, "Adding UEFI boot")
		if r.OS.Clean > osinst.LevelNone {
			l = append(l, "Removing unneeded packages")
		}
		return append(l, "Shutting down", check)
	}
	return nil // one step only
}

// Manager runs the jobs.
type Manager struct {
	Disks   func() ([]SmartDisk, error) // including hidden ones, not cached
	QEMU    func() (string, error)      // prepares the QEMU folder
	WorkDir string
	Attach  func(*os.Process) // ties the process to the lifetime of the app

	mu       sync.Mutex
	jobs     map[string]*job
	edMu     sync.Mutex
	editions map[string][]osinst.Edition
}

const ps = `System32\WindowsPowerShell\v1.0\powershell.exe`

func powershell(ctx context.Context, script string) (string, error) {
	script = "$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; [Console]::OutputEncoding=[Text.Encoding]::UTF8; try { " + script + " } catch { [Console]::Error.WriteLine('OLFE:' + $_.Exception.Message); exit 1 }"
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), ps), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", base64.StdEncoding.EncodeToString(b))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		m := errb.String()
		if _, a, ok := strings.Cut(m, "OLFE:"); ok {
			m = a
		}
		if m = strings.TrimSpace(m); m == "" {
			m = err.Error()
		}
		return "", errors.New(m)
	}
	return strings.TrimSpace(out.String()), nil
}

type osDisk struct {
	Boot, System, Clustered, Offline, ReadOnly bool
	Bus                                        string
}

func osInfo(n int) (*osDisk, error) {
	ctx, c := context.WithTimeout(context.Background(), 40*time.Second)
	defer c()
	out, err := powershell(ctx, fmt.Sprintf(`$d=Get-Disk -Number %d; [pscustomobject]@{Boot=[bool]$d.IsBoot;System=[bool]$d.IsSystem;Clustered=[bool]$d.IsClustered;Offline=[bool]$d.IsOffline;ReadOnly=[bool]$d.IsReadOnly;Bus=[string]$d.BusType} | ConvertTo-Json -Compress`, n))
	if err != nil {
		return nil, err
	}
	var o osDisk
	return &o, json.Unmarshal([]byte(out), &o)
}

// pageFiles returns the paths of the active page files.
func pageFiles() []string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Memory Management`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	v, _, _ := k.GetStringsValue("ExistingPageFiles")
	for i := range v {
		v[i] = strings.TrimPrefix(v[i], `\??\`)
	}
	return v
}

// confirmWord is what the user types to confirm: the last 4 characters of the
// serial number, or ERASE if the disk reports none.
func confirmWord(d SmartDisk) string {
	r := []rune(strings.TrimSpace(d.Serial))
	if len(r) < 4 {
		return "ERASE"
	}
	return string(r[len(r)-4:])
}

// Plan reads the disk again and decides whether it may be changed.
func (m *Manager) Plan(key string) (*Plan, error) {
	if key == "" {
		return nil, errors.New("the disk key is missing")
	}
	all, err := m.Disks()
	if err != nil {
		return nil, err
	}
	var found []SmartDisk
	for _, d := range all {
		if d.Key == key {
			found = append(found, d)
		}
	}
	if len(found) == 0 {
		return nil, errors.New("the disk is no longer connected")
	}
	if len(found) > 1 {
		return nil, errors.New("several disks report the same identity; connect only one of them to avoid a mix-up")
	}
	s := found[0]
	p := &Plan{Smart: s, Confirm: confirmWord(s), Bus: s.Bus}
	if j := m.job(key); j != nil {
		st := j.status()
		p.Job = &st
		if st.State == "running" {
			p.Protected = "An action is running on this disk."
			return p, nil
		}
	}
	if p.Disk, err = raw.Inspect(s.Index); err != nil {
		return nil, err
	}
	o, err := osInfo(s.Index)
	if err != nil {
		p.Protected = fmt.Sprintf("Windows did not report the role of this disk, locked for safety: %s", err)
		return p, nil
	}
	p.Bus, p.Internal = o.Bus, o.Bus != "USB"
	exe, _ := os.Executable()
	used, err := raw.DisksOf(append(pageFiles(), os.Getenv("SystemRoot"), exe, m.WorkDir)...)
	switch {
	case err != nil:
		p.Protected = "The system disk could not be determined, locked for safety."
	case s.IsSystem || o.Boot || o.System:
		p.Protected = "This is the Windows system or boot disk."
	case used[s.Index] != "":
		p.Protected = fmt.Sprintf("Windows or this program runs from this disk (%s).", used[s.Index])
	case s.Hidden:
		p.Protected = "This disk is hidden. Show it in the list again before you change it."
	case o.Clustered:
		p.Protected = "The disk belongs to a cluster."
	case p.Disk.Pooled:
		p.Protected = "The disk is part of Storage Spaces or a dynamic disk group."
	case p.Disk.Size != s.Size:
		p.Protected = "The disk has changed, refresh the list."
	}
	return p, nil
}

func (m *Manager) job(key string) *job { m.mu.Lock(); defer m.mu.Unlock(); return m.jobs[key] }

// Jobs returns the state of all jobs.
func (m *Manager) Jobs() []JobStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []JobStatus{}
	for _, j := range m.jobs {
		out = append(out, j.status())
	}
	return out
}

// Running counts the running jobs; with installOnly only the installations.
func (m *Manager) Running(installOnly bool) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, j := range m.jobs {
		if j.status().State == "running" && (!installOnly || j.action == "pve" || j.action == "os" || j.action == "iso") {
			n++
		}
	}
	return n
}

// Cancel stops a running job and removes a finished one from the list.
func (m *Manager) Cancel(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.jobs[key]; j != nil {
		if j.status().State == "running" {
			j.cancel()
		} else {
			delete(m.jobs, key)
		}
	}
}

// StopAll stops the running jobs and waits for their own cleanup, which for
// example gives the disk back to Windows.
func (m *Manager) StopAll(wait time.Duration) {
	m.mu.Lock()
	for _, j := range m.jobs {
		j.cancel()
	}
	m.mu.Unlock()
	for end := time.Now().Add(wait); m.Running(false) > 0 && time.Now().Before(end); {
		time.Sleep(100 * time.Millisecond)
	}
}

var (
	titles  = map[string]string{"delete": "Delete partition", "clean": "Delete all partitions", "zero": "Erase the whole disk", "format": "Format for Windows", "pve": "Proxmox VE installation", "os": "System installation"}
	reLabel = regexp.MustCompile(`^[\p{L}\p{N} _-]{0,11}$`)
)

// check verifies the request against the current state.
func (m *Manager) check(r *Request) (*Plan, error) {
	p, err := m.Plan(r.Key)
	if err != nil {
		return nil, err
	}
	if p.Protected != "" {
		return nil, errors.New(p.Protected)
	}
	if p.Disk.Fingerprint != r.Fingerprint {
		return nil, errors.New("the content of the disk changed after you looked at it; close the window and open it again")
	}
	if p.Internal && !r.InternalOK {
		return nil, errors.New("the disk is not connected by USB; tick the box to continue")
	}
	if !strings.EqualFold(strings.TrimSpace(r.Confirm), p.Confirm) {
		return nil, errors.New("the confirmation code is wrong")
	}
	return p, nil
}

// Start verifies and starts a confirmed job.
func (m *Manager) Start(r Request) error {
	if titles[r.Action] == "" {
		return errors.New("unknown action")
	}
	switch r.Action {
	case "format":
		if r.FS != "NTFS" && r.FS != "exFAT" {
			return errors.New("the file system must be NTFS or exFAT")
		}
		if r.Label = strings.TrimSpace(r.Label); !reLabel.MatchString(r.Label) {
			return errors.New("the drive name can have up to 11 letters, digits, spaces, - or _")
		}
	case "pve":
		if r.PVE == nil {
			return errors.New("the installation settings are missing")
		}
		if err := r.PVE.Validate(); err != nil {
			return err
		}
		if _, err := pve.CheckISO(r.ISO); err != nil {
			return err
		}
		if m.Running(true) > 0 {
			return errors.New("another installation is running; wait until it is finished")
		}
	case "os":
		if r.OS == nil {
			return errors.New("the installation settings are missing")
		}
		var err error
		if r.image, err = osinst.Identify(r.ISO); err != nil {
			return err
		}
		if err := r.OS.Validate(r.image.Kind); err != nil {
			return err
		}
		if r.image.Kind == "windows" {
			l, err := m.Editions(context.Background(), r.ISO)
			if err != nil {
				return err
			}
			for i := range l {
				if l[i].Index == r.OS.Edition {
					r.edition = &l[i]
				}
			}
			if r.edition == nil {
				return errors.New("the ISO does not contain the chosen Windows edition")
			}
			if strings.HasPrefix(r.edition.Edition, "Core") { // Windows Home has no Remote Desktop server
				r.OS.RDP = false
			}
		}
		if m.Running(true) > 0 {
			return errors.New("another installation is running; wait until it is finished")
		}
	}
	p, err := m.check(&r)
	if err != nil {
		return err
	}
	if r.Action == "pve" || r.Action == "os" {
		if p.Disk.Removable {
			return errors.New("a system cannot be installed on a USB stick or memory card; use a dock, a USB drive or a SATA/SAS disk")
		}
		least := int64(16e9)
		if r.edition != nil {
			least = max(32e9, r.edition.Size+15e9)
		}
		if p.Disk.Size < least {
			return fmt.Errorf("this system needs a disk of at least %d GB", least/1e9)
		}
		if r.edition != nil && r.OS.BIOS && p.Disk.Size > 2<<40 {
			return errors.New("legacy BIOS cannot start from disks larger than 2 TB; choose UEFI")
		}
		if on, err := raw.DisksOf(r.ISO); err != nil || on[p.Disk.Number] != "" {
			return errors.New("the ISO file is on the disk that will be erased; copy it somewhere else")
		}
	}
	if r.Action == "delete" {
		ok := false
		for _, x := range p.Disk.Partitions {
			ok = ok || x.Offset == r.Offset
		}
		if !ok {
			return errors.New("partition not found")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{cancel: cancel, device: raw.Path(p.Disk.Number), action: r.Action}
	title := titles[r.Action]
	if r.edition != nil {
		title = fmt.Sprintf("%s installation", r.edition.Name)
	} else if r.image != nil {
		title = fmt.Sprintf("%s installation", r.image.Name)
	}
	j.s = JobStatus{Key: r.Key, Title: title, State: "running", Phase: "Preparing", Percent: -1, Left: -1, Started: time.Now(), Log: []string{}, Steps: steps(&r)}
	j.since = time.Now()
	m.mu.Lock()
	if m.jobs == nil {
		m.jobs = map[string]*job{}
	}
	if o := m.jobs[r.Key]; o != nil && o.status().State == "running" {
		m.mu.Unlock()
		cancel()
		return errors.New("an action is already running on this disk")
	}
	m.jobs[r.Key] = j
	m.mu.Unlock()
	go func() {
		defer cancel()
		go j.watch(ctx)
		msg, err := m.run(ctx, j, &r, p)
		j.set(func(s *JobStatus) {
			s.Finished = time.Now()
			switch {
			case err == nil:
				s.State, s.Message, s.Percent = "done", msg, 100
			case errors.Is(err, context.Canceled):
				s.State, s.Message = "canceled", "The action was stopped. The disk may be incomplete; erase it or install again."
			default:
				s.State, s.Message = "failed", err.Error()
			}
		})
	}()
	return nil
}

func refresh(n int) {
	_, _ = powershell(context.Background(), fmt.Sprintf("Update-Disk -Number %d", n))
}

func clean(d *raw.Disk) error {
	s, err := raw.Begin(d)
	if err != nil {
		return err
	}
	err = s.Clean()
	s.Close()
	refresh(d.Number)
	return err
}

// writable makes an offline or read-only disk writable.
func writable(ctx context.Context, n int) error {
	o, err := osInfo(n)
	if err != nil {
		return err
	}
	if o.Offline {
		if _, err := powershell(ctx, fmt.Sprintf("Set-Disk -Number %d -IsOffline $false", n)); err != nil {
			return fmt.Errorf("cannot bring the disk online: %w", err)
		}
	}
	if o.ReadOnly {
		if _, err := powershell(ctx, fmt.Sprintf("Set-Disk -Number %d -IsReadOnly $false", n)); err != nil {
			return fmt.Errorf("cannot remove the write protection: %w", err)
		}
	}
	return nil
}

func (m *Manager) run(ctx context.Context, j *job, r *Request, p *Plan) (string, error) {
	d, n := p.Disk, p.Disk.Number
	var prep *pve.Prepared
	var lin *osinst.Linux
	var qemu string
	if r.Action == "os" && r.edition == nil {
		var err error
		j.phase("Preparing the installation system")
		if qemu, err = m.QEMU(); err != nil {
			return "", err
		}
		if lin, err = osinst.PrepareLinux(r.image, m.WorkDir, r.OS); err != nil {
			return "", err
		}
		defer lin.Remove()
	}
	if r.Action == "pve" {
		// The long preparation is done before the disk is touched.
		var err error
		j.phase("Preparing the installation system")
		if qemu, err = m.QEMU(); err != nil {
			return "", err
		}
		j.phase("Preparing the Proxmox ISO")
		prep, err = pve.Prepare(ctx, r.ISO, m.WorkDir, r.PVE, j.bytes)
		if err != nil {
			return "", err
		}
		defer prep.Remove()
		j.phase("Checking the disk again")
		all, err := m.Disks()
		if err != nil {
			return "", err
		}
		same := 0
		for _, x := range all {
			if x.Key == r.Key && x.Index == n && x.Size == d.Size {
				same++
			}
		}
		if now, err := raw.Inspect(n); err != nil || same != 1 || now.Fingerprint != d.Fingerprint {
			return "", errors.New("the disk changed or was unplugged during the preparation; nothing was erased")
		}
	}
	if err := writable(ctx, n); err != nil {
		return "", err
	}
	switch r.Action {
	case "delete":
		j.phase("Deleting the partition")
		if _, err := powershell(ctx, fmt.Sprintf("$p=@(Get-Partition -DiskNumber %d | Where-Object { $_.Offset -eq %d }); if($p.Count -ne 1){throw 'partition not found'}; $p[0] | Remove-Partition -Confirm:$false", n, r.Offset)); err != nil {
			return "", err
		}
		now, err := raw.Inspect(n)
		if err != nil {
			return "", err
		}
		for _, x := range now.Partitions {
			if x.Offset == r.Offset {
				return "", errors.New("Windows did not delete the partition")
			}
		}
		return "The partition was deleted.", nil
	case "clean":
		j.phase("Deleting the partitions")
		if err := clean(d); err != nil {
			return "", err
		}
		return "All partitions were deleted, the disk is empty.", empty(n)
	case "zero":
		s, err := raw.Begin(d)
		if err != nil {
			return "", err
		}
		defer s.Close()
		j.phase("Deleting the partitions")
		if err := s.Clean(); err != nil {
			return "", err
		}
		j.phase("Writing zeros to the whole disk")
		if err := s.ZeroAll(ctx, j.bytes); err != nil {
			return "", err
		}
		j.phase("Checking by reading")
		if err := s.VerifyZero(ctx, r.VerifyFull, func(a, b int64) { j.set(func(s *JobStatus) { s.Percent = float64(a) * 100 / float64(b) }) }); err != nil {
			return "", err
		}
		if r.VerifyFull {
			return "The whole disk was erased and verified by reading all of it.", nil
		}
		return "The whole disk was erased and verified by reading 400 places.", nil
	case "format":
		j.phase("Deleting the partitions")
		if err := clean(d); err != nil {
			return "", err
		}
		j.phase(fmt.Sprintf("Formatting as %s", r.FS))
		out, err := powershell(ctx, fmt.Sprintf(`if((Get-Disk -Number %[1]d).PartitionStyle -eq 'RAW'){Initialize-Disk -Number %[1]d -PartitionStyle GPT}; $p=New-Partition -DiskNumber %[1]d -UseMaximumSize -AssignDriveLetter; $null=$p | Format-Volume -FileSystem %[2]s -NewFileSystemLabel '%[3]s' -Confirm:$false; (Get-Partition -DiskNumber %[1]d | Where-Object Offset -eq $p.Offset).DriveLetter`, n, r.FS, r.Label))
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("The disk is ready as drive %s: (%s).", strings.Trim(out, "\x00 "), r.FS), nil
	case "pve":
		j.phase("Deleting the partitions")
		if err := clean(d); err != nil {
			return "", err
		}
		// While the disk is offline, Windows cannot mount the new partitions and
		// block writes during the installation.
		if _, err := powershell(ctx, fmt.Sprintf("Set-Disk -Number %d -IsOffline $true", n)); err != nil {
			return "", fmt.Errorf("cannot detach the disk from Windows for the installation: %w", err)
		}
		online := func() {
			_, _ = powershell(context.Background(), fmt.Sprintf("Set-Disk -Number %d -IsOffline $false; Set-Disk -Number %d -IsReadOnly $false", n, n))
		}
		j.phase("Installing Proxmox")
		err := prep.Install(ctx, qemu, raw.Path(n), d.SectorSize, m.Attach, func(pct float64, line string) {
			j.set(func(s *JobStatus) {
				if pct >= 0 {
					s.Percent, s.Detail = pct, line
					return
				}
				if s.Log = append(s.Log, line); len(s.Log) > 60 {
					s.Log = s.Log[len(s.Log)-60:]
				}
			})
		})
		online()
		if err != nil {
			return "", err
		}
		j.phase("Checking the installation")
		refresh(n)
		now, err := raw.Inspect(n)
		if err != nil {
			return "", err
		}
		var efi, lvm bool
		for _, x := range now.Partitions {
			efi, lvm = efi || x.Type == raw.TypeEFI, lvm || x.Type == raw.TypeLVM
		}
		if !efi || !lvm {
			return "", errors.New("the installer finished but the expected Proxmox partitions are not on the disk")
		}
		ip, _, _ := strings.Cut(r.PVE.CIDR, "/")
		return fmt.Sprintf("Proxmox VE is installed. Put the disk into the server; after it has started, open https://%s:8006", ip), nil
	}
	if r.Action == "os" {
		return m.install(ctx, j, r, d, lin, qemu)
	}
	return "", errors.New("unknown action")
}

// Editions reads the Windows editions of an ISO and remembers them.
func (m *Manager) Editions(ctx context.Context, iso string) ([]osinst.Edition, error) {
	m.edMu.Lock()
	defer m.edMu.Unlock()
	st, err := os.Stat(iso)
	if err != nil {
		return nil, err
	}
	k := fmt.Sprint(iso, st.Size(), st.ModTime())
	if l := m.editions[k]; l != nil {
		return l, nil
	}
	l, err := osinst.Editions(ctx, iso, m.WorkDir)
	if err == nil {
		if m.editions == nil {
			m.editions = map[string][]osinst.Edition{}
		}
		m.editions[k] = l
	}
	return l, err
}

// BuildISO makes cleaned Windows images. It needs no disk, so the job has the
// fixed key ISOKey.
func (m *Manager) BuildISO(o osinst.ISOOptions) error {
	if m.Running(true) > 0 {
		return errors.New("another installation is running; wait until it is finished")
	}
	l, err := m.Editions(context.Background(), o.ISO)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(l, func(e osinst.Edition) bool { return e.Index == o.Edition })
	if i < 0 {
		return errors.New("the ISO does not contain the chosen Windows edition")
	}
	e := l[i]
	files, err := o.Files(&e)
	if err != nil {
		return err
	}
	for _, f := range files {
		if strings.EqualFold(f.Path, o.ISO) {
			return errors.New("the new ISO file would replace the one it is made from")
		}
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return err
	}
	st, err := os.Stat(o.ISO)
	if err != nil {
		return err
	}
	// Unpacked Windows, the working image and the files for the ISO.
	if !room(m.WorkDir, e.Size+3*st.Size()) {
		return fmt.Errorf("there is not enough free space in %s, choose another folder", m.WorkDir)
	}
	if !room(o.Dir, int64(len(files))*st.Size()) {
		return fmt.Errorf("there is not enough free space in %s, choose another folder", o.Dir)
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{cancel: cancel, device: `\\.\` + filepath.VolumeName(m.WorkDir), action: "iso", since: time.Now()}
	stp := []string{"Opening the Windows ISO", "Copying the files of the ISO", "Taking the edition out of the image"}
	if slices.Max(o.Levels) > osinst.LevelNone {
		stp = append(stp, "Removing unneeded apps")
	}
	if slices.Max(o.Levels) >= osinst.LevelAggressive {
		stp = append(stp, "Removing extra parts of Windows")
	}
	stp = append(stp, "Writing settings", "Saving the image", "Making the image smaller", "Writing the ISO file", "Checking the ISO file")
	j.s = JobStatus{Key: ISOKey, Title: fmt.Sprintf("%s ISO", e.Name), State: "running", Phase: "Preparing", Percent: -1, Left: -1, Started: time.Now(), Log: []string{}, Steps: stp}
	m.mu.Lock()
	if m.jobs == nil {
		m.jobs = map[string]*job{}
	}
	if old := m.jobs[ISOKey]; old != nil && old.status().State == "running" {
		m.mu.Unlock()
		cancel()
		return errors.New("another installation is running; wait until it is finished")
	}
	m.jobs[ISOKey] = j
	m.mu.Unlock()
	go func() {
		defer cancel()
		go j.watch(ctx)
		var warn []string
		made, err := osinst.CleanISO(ctx, &o, &e, m.WorkDir, m.Attach, j.phase, func(p float64) { j.set(func(s *JobStatus) { s.Percent = p }) }, j.line, func(t string) { warn = append(warn, t) })
		j.set(func(s *JobStatus) {
			s.Finished = time.Now()
			switch {
			case err == nil:
				var names []string
				for _, f := range made {
					names = append(names, filepath.Base(f.Path))
				}
				s.State, s.Percent, s.Message = "done", 100, fmt.Sprintf("Saved in %s: %s", o.Dir, strings.Join(names, ", "))
				if len(warn) > 0 {
					s.Message += "\n" + warn[0]
				}
			case errors.Is(err, context.Canceled):
				s.State, s.Message = "canceled", "No ISO file was made."
			default:
				s.State, s.Message = "failed", err.Error()
			}
		})
	}()
	return nil
}

// ISOKey is the key of the job that makes ISO files.
const ISOKey = "iso"

func room(dir string, need int64) bool {
	var free uint64
	p, err := windows.UTF16PtrFromString(dir)
	return err != nil || windows.GetDiskFreeSpaceEx(p, &free, nil, nil) != nil || free > uint64(need)
}

func (j *job) line(l string) {
	j.set(func(s *JobStatus) {
		if s.Log = append(s.Log, l); len(s.Log) > 60 {
			s.Log = s.Log[len(s.Log)-60:]
		}
	})
}

func setOffline(ctx context.Context, n int, off bool) error {
	if off {
		_, err := powershell(ctx, fmt.Sprintf("Set-Disk -Number %d -IsOffline $true", n))
		return err
	}
	_, err := powershell(ctx, fmt.Sprintf("Set-Disk -Number %d -IsOffline $false; Set-Disk -Number %d -IsReadOnly $false", n, n))
	return err
}

func (m *Manager) install(ctx context.Context, j *job, r *Request, d *raw.Disk, lin *osinst.Linux, qemu string) (string, error) {
	n := d.Number
	j.phase("Deleting the partitions")
	if err := clean(d); err != nil {
		return "", err
	}
	if r.edition != nil {
		var warn []string
		if err := osinst.InstallWindows(ctx, r.ISO, m.WorkDir, n, d.Size, r.OS, r.edition, m.Attach, j.phase,
			func(p float64) { j.set(func(s *JobStatus) { s.Percent = p }) }, j.line, func(t string) { warn = append(warn, t) }); err != nil {
			return "", err
		}
		fw := "UEFI"
		if r.OS.BIOS {
			fw = "legacy BIOS (CSM)"
		}
		user := r.OS.User
		if r.edition.Server {
			user = "Administrator"
		}
		msg := fmt.Sprintf("%s is installed. Put the disk into the computer and start it in %s mode. At the first start it sets itself up and restarts a few times, do not switch it off. User name: %s.", r.edition.Name, fw, user)
		if len(warn) > 0 {
			msg += " Note: " + strings.Join(warn, " ")
		}
		if r.OS.RDP {
			msg += "\nRemote Desktop is on."
		}
		return msg, nil
	}
	// While the disk is offline, Windows cannot mount the new partitions during the installation.
	if err := setOffline(ctx, n, true); err != nil {
		return "", fmt.Errorf("cannot detach the disk from Windows for the installation: %w", err)
	}
	j.phase("Starting the installer")
	err := lin.Install(ctx, qemu, "file.driver=host_device,file.filename="+raw.Path(n), d.SectorSize, m.Attach, j.phase, func(l string) {
		j.line(l)
		if r := []rune(l); len(r) > 90 {
			l = string(r[:90]) + "…"
		}
		j.set(func(s *JobStatus) { s.Detail = l })
	})
	_ = setOffline(context.Background(), n, false)
	if err != nil {
		return "", err
	}
	j.phase("Checking the installation")
	refresh(n)
	now, err := raw.Inspect(n)
	if err != nil {
		return "", err
	}
	var efi bool
	for _, x := range now.Partitions {
		efi = efi || x.Type == raw.TypeEFI
	}
	if !efi || len(now.Partitions) < 3 {
		return "", errors.New("the installer finished but the expected partitions are not on the disk")
	}
	ssh := ""
	if r.OS.SSH {
		ssh = "\nSSH is on."
	}
	if r.OS.Static {
		ip, _, _ := strings.Cut(r.OS.CIDR, "/")
		return fmt.Sprintf("%s is installed. Put the disk into the computer and start it. Its address is %s. User name: %s.", r.image.Name, ip, r.OS.User) + ssh, nil
	}
	return fmt.Sprintf("%s is installed. Put the disk into the computer and start it. It gets its address from your router (DHCP). User name: %s.", r.image.Name, r.OS.User) + ssh, nil
}

func empty(n int) error {
	d, err := raw.Inspect(n)
	if err != nil {
		return err
	}
	if len(d.Partitions) != 0 {
		return errors.New("the disk still shows partitions after the deletion")
	}
	return nil
}
