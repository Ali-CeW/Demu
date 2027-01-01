// Package raw gives direct access to physical disks: partition table, volumes,
// quick clean and full zeroing.
package raw

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ioctlGetLayout      = 0x00070050
	ioctlDeleteLayout   = 0x0007C100
	ioctlUpdateProps    = 0x00070140
	ioctlGeometryEx     = 0x000700A0
	ioctlVolumeExtents  = 0x00560000
	fsctlLockVolume     = 0x00090018
	fsctlDismountVolume = 0x00090020
	chunk               = 4 << 20
	mib                 = 1 << 20
)

// Partition types that other packages check.
const (
	TypeEFI = "EFI system"
	TypeLVM = "Linux LVM"

	typeDynamic = "Dynamic disk"
	typeSpaces  = "Storage Spaces"
)

// Partition is a partition of a disk.
type Partition struct {
	Number  uint32   `json:"number"`
	Offset  int64    `json:"offset"`
	Size    int64    `json:"size"`
	Type    string   `json:"type"`
	Letters []string `json:"letters"`
}

// Disk is the state read right before an action.
type Disk struct {
	Number      int         `json:"number"`
	Size        int64       `json:"size"`
	SectorSize  uint32      `json:"sectorSize"`
	Style       string      `json:"style"` // MBR, GPT or Empty
	Partitions  []Partition `json:"partitions"`
	Fingerprint string      `json:"fingerprint"`
	Pooled      bool        `json:"pooled"`
	Removable   bool        `json:"removable"`
}

var gptNames = map[string]string{
	"c12a7328-f81f-11d2-ba4b-00a0c93ec93b": TypeEFI, "e3c9e316-0b5c-4db8-817d-f92df00215ae": "Microsoft reserved",
	"ebd0a0a2-b9e5-4433-87c0-68b6b72699c7": "Windows data", "de94bba4-06d1-4d40-a16a-bfd50179d6ac": "Windows recovery",
	"21686148-6449-6e6f-744e-656564454649": "BIOS boot", "0fc63daf-8483-4772-8e79-3d69d8477de4": "Linux file system",
	"e6d6d379-f507-44c2-a23c-238f2a3df928": TypeLVM, "a19d880f-05fc-4d3b-a006-743f0f84911e": "Linux RAID",
	"0657fd6d-a4ab-43c4-84e5-0933c84b4f4f": "Linux swap", "6a898cc3-1dd2-11b2-99a6-080020736631": "ZFS",
	"aa31e02a-400f-11db-9590-000c2911d1b8": "VMware VMFS", "4eb2ea39-7855-4790-a79e-fae495e21f8d": "VMware ESXi system",
	"9d275380-40ad-11db-bf97-000c2911d1b8": "VMware diagnostics",
	"e75caf8f-f680-4cee-afa3-b001e56efc2d": typeSpaces, "5808c8aa-7e8f-42e0-85d2-e1e90434cfb3": typeDynamic, "af9b60a0-1431-4f62-bc68-3311714a69ad": typeDynamic,
}
var mbrNames = map[byte]string{0x07: "NTFS/exFAT", 0x0b: "FAT32", 0x0c: "FAT32", 0x27: "Windows recovery", 0x82: "Linux swap", 0x83: "Linux file system", 0x8e: TypeLVM, 0xfd: "Linux RAID", 0xef: TypeEFI, 0xfb: "VMware VMFS", 0x42: typeDynamic}

func open(path string, write bool) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	acc := uint32(windows.GENERIC_READ)
	if write {
		acc |= windows.GENERIC_WRITE
	}
	return windows.CreateFile(p, acc, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
}

// Path is the device path of a disk number.
func Path(n int) string { return fmt.Sprintf(`\\.\PhysicalDrive%d`, n) }

func ioctl(h windows.Handle, code uint32, out []byte) (int, error) {
	var n uint32
	var p *byte
	if len(out) > 0 {
		p = &out[0]
	}
	err := windows.DeviceIoControl(h, code, nil, 0, p, uint32(len(out)), &n, nil)
	return int(n), err
}

func guid(b []byte) string {
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint16(b[4:]), binary.LittleEndian.Uint16(b[6:]), b[8:10], b[10:16])
}

type volume struct {
	path    string // \\?\Volume{..} without a trailing backslash
	letters []string
	extents []extent
}
type extent struct {
	disk        int
	offset, len int64
}

func volumes() ([]volume, error) {
	buf := make([]uint16, 512)
	h, err := windows.FindFirstVolume(&buf[0], uint32(len(buf)))
	if err != nil {
		return nil, err
	}
	defer windows.FindVolumeClose(h)
	var out []volume
	for {
		name := windows.UTF16ToString(buf)
		v := volume{path: strings.TrimSuffix(name, `\`)}
		if vh, err := volExtHandle(v.path); err == nil {
			b := make([]byte, 8+24*64)
			if _, err := ioctl(vh, ioctlVolumeExtents, b); err == nil {
				for i := 0; i < int(binary.LittleEndian.Uint32(b)) && i < 64; i++ {
					e := b[8+24*i:]
					v.extents = append(v.extents, extent{int(binary.LittleEndian.Uint32(e)), int64(binary.LittleEndian.Uint64(e[8:])), int64(binary.LittleEndian.Uint64(e[16:]))})
				}
			}
			windows.CloseHandle(vh)
		}
		np, _ := windows.UTF16PtrFromString(name)
		paths := make([]uint16, 4096)
		var n uint32
		if windows.GetVolumePathNamesForVolumeName(np, &paths[0], uint32(len(paths)), &n) == nil {
			for _, s := range strings.Split(string(utf16s(paths[:n])), "\x00") {
				if s != "" {
					v.letters = append(v.letters, strings.TrimSuffix(s, `\`))
				}
			}
		}
		out = append(out, v)
		if err := windows.FindNextVolume(h, &buf[0], uint32(len(buf))); err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				return out, nil
			}
			return nil, err
		}
	}
}

func utf16s(u []uint16) []rune {
	r := make([]rune, len(u))
	for i, c := range u {
		r[i] = rune(c)
	}
	return r
}

// volExtHandle opens with attribute access only, which needs no rights and no lock.
func volExtHandle(path string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
}

// Inspect reads the size, the partitions and the fingerprint of a disk.
func Inspect(n int) (*Disk, error) {
	h, err := open(Path(n), false)
	if err != nil {
		return nil, fmt.Errorf("cannot open disk %d: %w", n, err)
	}
	defer windows.CloseHandle(h)
	g := make([]byte, 256)
	if _, err := ioctl(h, ioctlGeometryEx, g); err != nil {
		return nil, fmt.Errorf("cannot read the disk size: %w", err)
	}
	d := &Disk{Number: n, SectorSize: binary.LittleEndian.Uint32(g[20:]), Size: int64(binary.LittleEndian.Uint64(g[24:])), Style: "Empty", Partitions: []Partition{}, Removable: binary.LittleEndian.Uint32(g[8:]) == 11}
	if d.Size <= 0 || d.SectorSize < 512 {
		return nil, errors.New("the slot is empty or the disk does not report its size")
	}
	b := make([]byte, 48+144*256)
	fp := sha256.New()
	fmt.Fprintf(fp, "%d|%d|", d.Size, d.SectorSize)
	if _, err := ioctl(h, ioctlGetLayout, b); err == nil {
		style := binary.LittleEndian.Uint32(b)
		vols, _ := volumes()
		if style < 2 {
			d.Style = [...]string{"MBR", "GPT"}[style]
			fp.Write(b[8:48])
		}
		for i := 0; style < 2 && i < int(binary.LittleEndian.Uint32(b[4:])) && i < 256; i++ {
			e := b[48+144*i : 48+144*(i+1)]
			p := Partition{Offset: int64(binary.LittleEndian.Uint64(e[8:])), Size: int64(binary.LittleEndian.Uint64(e[16:])), Number: binary.LittleEndian.Uint32(e[24:]), Letters: []string{}}
			if p.Size == 0 {
				continue
			}
			if style == 1 {
				t := guid(e[32:48])
				if p.Type = gptNames[t]; p.Type == "" {
					p.Type = fmt.Sprintf("Unknown (%s)", t[:8])
				}
			} else {
				if e[32] == 0 || e[32] == 5 || e[32] == 15 {
					continue
				}
				if p.Type = mbrNames[e[32]]; p.Type == "" {
					p.Type = fmt.Sprintf("Unknown (0x%02X)", e[32])
				}
			}
			if p.Type == typeDynamic || p.Type == typeSpaces {
				d.Pooled = true
			}
			for _, v := range vols {
				for _, x := range v.extents {
					if x.disk == n && x.offset >= p.Offset && x.offset < p.Offset+p.Size {
						p.Letters = append(p.Letters, v.letters...)
					}
				}
			}
			fmt.Fprintf(fp, "%d,%d,%s|", p.Offset, p.Size, p.Type)
			d.Partitions = append(d.Partitions, p)
		}
	}
	d.Fingerprint = hex.EncodeToString(fp.Sum(nil))[:24]
	return d, nil
}

// DisksOf returns the physical disks that hold the given paths. It fails if the
// disk of a path cannot be found; the caller must treat that as "protected".
func DisksOf(paths ...string) (map[int]string, error) {
	out := map[int]string{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		vn := filepath.VolumeName(p)
		if len(vn) != 2 { // a network path is not on a physical disk
			continue
		}
		h, err := volExtHandle(`\\.\` + vn)
		if err != nil {
			return nil, err
		}
		b := make([]byte, 8+24*64)
		_, err = ioctl(h, ioctlVolumeExtents, b)
		windows.CloseHandle(h)
		if err != nil {
			continue // network drive, RAM disk and so on
		}
		for i := 0; i < int(binary.LittleEndian.Uint32(b)) && i < 64; i++ {
			out[int(binary.LittleEndian.Uint32(b[8+24*i:]))] = vn
		}
	}
	return out, nil
}

// Session writes directly to a disk whose volumes were released.
type Session struct {
	d     *Disk
	h     windows.Handle
	locks []windows.Handle
	buf   []byte
}

// Begin dismounts all volumes of the disk. If one cannot be dismounted, it fails
// without writing anything.
func Begin(d *Disk) (*Session, error) {
	vols, err := volumes()
	if err != nil {
		return nil, err
	}
	s := &Session{d: d, h: windows.InvalidHandle}
	for _, v := range vols {
		on, other := false, false
		for _, x := range v.extents {
			if x.disk == d.Number {
				on = true
			} else {
				other = true
			}
		}
		if !on {
			continue
		}
		name := strings.Join(v.letters, " ")
		if name == "" {
			name = "volume without a letter"
		}
		if other {
			s.Close()
			return nil, fmt.Errorf("%s spans several disks, nothing was changed", name)
		}
		vh, err := open(v.path, true)
		if err == nil {
			s.locks = append(s.locks, vh)
			// The lock fails while Windows services keep the volume open; then
			// dismounting is enough. On a volume with a page file Windows also
			// refuses to dismount, and the action stops here.
			for i := 0; i < 5; i++ {
				if _, lerr := ioctl(vh, fsctlLockVolume, nil); lerr == nil {
					break
				}
				time.Sleep(200 * time.Millisecond)
			}
			_, err = ioctl(vh, fsctlDismountVolume, nil)
		}
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("%s is in use; close open files and windows and try again (%w)", name, err)
		}
	}
	if s.h, err = open(Path(d.Number), true); err != nil {
		s.Close()
		return nil, fmt.Errorf("cannot open the disk for writing: %w", err)
	}
	p, err := windows.VirtualAlloc(0, chunk, windows.MEM_COMMIT|windows.MEM_RESERVE, windows.PAGE_READWRITE)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.buf = unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), chunk)
	return s, nil
}

// Close releases the locks and makes Windows read the disk again.
func (s *Session) Close() {
	if s.h != windows.InvalidHandle {
		_, _ = ioctl(s.h, ioctlUpdateProps, nil)
		windows.CloseHandle(s.h)
		s.h = windows.InvalidHandle
	}
	for _, h := range s.locks {
		windows.CloseHandle(h)
	}
	s.locks = nil
	if s.buf != nil {
		_ = windows.VirtualFree(uintptr(unsafe.Pointer(&s.buf[0])), 0, windows.MEM_RELEASE)
		s.buf = nil
	}
}

func (s *Session) at(off int64) error {
	_, err := windows.Seek(s.h, off, 0)
	return err
}

func (s *Session) zero(off, n int64) error {
	ss := int64(s.d.SectorSize)
	off, n = off/ss*ss, (n+ss-1)/ss*ss
	if off+n > s.d.Size {
		n = (s.d.Size - off) / ss * ss
	}
	if off < 0 || n <= 0 {
		return nil
	}
	if err := s.at(off); err != nil {
		return err
	}
	for n > 0 {
		c := min(n, chunk)
		var w uint32
		if err := windows.WriteFile(s.h, s.buf[:c], &w, nil); err != nil {
			return err
		}
		if int64(w) != c {
			return errors.New("incomplete write")
		}
		n -= c
	}
	return nil
}

// release waits until Windows lets go of the old volumes after the partition
// table is deleted. While a volume exists, raw writes are refused or old data may
// be written back.
func (s *Session) release() error {
	_, _ = ioctl(s.h, ioctlUpdateProps, nil)
	for _, h := range s.locks {
		windows.CloseHandle(h)
	}
	s.locks = nil
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(250 * time.Millisecond) {
		vols, err := volumes()
		busy := err != nil
		for _, v := range vols {
			for _, x := range v.extents {
				busy = busy || x.disk == s.d.Number
			}
		}
		if !busy {
			return nil
		}
		if time.Now().After(end) {
			return errors.New("the partition table was deleted but Windows did not release the old volume; unplug the disk, plug it in and try again")
		}
	}
}

// Clean deletes the partition table and old file system, LVM, ZFS and RAID signatures.
func (s *Session) Clean() error {
	clear(s.buf)
	if _, err := ioctl(s.h, ioctlDeleteLayout, nil); err != nil {
		return fmt.Errorf("cannot delete the partition table: %w", err)
	}
	if err := s.release(); err != nil {
		return err
	}
	for _, p := range s.d.Partitions {
		n := min(p.Size, 2*mib)
		if err := s.zero(p.Offset, n); err != nil {
			return fmt.Errorf("cannot clear the start of a partition: %w", err)
		}
		if err := s.zero(p.Offset+p.Size-n, n); err != nil {
			return fmt.Errorf("cannot clear the end of a partition: %w", err)
		}
	}
	if err := s.zero(0, 4*mib); err != nil {
		return fmt.Errorf("cannot clear the start of the disk: %w", err)
	}
	if err := s.zero(s.d.Size-4*mib, 4*mib); err != nil {
		return fmt.Errorf("cannot clear the end of the disk: %w", err)
	}
	return windows.FlushFileBuffers(s.h)
}

// ZeroAll writes zeros to the whole disk.
func (s *Session) ZeroAll(ctx context.Context, progress func(done, total int64)) error {
	clear(s.buf)
	for off := int64(0); off < s.d.Size; off += chunk {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.zero(off, min(chunk, s.d.Size-off)); err != nil {
			return fmt.Errorf("write error at %.1f GB: %w", float64(off)/1e9, err)
		}
		progress(min(off+chunk, s.d.Size), s.d.Size)
	}
	return windows.FlushFileBuffers(s.h)
}

// VerifyZero checks by reading: the whole disk if full is set, otherwise the
// start, the end and 400 random places.
func (s *Session) VerifyZero(ctx context.Context, full bool, progress func(done, total int64)) error {
	var offs func(i int64) int64
	total := (s.d.Size + chunk - 1) / chunk
	offs = func(i int64) int64 { return i * chunk }
	if !full && total > 402 {
		blocks := total
		total = 402
		offs = func(i int64) int64 {
			switch i {
			case 0:
				return 0
			case 1:
				return (blocks - 1) * chunk
			}
			return rand.Int64N(blocks) * chunk
		}
	}
	for i := int64(0); i < total; i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		off := offs(i)
		ss := int64(s.d.SectorSize)
		n := min(chunk, s.d.Size-off) / ss * ss
		if n == 0 {
			continue
		}
		if err := s.at(off); err != nil {
			return err
		}
		var r uint32
		if err := windows.ReadFile(s.h, s.buf[:n], &r, nil); err != nil {
			return fmt.Errorf("read error at %.1f GB: %w", float64(off)/1e9, err)
		}
		if int64(r) != n {
			return errors.New("incomplete read")
		}
		for _, b := range s.buf[:n] {
			if b != 0 {
				return fmt.Errorf("found data that is not zero at %.1f GB", float64(off)/1e9)
			}
		}
		progress(i+1, total)
	}
	return nil
}
