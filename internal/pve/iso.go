// Package pve prepares a Proxmox VE ISO for unattended installation and runs
// the installer in QEMU, writing straight to the target disk.
package pve

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const sector = 2048

// ExtraFile is a file to add to the root directory of the ISO.
type ExtraFile struct {
	Name string
	Data []byte
	Exec bool
}

type rootDir struct {
	lba, size uint32
}

func readPVD(f io.ReaderAt) ([]byte, rootDir, error) {
	pvd := make([]byte, sector)
	if _, err := f.ReadAt(pvd, 16*sector); err != nil {
		return nil, rootDir{}, fmt.Errorf("cannot read the ISO: %w", err)
	}
	if pvd[0] != 1 || string(pvd[1:6]) != "CD001" {
		return nil, rootDir{}, errors.New("the file is not a valid ISO image")
	}
	return pvd, rootDir{binary.LittleEndian.Uint32(pvd[158:]), binary.LittleEndian.Uint32(pvd[166:])}, nil
}

type record struct {
	raw       []byte
	name      string // Rock Ridge name, or the ISO name if there is none
	lba, size uint32
	dir       bool
}

func rockName(su []byte) string {
	var n strings.Builder
	for len(su) >= 4 {
		l := int(su[2])
		if l < 4 || l > len(su) {
			break
		}
		if su[0] == 'N' && su[1] == 'M' && l >= 5 {
			n.Write(su[5:l])
		}
		su = su[l:]
	}
	return n.String()
}

func readDir(f io.ReaderAt, d rootDir) ([]record, error) {
	if d.size == 0 || d.size > 1<<20 {
		return nil, errors.New("the ISO directory has an unexpected size")
	}
	b := make([]byte, d.size)
	if _, err := f.ReadAt(b, int64(d.lba)*sector); err != nil {
		return nil, err
	}
	var out []record
	for o := 0; o < len(b); {
		l := int(b[o])
		if l == 0 {
			o = (o/sector + 1) * sector
			continue
		}
		if l < 34 || o+l > len(b) || 33+int(b[o+32]) > l {
			return nil, errors.New("the ISO directory is damaged")
		}
		raw := append([]byte(nil), b[o:o+l]...)
		nl := int(raw[32])
		su := 33 + nl
		if nl%2 == 0 {
			su++
		}
		r := record{raw: raw, lba: binary.LittleEndian.Uint32(raw[2:]), size: binary.LittleEndian.Uint32(raw[10:]), dir: raw[25]&2 != 0}
		if su < l {
			r.name = rockName(raw[su:])
		}
		if r.name == "" {
			r.name = strings.TrimSuffix(string(raw[33:33+nl]), ";1")
		}
		out = append(out, r)
		o += l
	}
	return out, nil
}

// ReadISOFile reads a file from the ISO, using Rock Ridge names.
func ReadISOFile(f io.ReaderAt, path string) ([]byte, error) {
	_, d, err := readPVD(f)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i, p := range parts {
		recs, err := readDir(f, d)
		if err != nil {
			return nil, err
		}
		found := false
		for _, r := range recs {
			if r.name != p {
				continue
			}
			if i == len(parts)-1 && !r.dir {
				if r.size > 512<<20 {
					return nil, fmt.Errorf("%s is too large", path)
				}
				b := make([]byte, r.size)
				_, err := f.ReadAt(b, int64(r.lba)*sector)
				return b, err
			}
			d, found = rootDir{r.lba, r.size}, r.dir
			break
		}
		if !found {
			break
		}
	}
	return nil, fmt.Errorf("the ISO has no %s", path)
}

func both32(b []byte, v uint32) {
	binary.LittleEndian.PutUint32(b, v)
	binary.BigEndian.PutUint32(b[4:], v)
}

func newRecord(tmpl []byte, idx int, name string, lba, size uint32, exec bool) ([]byte, error) {
	iso := fmt.Sprintf("OLFE%04d.;1", idx)
	mode := uint32(0o100444)
	if exec {
		mode = 0o100555
	}
	px := make([]byte, 36)
	copy(px, "PX")
	px[2], px[3] = 36, 1
	both32(px[4:], mode)
	both32(px[12:], 1)
	nm := append([]byte{'N', 'M', byte(5 + len(name)), 1, 0}, name...)
	b := make([]byte, 33, 255)
	copy(b[18:25], tmpl[18:25])
	both32(b[2:], lba)
	both32(b[10:], size)
	b[28], b[31] = 1, 1
	b[32] = byte(len(iso))
	b = append(b, iso...)
	if len(iso)%2 == 0 {
		b = append(b, 0)
	}
	b = append(append(b, px...), nm...)
	if len(b)%2 == 1 {
		b = append(b, 0)
	}
	if len(b) > 254 {
		return nil, fmt.Errorf("file name too long: %s", name)
	}
	b[0] = byte(len(b))
	return b, nil
}

// AddFiles appends the files and an updated root directory to the ISO. It changes
// the file in place, so always call it on a copy.
func AddFiles(f *os.File, files []ExtraFile) error {
	pvd, d, err := readPVD(f)
	if err != nil {
		return err
	}
	recs, err := readDir(f, d)
	if err != nil {
		return err
	}
	if len(recs) < 2 {
		return errors.New("the root directory of the ISO is empty")
	}
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	next := uint32((end + sector - 1) / sector)
	var tail bytes.Buffer
	pad := func() {
		if r := tail.Len() % sector; r != 0 {
			tail.Write(make([]byte, sector-r))
		}
	}
	for i, x := range files {
		for _, r := range recs {
			if r.name == x.Name {
				return fmt.Errorf("the ISO already contains %s; use the original Proxmox ISO", x.Name)
			}
		}
		rec, err := newRecord(recs[0].raw, i, x.Name, next+uint32(tail.Len()/sector), uint32(len(x.Data)), x.Exec)
		if err != nil {
			return err
		}
		recs = append(recs, record{raw: rec, name: x.Name})
		tail.Write(x.Data)
		pad()
	}
	dirLBA := next + uint32(tail.Len()/sector)
	var dir bytes.Buffer
	for _, r := range recs {
		if dir.Len()%sector+len(r.raw) > sector {
			dir.Write(make([]byte, sector-dir.Len()%sector))
		}
		dir.Write(r.raw)
	}
	if r := dir.Len() % sector; r != 0 {
		dir.Write(make([]byte, sector-r))
	}
	db := dir.Bytes()
	size := uint32(len(db))
	// Move the SUSP continuation areas (CE) behind the directory as well: some
	// readers only read forward.
	var cont []byte
	for o := 0; o < len(db); {
		l := int(db[o])
		if l == 0 {
			o = (o/sector + 1) * sector
			continue
		}
		su := o + 33 + int(db[o+32])
		if db[o+32]%2 == 0 {
			su++
		}
		for su+4 <= o+l {
			sl := int(db[su+2])
			if sl < 4 || su+sl > o+l {
				break
			}
			if db[su] == 'C' && db[su+1] == 'E' && sl >= 28 {
				buf := make([]byte, sector)
				if _, err := f.ReadAt(buf, int64(binary.LittleEndian.Uint32(db[su+4:]))*sector); err != nil {
					return err
				}
				both32(db[su+4:], dirLBA+uint32((len(db)+len(cont))/sector))
				cont = append(cont, buf...)
			}
			su += sl
		}
		o += l
	}
	// The "." and ".." records must point to the new root directory.
	for i, o := 0, 0; i < 2; i++ {
		both32(db[o+2:], dirLBA)
		both32(db[o+10:], size)
		o += int(db[o])
	}
	tail.Write(db)
	tail.Write(cont)
	if _, err := f.WriteAt(tail.Bytes(), int64(next)*sector); err != nil {
		return err
	}
	both32(pvd[158:], dirLBA)
	both32(pvd[166:], size)
	both32(pvd[80:], next+uint32(tail.Len()/sector))
	_, err = f.WriteAt(pvd, 16*sector)
	return err
}
