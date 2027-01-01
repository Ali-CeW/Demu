package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"olfe.tr/demu/internal/ops"
	"olfe.tr/demu/internal/usb"
)

// eject removes the device of a disk safely. A dock leaves with all its disks;
// then it only returns their names, until the user has agreed with all.
func (a *app) eject(key string, all bool) ([]string, error) {
	list, err := a.disks()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(d ops.SmartDisk) bool { return d.Key == key })
	if i < 0 {
		return nil, errors.New("disk not found; it may have been unplugged")
	}
	nums, err := usb.Together(list[i].Index)
	if err != nil {
		return nil, err
	}
	others := []string{}
	for _, d := range list {
		if !slices.Contains(nums, d.Index) {
			continue
		}
		if d.IsSystem {
			return nil, errors.New("Windows runs from this disk")
		}
		if slices.ContainsFunc(a.mgr.Jobs(), func(j ops.JobStatus) bool { return j.Key == d.Key && j.State == "running" }) {
			return nil, errors.New("an action is still running on this disk or on another one in the same dock")
		}
		if d.Key != key && d.Size > 0 {
			others = append(others, strings.TrimSpace(d.Model+" "+d.Serial))
		}
	}
	if len(others) > 0 && !all {
		return others, nil
	}
	return nil, usb.Eject(list[i].Index)
}

// power switches the computer off after the work, if the user asked for it.
type power struct {
	mu    sync.Mutex
	since time.Time // when the user asked; zero: stay on
	end   time.Time // when the computer goes off; zero: still working
}

const lastMinute = time.Minute

// step is called every second and tells whether to switch off now. When
// something failed, the computer stays on, so that the user sees what happened.
func (p *power) step(now time.Time, busy, failed bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.since.IsZero():
	case failed:
		p.since, p.end = time.Time{}, time.Time{}
	case busy:
		p.end = time.Time{}
	case p.end.IsZero():
		p.end = now.Add(lastMinute)
	case !now.Before(p.end):
		p.since, p.end = time.Time{}, time.Time{}
		return true
	}
	return false
}

func (p *power) set(on bool) {
	p.mu.Lock()
	p.since, p.end = time.Time{}, time.Time{}
	if on {
		p.since = time.Now()
	}
	p.mu.Unlock()
}

// status tells whether the computer will be switched off, and in how many
// seconds; -1 while the work is still running.
func (p *power) status() (on bool, left int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.end.IsZero() {
		return !p.since.IsZero(), -1
	}
	return true, max(0, int(time.Until(p.end).Seconds()+.5))
}

// failed tells whether something ended without success since t.
func (a *app) failed(t time.Time) bool {
	return slices.ContainsFunc(a.mgr.Jobs(), func(j ops.JobStatus) bool {
		return j.State != "running" && j.State != "done" && j.Finished.After(t)
	}) || a.lib.failed(t)
}

func (a *app) busy() bool { return a.mgr.Running(false) > 0 || a.lib.busy() }

var execState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// watchPower also keeps the computer from falling asleep in the middle of the work.
func (a *app) watchPower() {
	for now := range time.Tick(time.Second) {
		busy := a.busy()
		if busy {
			execState.Call(1) // ES_SYSTEM_REQUIRED: starts the idle time of Windows again
		}
		a.power.mu.Lock()
		since := a.power.since
		a.power.mu.Unlock()
		if a.power.step(now, busy, !since.IsZero() && a.failed(since)) {
			a.off()
		}
	}
}

// switchOff lets Windows shut down without force: a program with unsaved work can still stop it.
func switchOff() {
	c := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "shutdown.exe"), "/s", "/t", "0")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	_ = c.Run()
}
