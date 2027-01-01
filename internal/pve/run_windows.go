package pve

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ISOInfo identifies the selected ISO.
type ISOInfo struct {
	Path    string `json:"path"`
	Release string `json:"release"`
	Size    int64  `json:"size"`
}

// CheckISO checks that the file is a Proxmox VE ISO with support for unattended
// installation.
func CheckISO(path string) (*ISOInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open the ISO: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	b, err := ReadISOFile(f, ".cd-info")
	if err != nil {
		return nil, fmt.Errorf("this is not a Proxmox ISO: %w", err)
	}
	kv := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			kv[k] = strings.Trim(v, "'\"")
		}
	}
	if kv["PRODUCT"] != "pve" || (kv["ARCH"] != "" && kv["ARCH"] != "amd64") {
		return nil, errors.New("this ISO is not Proxmox VE (amd64)")
	}
	maj, _ := strconv.Atoi(strings.Split(kv["RELEASE"], ".")[0])
	if _, err := ReadISOFile(f, "auto-installer-capable"); err != nil || maj < 9 {
		return nil, errors.New("a Proxmox VE 9 or newer ISO is required")
	}
	return &ISOInfo{path, kv["RELEASE"] + "-" + kv["ISORELEASE"], st.Size()}, nil
}

// Prepared holds the files for one installation; Remove deletes them.
type Prepared struct{ dir, fs string }

func (p *Prepared) file(n string) string { return filepath.Join(p.dir, n) }

// Remove deletes the temporary files, which contain the password hash.
func (p *Prepared) Remove() { _ = os.RemoveAll(p.dir) }

// Prepare adds the answer files to a copy of the ISO.
func Prepare(ctx context.Context, iso, workDir string, o *Options, progress func(done, total int64)) (_ *Prepared, err error) {
	files, err := o.Files()
	if err != nil {
		return nil, err
	}
	info, err := CheckISO(iso)
	if err != nil {
		return nil, err
	}
	var free uint64
	wp, _ := windows.UTF16PtrFromString(workDir)
	if windows.GetDiskFreeSpaceEx(wp, &free, nil, nil) == nil && free < uint64(info.Size)+(1<<30) {
		return nil, fmt.Errorf("drive %s needs at least %.1f GB of free space", filepath.VolumeName(workDir), float64(info.Size+(1<<30))/1e9)
	}
	dir, err := os.MkdirTemp(workDir, "pve-")
	if err != nil {
		return nil, err
	}
	p := &Prepared{dir, o.FS}
	defer func() {
		if err != nil {
			p.Remove()
		}
	}()
	in, err := os.Open(iso)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	for _, n := range []string{"linux26", "initrd.img"} {
		b, err := ReadISOFile(in, "boot/"+n)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(p.file(n), b, 0o600); err != nil {
			return nil, err
		}
	}
	out, err := os.Create(p.file("auto.iso"))
	if err != nil {
		return nil, err
	}
	defer out.Close()
	buf := make([]byte, 8<<20)
	for done := int64(0); ; {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				return nil, err
			}
			done += int64(n)
			progress(done, info.Size)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, rerr
		}
	}
	return p, AddFiles(out, files)
}

var reProgress = regexp.MustCompile(`progress\s+([0-9.]+) %\s*-?\s*(.*)`)

type memStatus struct {
	length, load                              uint32
	total, avail, pt, pa, vt, va, extendedVir uint64
}

func freeMemMB() int {
	m := memStatus{}
	m.length = uint32(unsafe.Sizeof(m))
	r, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m)))
	if r == 0 {
		return 4096
	}
	return int(m.avail >> 20)
}

// FullSpeed tells Windows not to slow down a background process. Windows 11
// otherwise lowers its timer resolution, and then the kernel in QEMU may stop
// with "IO-APIC + timer doesn't work" at the start.
func FullSpeed(p *os.Process) {
	h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION, false, uint32(p.Pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	const powerThrottling, executionSpeed, ignoreTimerResolution = 4, 1, 4
	set := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetProcessInformation")
	// Windows 10 only knows the first of the two switches.
	for _, mask := range []uint32{executionSpeed | ignoreTimerResolution, executionSpeed} {
		s := struct{ version, control, state uint32 }{1, mask, 0}
		if r, _, _ := set.Call(uintptr(h), powerThrottling, uintptr(unsafe.Pointer(&s)), unsafe.Sizeof(s)); r != 0 {
			return
		}
	}
}

// kernelLine is the command line of the installer. The installer copies unknown
// options such as the console to the installed system, where the messages would
// then go to a serial port instead of the screen. It first removes the name of a
// file system and the space after it, so the console becomes part of splash=,
// which it does not copy.
func kernelLine(fs string) string {
	return "ro ramdisk_size=16777216 rw quiet proxmox-start-auto-installer splash=" + fs + " console=ttyS0,115200"
}

// Install runs the Proxmox installer in QEMU. target is the raw device path.
func (p *Prepared) Install(ctx context.Context, qemuDir, target string, sectorSize uint32, attach func(*os.Process), progress func(pct float64, line string)) error {
	mem := 4096
	if f := freeMemMB(); f < 3200 {
		return fmt.Errorf("the installation needs at least 3 GB of free memory (now %d MB)", f)
	} else if f < 6000 {
		mem = 2560
	}
	logPath := p.file("serial.log")
	args := []string{"-L", filepath.Join(qemuDir, "share"), "-machine", "q35", "-accel", "whpx", "-accel", "tcg,thread=multi", "-cpu", "max",
		"-smp", strconv.Itoa(max(2, min(6, cpuCount()/2))), "-m", strconv.Itoa(mem), "-display", "none", "-no-reboot", "-monitor", "none",
		"-kernel", p.file("linux26"), "-initrd", p.file("initrd.img"),
		"-append", kernelLine(p.fs),
		"-drive", "file=" + strings.ReplaceAll(p.file("auto.iso"), ",", ",,") + ",format=raw,if=none,id=cd,media=cdrom,readonly=on", "-device", "ide-cd,drive=cd,bus=ide.0",
		"-device", "virtio-scsi-pci,id=scsi0",
		"-drive", "file.driver=host_device,file.filename=" + target + ",format=raw,if=none,id=hd,cache=writeback",
		"-device", fmt.Sprintf("scsi-hd,drive=hd,bus=scsi0.0,logical_block_size=%d,physical_block_size=4096", sectorSize),
		"-netdev", "user,id=n0,restrict=on", "-device", "virtio-net-pci,netdev=n0,mac=" + NICMAC + ",romfile=", "-device", "virtio-rng-pci",
		"-serial", "file:" + strings.ReplaceAll(logPath, ",", ",,")}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Hour)
	defer cancel()
	cmd := exec.Command(filepath.Join(qemuDir, "qemu-system-x86_64.exe"), args...)
	cmd.Dir = qemuDir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	var stderr bytes.Buffer
	cmd.Stderr, cmd.Stdout = &stderr, &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot start QEMU: %w", err)
	}
	FullSpeed(cmd.Process)
	attach(cmd.Process)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	kill := func() { _ = cmd.Process.Kill(); <-exited }

	var pos int64
	var rest string
	done, last := false, ""
	failed := ""
	scan := func() {
		f, err := os.Open(logPath)
		if err != nil {
			return
		}
		defer f.Close()
		if _, err := f.Seek(pos, io.SeekStart); err != nil {
			return
		}
		b, _ := io.ReadAll(bufio.NewReader(f))
		pos += int64(len(b))
		lines := strings.Split(rest+string(b), "\n")
		rest = lines[len(lines)-1]
		for _, l := range lines[:len(lines)-1] {
			l = clean(l)
			if l == "" {
				continue
			}
			if m := reProgress.FindStringSubmatch(l); m != nil {
				v, _ := strconv.ParseFloat(m[1], 64)
				progress(v, m[2])
				continue
			}
			switch {
			case strings.HasPrefix(l, "Installation done, powering off"):
				done = true
			case strings.Contains(l, "bootloader setup errors"):
				failed = "the Proxmox installer could not install the boot loader"
			case strings.Contains(l, "Auto-installation failed"), strings.HasPrefix(l, "Installation aborted"), strings.Contains(l, "Kernel panic"):
				if failed == "" {
					failed = "the Proxmox installer stopped"
				}
			case strings.HasPrefix(l, "modprobe:"):
				continue
			case strings.Contains(l, "ERROR"), strings.HasPrefix(l, "Error"):
				last = l
			}
			progress(-1, l)
		}
	}
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	started := time.Now()
	for {
		select {
		case <-ctx.Done():
			kill()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return errors.New("the installation did not finish within 3 hours and was stopped")
			}
			return ctx.Err()
		case <-exited:
			scan()
			switch {
			case failed != "":
				return withDetail(failed, last)
			case !done:
				msg := strings.TrimSpace(stderr.String())
				if msg == "" {
					msg = last
				}
				return EndedEarly(cmd.ProcessState.ExitCode(), msg)
			}
			return nil
		case <-t.C:
			scan()
			if failed != "" && !done {
				kill()
				return withDetail(failed, last)
			}
			if pos == 0 && time.Since(started) > 5*time.Minute {
				kill()
				return errors.New("the installation system did not start within 5 minutes")
			}
		}
	}
}

func withDetail(msg, detail string) error {
	if detail == "" {
		return errors.New(msg)
	}
	return fmt.Errorf("%s: %s", msg, detail)
}

// EndedEarly is the error for an installer that closed before it was finished.
func EndedEarly(code int, detail string) error {
	if detail = strings.TrimSpace(detail); detail == "" {
		return fmt.Errorf("the installation closed before it was finished (code 0x%X)", uint32(code))
	}
	return fmt.Errorf("the installation closed before it was finished (code 0x%X): %s", uint32(code), detail)
}

var reANSI = regexp.MustCompile("\x1b(\\[[0-9;?]*[A-Za-z]|[()][A-Z0-9])")

func clean(s string) string {
	s = reANSI.ReplaceAllString(s, "")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 && r != '\t' {
			return -1
		}
		return r
	}, s))
}
