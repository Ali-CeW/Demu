package osinst

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"olfe.tr/disksentinel-pro/internal/pve"
)

// Linux runs the installer in QEMU against the disk.
type Linux struct {
	im     *Image
	dir    string
	kernel string // kernel command line
	seed   bool
}

func (l *Linux) file(n string) string { return filepath.Join(l.dir, n) }

// Remove deletes the temporary files, which contain the password hash.
func (l *Linux) Remove() { _ = os.RemoveAll(l.dir) }

// PrepareLinux prepares the answer files and the kernel; it does not touch the disk.
func PrepareLinux(im *Image, workDir string, o *Options) (_ *Linux, err error) {
	if err := o.Validate(im.Kind); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(workDir, "os-")
	if err != nil {
		return nil, err
	}
	l := &Linux{im: im, dir: dir}
	defer func() {
		if err != nil {
			l.Remove()
		}
	}()
	var k, i string
	var extra []pve.ExtraFile
	switch im.Kind {
	case "debian":
		k, i = "install.amd/vmlinuz", "install.amd/initrd.gz"
		l.kernel = "auto=true priority=critical preseed/file=/preseed.cfg DEBIAN_FRONTEND=text console=ttyS0,115200"
		extra, err = o.debian()
	case "ubuntu":
		k, i = "casper/vmlinuz", "casper/initrd"
		l.kernel, l.seed = "autoinstall console=ttyS0,115200", true
		var ud string
		if ud, err = o.ubuntu(); err == nil {
			s := l.file("seed")
			if err = os.Mkdir(s, 0o700); err == nil {
				if err = os.WriteFile(filepath.Join(s, "user-data"), []byte(ud), 0o600); err == nil {
					err = os.WriteFile(filepath.Join(s, "meta-data"), []byte("instance-id: olfe\n"), 0o600)
				}
			}
		}
	case "rhel":
		k, i = "images/pxeboot/vmlinuz", "images/pxeboot/initrd.img"
		l.kernel = "inst.ks=file:/ks.cfg inst.stage2=hd:LABEL=" + strings.ReplaceAll(im.volume, " ", `\x20`) + " inst.cmdline console=ttyS0,115200"
		extra, err = o.rhel()
	default:
		err = errors.New("unsupported system")
	}
	if err != nil {
		return nil, err
	}
	f, err := os.Open(im.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	kb, err := pve.ReadISOFile(f, k)
	if err != nil {
		return nil, err
	}
	ib, err := pve.ReadISOFile(f, i)
	if err != nil {
		return nil, err
	}
	if extra != nil {
		for len(ib)%512 != 0 {
			ib = append(ib, 0)
		}
		ib = append(ib, cpio(extra)...)
	}
	if err := os.WriteFile(l.file("vmlinuz"), kb, 0o600); err != nil {
		return nil, err
	}
	return l, os.WriteFile(l.file("initrd"), ib, 0o600)
}

var reTerm = regexp.MustCompile("\x1b(\\[[0-9;?]*[A-Za-z]|[()][A-Z0-9]|\\][^\x07]*\x07|[=>78])")

func clean(s string) string {
	s = reTerm.ReplaceAllString(s, "")
	if i := strings.LastIndexByte(strings.TrimRight(s, "\r"), '\r'); i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 {
			return -1
		}
		return r
	}, s))
}

type tail struct {
	path string
	pos  int64
	rest string
}

func (t *tail) read() []string {
	f, err := os.Open(t.path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if _, err := f.Seek(t.pos, io.SeekStart); err != nil {
		return nil
	}
	b, _ := io.ReadAll(f)
	t.pos += int64(len(b))
	l := strings.Split(t.rest+string(b), "\n")
	t.rest = l[len(l)-1]
	return l[:len(l)-1]
}

func comma(s string) string { return strings.ReplaceAll(s, ",", ",,") }

// Install runs the installer. drive is the QEMU definition of the target drive.
func (l *Linux) Install(ctx context.Context, qemuDir, drive string, sectorSize uint32, attach func(*os.Process), phase, line func(string)) error {
	args := []string{"-L", filepath.Join(qemuDir, "share"), "-machine", "q35", "-accel", "whpx", "-accel", "tcg,thread=multi", "-cpu", "max",
		"-smp", strconv.Itoa(max(2, min(6, runtime.NumCPU()/2))), "-m", "3584", "-display", "none", "-no-reboot", "-monitor", "none",
		"-kernel", l.file("vmlinuz"), "-initrd", l.file("initrd"), "-append", l.kernel,
		"-drive", "file=" + comma(l.im.Path) + ",format=raw,if=none,id=cd,media=cdrom,readonly=on", "-device", "ide-cd,drive=cd,bus=ide.0",
		"-device", "virtio-scsi-pci,id=scsi0", "-drive", drive + ",format=raw,if=none,id=hd,cache=writeback",
		"-device", fmt.Sprintf("scsi-hd,drive=hd,bus=scsi0.0,logical_block_size=%d,physical_block_size=4096", sectorSize),
		"-netdev", "user,id=n0", "-device", "virtio-net-pci,netdev=n0,romfile=", "-device", "virtio-rng-pci",
		"-serial", "file:" + comma(l.file("serial.log")), "-serial", "file:" + comma(l.file("mark.log"))}
	if l.seed {
		args = append(args, "-drive", "file.driver=vvfat,file.dir="+comma(l.file("seed"))+",file.label=CIDATA,file.floppy=off,format=raw,if=none,id=seed,readonly=on", "-device", "virtio-blk-pci,drive=seed")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Hour)
	defer cancel()
	cmd := exec.Command(filepath.Join(qemuDir, "qemu-system-x86_64.exe"), args...)
	cmd.Dir = qemuDir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	var stderr bytes.Buffer
	cmd.Stderr, cmd.Stdout = &stderr, &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot start QEMU: %w", err)
	}
	pve.FullSpeed(cmd.Process)
	attach(cmd.Process)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	kill := func() { _ = cmd.Process.Kill(); <-exited }
	ser, mark := &tail{path: l.file("serial.log")}, &tail{path: l.file("mark.log")}
	ok, failed, active := false, "", time.Now()
	scan := func() {
		for _, s := range ser.read() {
			active = time.Now()
			if s = clean(s); s != "" {
				line(s)
				if strings.Contains(s, "Kernel panic") {
					failed = "the installation kernel crashed"
				}
			}
		}
		for _, s := range mark.read() {
			active = time.Now()
			s = clean(s)
			if v, y := strings.CutPrefix(s, "OLFE: "); y {
				phase(v)
			} else if strings.HasPrefix(s, "OLFE-OK") {
				ok = true
				phase("Shutting down")
			} else if v, y := strings.CutPrefix(s, "OLFE-FAIL"); y {
				failed = strings.TrimSpace(v)
			}
		}
	}
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	var failAt time.Time
	for {
		select {
		case <-ctx.Done():
			kill()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return errors.New("the installation did not finish within 4 hours and was stopped")
			}
			return ctx.Err()
		case <-exited:
			scan()
			if failed != "" {
				return fmt.Errorf("installation failed: %s", failed)
			}
			if !ok {
				return pve.EndedEarly(cmd.ProcessState.ExitCode(), stderr.String())
			}
			return nil
		case <-t.C:
			scan()
			if failed != "" && failAt.IsZero() {
				failAt = time.Now()
			}
			// After an error, give the installer a moment to write its log.
			if !failAt.IsZero() && time.Since(failAt) > 8*time.Second {
				kill()
				return fmt.Errorf("installation failed: %s", failed)
			}
			if time.Since(active) > 25*time.Minute {
				kill()
				return errors.New("the installer did not respond for 25 minutes and was stopped")
			}
		}
	}
}
