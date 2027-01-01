// Demu: a desktop window for checking, erasing and installing disks.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"olfe.tr/demu/internal/health"
	"olfe.tr/demu/internal/labels"
	"olfe.tr/demu/internal/niimbot"
	"olfe.tr/demu/internal/ops"
	"olfe.tr/demu/internal/osinst"
	"olfe.tr/demu/internal/sysprint"
)

const appName = "Demu"

// version is set by the release build with -ldflags "-X main.version=…".
var version = "3.0.0"

func msgBox(text string, flags uint32) int32 {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(appName)
	r, _ := windows.MessageBox(0, t, c, flags|windows.MB_SETFOREGROUND)
	return r
}

func fatal(err error) {
	if os.Getenv("OLFE_HEADLESS") != "" {
		fmt.Fprintln(os.Stderr, err)
	} else {
		msgBox(trError(err), windows.MB_ICONERROR)
	}
	os.Exit(1)
}

// workDir creates a fresh folder that only administrators can write to, because
// programs are started from it with administrator rights.
func workDir(prefix string) (string, error) {
	root := filepath.Join(os.Getenv("SystemRoot"), "Temp")
	sddl := "O:BAD:P(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)"
	if !windows.GetCurrentProcessToken().IsElevated() {
		root, sddl = os.TempDir(), ""
	}
	// Folders of runs that did not end cleanly. Only one instance runs at a
	// time, so they cannot be in use.
	old, _ := filepath.Glob(filepath.Join(root, prefix+"????????????????"))
	for _, d := range old {
		osinst.Detach(d)
		_ = os.RemoveAll(d)
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	dir := filepath.Join(root, prefix+hex.EncodeToString(b))
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	var sa *windows.SecurityAttributes
	if sddl != "" {
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err != nil {
			return "", err
		}
		sa = &windows.SecurityAttributes{SecurityDescriptor: sd}
		sa.Length = uint32(unsafe.Sizeof(*sa))
	}
	return dir, windows.CreateDirectory(p, sa)
}

// killOnExit ties child processes to the life of this process.
func killOnExit() (func(*os.Process), error) {
	j, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	var li windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	li.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(j, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&li)), uint32(unsafe.Sizeof(li))); err != nil {
		return nil, err
	}
	return func(p *os.Process) {
		h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.Pid))
		if err == nil {
			_ = windows.AssignProcessToJobObject(j, h)
			windows.CloseHandle(h)
		}
	}, nil
}

type app struct {
	token   string
	host    string
	exeDir  string
	health  *health.Service
	mgr     *ops.Manager
	lib     *library
	printer *niimbot.Manager
	labels  *labels.Store
	set     *settings
	power   power
	off     func() // switches the computer off

	mu   sync.Mutex
	hwnd windows.HWND
}

// disks is the list the operations trust: complete, hidden disks included, never cached.
func (a *app) disks() ([]ops.SmartDisk, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	s := a.health.Snapshot(ctx, true, true)
	if len(s.Disks) == 0 && len(s.Errors) > 0 {
		return nil, fmt.Errorf("cannot read the disk list: %s", s.Errors[0])
	}
	out := make([]ops.SmartDisk, len(s.Disks))
	for i, d := range s.Disks {
		out[i] = ops.SmartDisk{Index: d.Index, Key: d.Key, Model: d.Model, Serial: d.Serial, Size: d.SizeBytes,
			IsSystem: d.IsSystem, Hidden: d.Hidden, Health: d.Health, Status: d.Status, Bus: d.BusType}
	}
	return out, nil
}

func main() {
	// Settings of older versions stay valid: config.json next to the program wins.
	exe, err := os.Executable()
	if err != nil {
		fatal(err)
	}
	a := &app{exeDir: filepath.Dir(exe)}
	data := a.exeDir
	if _, err := os.Stat(filepath.Join(data, "config.json")); err != nil {
		data = filepath.Join(os.Getenv("ProgramData"), "OlfeDiskSentinel")
	}
	headless := os.Getenv("OLFE_HEADLESS") // for tests only: host:port
	if d := os.Getenv("OLFE_DATA"); headless != "" && d != "" {
		data = d
	}
	a.set = openSettings(filepath.Join(data, "app.json"))
	setLanguage(a.set.get().Language)

	mutex, prefix := `Global\OlfeDiskSentinelPro`, "OlfeDS-"
	if headless != "" { // a test must not disturb the program of the user
		mutex, prefix = mutex+"Test", "OlfeDT-"
	}
	name, _ := windows.UTF16PtrFromString(mutex)
	if _, err := windows.CreateMutex(nil, false, name); errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		if headless == "" && showRunning() {
			return
		}
		fatal(errors.New("the program is already open"))
	}
	dir, err := workDir(prefix)
	if err != nil {
		fatal(fmt.Errorf("cannot create the working folder: %w", err))
	}
	attach, err := killOnExit()
	if err != nil {
		fatal(err)
	}
	cfg := filepath.Join(data, "config.json")
	if a.health, err = health.New(cfg); err != nil {
		fatal(err)
	}
	if a.printer, err = niimbot.NewManager(filepath.Join(data, "printer.json"), cfg, niimbot.NewBackend(), sysprint.NewSystem(), sysprint.NewRaw()); err != nil {
		fatal(err)
	}
	if a.labels, err = labels.Open(filepath.Join(data, "labels")); err != nil {
		fatal(err)
	}
	a.lib = newLibrary(filepath.Join(data, "iso.json"), filepath.Join(data, "iso"))

	var qmu sync.Mutex
	qDir, qReady := filepath.Join(dir, "qemu"), false
	a.mgr = &ops.Manager{Disks: a.disks, WorkDir: dir, Attach: attach, QEMU: func() (string, error) {
		qmu.Lock()
		defer qmu.Unlock()
		if !qReady {
			if err := unzip(qemuZip, qDir); err != nil {
				return "", fmt.Errorf("cannot unpack the installation engine: %w", err)
			}
			qReady = true
		}
		return qDir, nil
	}}

	a.health.Quiet = func() bool { return a.mgr.Running(true) > 0 }

	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		fatal(err)
	}
	a.token = hex.EncodeToString(b)
	addr := "127.0.0.1:0"
	if headless != "" {
		addr = headless
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		fatal(err)
	}
	a.host = l.Addr().String()
	start := "http://" + a.host + "/?t=" + a.token
	srv := &http.Server{Handler: a.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(l) }()
	a.off = switchOff
	if headless != "" {
		a.off = func() { fmt.Println("switch off") } // a test must not do it
	}
	go a.watchPower()

	cleanup := func() {
		a.mgr.StopAll(15 * time.Second)
		a.printer.Close()
		_ = os.RemoveAll(dir)
	}
	if headless != "" {
		fmt.Println(start)
		_, _ = io.Copy(io.Discard, os.Stdin) // ends when stdin is closed
		cleanup()
		return
	}
	// WebView2 gives up the administrator rights, so it cannot use dir and would
	// show an error. Its data lives in the folder of the user.
	local, err := os.UserCacheDir()
	if err != nil {
		fatal(err)
	}
	webDir := filepath.Join(local, "OlfeDiskSentinel", "web")
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		fatal(fmt.Errorf("cannot create the window folder: %w", err))
	}
	for {
		w := webview2.NewWithOptions(webview2.WebViewOptions{AutoFocus: true, DataPath: webDir, WindowOptions: webview2.WindowOptions{Title: appName, Width: 1440, Height: 900, IconId: 2, Center: true}})
		if w == nil {
			u, _ := windows.UTF16PtrFromString(start)
			verb, _ := windows.UTF16PtrFromString("open")
			_ = windows.ShellExecute(0, verb, u, nil, nil, windows.SW_SHOWNORMAL)
			msgBox(tr("WebView2 is missing on this computer, so the program was opened in your browser.")+"\n\n"+tr("Press OK here when you have finished."), windows.MB_ICONINFORMATION)
		} else {
			w.SetSize(900, 600, webview2.HintMin)
			a.mu.Lock()
			a.hwnd = windows.HWND(uintptr(w.Window()))
			a.mu.Unlock()
			a.paintTitle()
			w.Navigate(start)
			w.Run()
			a.mu.Lock()
			a.hwnd = 0
			a.mu.Unlock()
			w.Destroy()
		}
		msg := ""
		if a.mgr.Running(false) > 0 {
			msg = tr("A disk is still being worked on. If you leave now, it stays unfinished.")
		} else if a.lib.busy() {
			msg = tr("A download is still running. If you leave now, it is cancelled.")
		}
		if msg == "" || msgBox(msg+"\n\n"+tr("Leave anyway?"), windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2) == 6 {
			break
		}
	}
	cleanup()
}

var (
	user32      = windows.NewLazySystemDLL("user32.dll")
	dwmapi      = windows.NewLazySystemDLL("dwmapi.dll")
	findWindow  = user32.NewProc("FindWindowW")
	showWindow  = user32.NewProc("ShowWindow")
	foreground  = user32.NewProc("SetForegroundWindow")
	isIconic    = user32.NewProc("IsIconic")
	dwmSetValue = dwmapi.NewProc("DwmSetWindowAttribute")
)

// showRunning brings the window of the running instance to the front.
func showRunning() bool {
	title, _ := windows.UTF16PtrFromString(appName)
	h, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(title)))
	if h == 0 {
		return false
	}
	if r, _, _ := isIconic.Call(h); r != 0 {
		showWindow.Call(h, 9) // SW_RESTORE
	}
	foreground.Call(h)
	return true
}

// paintTitle makes the title bar follow the theme of the page.
func (a *app) paintTitle() {
	a.mu.Lock()
	h := a.hwnd
	a.mu.Unlock()
	if h == 0 || dwmSetValue.Find() != nil {
		return
	}
	var dark uint32
	switch a.set.get().Theme {
	case "dark":
		dark = 1
	case "light":
	default:
		if !systemLight() {
			dark = 1
		}
	}
	dwmSetValue.Call(uintptr(h), 20, uintptr(unsafe.Pointer(&dark)), 4) // DWMWA_USE_IMMERSIVE_DARK_MODE
}
