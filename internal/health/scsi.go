package health

import (
	"encoding/binary"
	"fmt"
	"slices"
)

type sense struct {
	Valid          bool
	Key, ASC, ASCQ byte
	// ATA registers from the ATA Status Return descriptor
	HasATA             bool
	ATAError, ATAState byte
}

// parseSense decodes fixed (70h, 71h) and descriptor (72h, 73h) sense data.
func parseSense(b []byte) (s sense) {
	if len(b) < 4 {
		return
	}
	switch b[0] & 0x7F {
	case 0x70, 0x71:
		if len(b) < 14 {
			return
		}
		s.Valid, s.Key, s.ASC, s.ASCQ = true, b[2]&0xF, b[12], b[13]
	case 0x72, 0x73:
		if len(b) < 8 {
			return
		}
		s.Valid, s.Key, s.ASC, s.ASCQ = true, b[1]&0xF, b[2], b[3]
		end := min(len(b), 8+int(b[7]))
		for p := 8; p+2 <= end; p += 2 + int(b[p+1]) {
			if b[p] == 9 && b[p+1] >= 12 && p+14 <= end {
				s.HasATA, s.ATAError, s.ATAState = true, b[p+3], b[p+13]
				break
			}
		}
	}
	return
}

// failed tells whether the command behind this sense data was not executed.
func (s sense) failed() bool {
	if s.HasATA {
		return s.ATAState&0x21 != 0 // device fault or error
	}
	return s.Valid && s.Key > 1 // not "no sense" or "recovered"
}

// logParams splits a LOG SENSE page into its parameters.
func logParams(page byte, b []byte) map[uint16][]byte {
	if len(b) < 4 || b[0]&0x3F != page {
		return nil
	}
	end := min(len(b), 4+int(binary.BigEndian.Uint16(b[2:])))
	out := map[uint16][]byte{}
	for p := 4; p+4 <= end; {
		n := int(b[p+3])
		if p+4+n > end {
			break
		}
		out[binary.BigEndian.Uint16(b[p:])] = b[p+4 : p+4+n]
		p += 4 + n
	}
	return out
}

func beUint(b []byte) *uint64 {
	if len(b) == 0 || len(b) > 8 {
		return nil
	}
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return &v
}

func scsiTemp(b []byte, i int) *int { // FFh means not available
	if len(b) <= i || b[i] == 0xFF || b[i] == 0 {
		return nil
	}
	return ptr(int(b[i]))
}

// addLogPage stores the values of one page and reports whether it was usable.
func (h *SCSIHealth) addLogPage(page byte, b []byte) bool {
	p := logParams(page, b)
	if len(p) == 0 {
		return false
	}
	switch page {
	case 0x02:
		h.WriteUncorrectedErrors = beUint(p[6])
	case 0x03:
		h.ReadUncorrectedErrors = beUint(p[6])
	case 0x05:
		h.VerifyUncorrectedErrors = beUint(p[6])
	case 0x0D:
		if t := scsiTemp(p[0], 1); t != nil {
			h.TemperatureC = t
		}
		h.ReferenceTemperatureC = scsiTemp(p[1], 1)
	case 0x0E:
		h.StartStopCycles = beUint(p[4])
	case 0x11:
		if v := p[1]; len(v) >= 4 {
			h.PercentageUsed = ptr(int(v[3]))
		}
	case 0x15:
		if v := p[0]; len(v) >= 4 {
			h.PowerOnMinutes = beUint(v[:4])
		}
	case 0x19:
		if v := p[1]; len(v) >= 32 {
			h.BlocksWritten, h.BlocksRead = beUint(v[16:24]), beUint(v[24:32])
		}
	case 0x2F:
		v := p[0]
		if len(v) < 2 {
			return false
		}
		h.InfoExceptionASC, h.InfoExceptionASCQ = int(v[0]), int(v[1])
		h.FailurePredicted = v[0] == 0x5D && v[1] != 0xFF // 5Dh/FFh is the test code
		if h.TemperatureC == nil {
			h.TemperatureC = scsiTemp(v, 2)
		}
	}
	h.PagesRead = append(h.PagesRead, fmt.Sprintf("%02Xh", page))
	return true
}

// healthPages are the log pages read from a SCSI disk.
var healthPages = []byte{0x2F, 0x0D, 0x0E, 0x02, 0x03, 0x05, 0x11, 0x15, 0x19}

func supportedPages(b []byte) []byte {
	if len(b) < 4 || b[0]&0x3F != 0 {
		return nil
	}
	end := min(len(b), 4+int(binary.BigEndian.Uint16(b[2:])))
	var out []byte
	for _, p := range b[4:end] {
		if slices.Contains(healthPages, p&0x3F) && !slices.Contains(out, p&0x3F) {
			out = append(out, p&0x3F)
		}
	}
	return out
}

func applySCSI(d *Disk, h *SCSIHealth) {
	d.SCSI = h
	d.TemperatureC = h.TemperatureC
	d.PowerCycles = h.StartStopCycles
	if h.PowerOnMinutes != nil {
		d.PowerOnHours = ptr(*h.PowerOnMinutes / 60)
	}
	d.ReallocatedSectors = h.GrownDefects
	sector := uint64(d.BytesPerSector)
	if sector == 0 {
		sector = 512
	}
	if h.BlocksWritten != nil {
		d.BytesWritten = ptr(mulSat(*h.BlocksWritten, sector))
		d.WrittenSource = fmt.Sprintf("SCSI log page 19h × %d B", sector)
	}
	if h.BlocksRead != nil {
		d.BytesRead = ptr(mulSat(*h.BlocksRead, sector))
	}
	if h.PercentageUsed != nil {
		d.LifeRemainingPercent = ptr(max(0, 100-*h.PercentageUsed))
	}
	rateSCSI(d)
}
