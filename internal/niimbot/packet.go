package niimbot

import (
	"bytes"
	"time"
)

// Commands sent to the printer.
const (
	cmdPrintStart   = 0x01
	cmdPageStart    = 0x03
	cmdSetPageSize  = 0x13
	cmdQuantity     = 0x15
	cmdPrintClear   = 0x20
	cmdSetDensity   = 0x21
	cmdSetLabelType = 0x23
	cmdPrinterInfo  = 0x40
	cmdPaperInfo    = 0x59
	cmdRowIndexed   = 0x83
	cmdRowEmpty     = 0x84
	cmdRowBitmap    = 0x85
	cmdCheckLine    = 0x86
	cmdPrintStatus  = 0xa3
	cmdStatusData   = 0xa5
	cmdCapabilities = 0xaf
	cmdConnect      = 0xc1
	cmdCancelPrint  = 0xda
	cmdHeartbeat    = 0xdc
	cmdPageEnd      = 0xe3
	cmdPrintEnd     = 0xf3
)

// Packets that only come from the printer.
const (
	rspNotSupported = 0x00
	rspPrintError   = 0xdb
	rspPageIndex    = 0xe0
)

// Arguments of cmdPrinterInfo. The answer has the command 0x40 + argument.
const (
	infoModel    = 8
	infoFirmware = 9
	infoBattery  = 10
	infoSerial   = 11
)

// replies lists the answers the printer gives to each command.
var replies = map[byte][]byte{
	cmdPrintStart:   {0x02},
	cmdPageStart:    {0x04},
	cmdSetPageSize:  {0x14},
	cmdQuantity:     {0x16},
	cmdPrintClear:   {0x30},
	cmdSetDensity:   {0x31},
	cmdSetLabelType: {0x33},
	cmdPaperInfo:    {0x69},
	cmdCheckLine:    {0xd3},
	cmdPrintStatus:  {0xb3},
	cmdStatusData:   {0xb5},
	cmdCapabilities: {0xbf},
	cmdConnect:      {0xc2},
	cmdCancelPrint:  {0xd0},
	cmdHeartbeat:    {0xde, 0xdf, 0xdd, 0xd9},
	cmdPageEnd:      {0xe4},
	cmdPrintEnd:     {0xf4},
}

// Packet is one message: 55 55, command, length, data, checksum, AA AA.
type Packet struct {
	Cmd  byte
	Data []byte
}

func pkt(cmd byte, data ...byte) Packet { return Packet{Cmd: cmd, Data: data} }

// answers returns the commands that count as an answer to p.
func (p Packet) answers() []byte {
	if p.Cmd == cmdPrinterInfo && len(p.Data) == 1 {
		return []byte{cmdPrinterInfo + p.Data[0]}
	}
	return replies[p.Cmd]
}

func checksum(cmd byte, data []byte) byte {
	sum := cmd ^ byte(len(data))
	for _, b := range data {
		sum ^= b
	}
	return sum
}

// Bytes encodes the packet. Data is at most 255 bytes long.
func (p Packet) Bytes() []byte {
	out := make([]byte, 0, len(p.Data)+8)
	if p.Cmd == cmdConnect {
		out = append(out, 0x03) // the first packet of a connection has this prefix
	}
	out = append(out, 0x55, 0x55, p.Cmd, byte(len(p.Data)))
	out = append(out, p.Data...)
	return append(out, checksum(p.Cmd, p.Data), 0xaa, 0xaa)
}

// staleAfter is how long an incomplete packet is kept.
const staleAfter = 2 * time.Second

// decoder finds packets in a byte stream, across split reads and garbage.
type decoder struct {
	buf  []byte
	last time.Time
}

func be16(v int) (byte, byte) { return byte(v >> 8), byte(v) }

func u16(b []byte) int { return int(b[0])<<8 | int(b[1]) }

func (d *decoder) feed(b []byte, now time.Time) []Packet {
	if len(d.buf) > 0 && now.Sub(d.last) > staleAfter {
		d.buf = nil
	}
	d.last = now
	d.buf = append(d.buf, b...)
	var out []Packet
	keep := -1 // start of the first packet that may still become complete
	for i := 0; i < len(d.buf); {
		p, size, more := parse(d.buf[i:])
		switch {
		case size > 0:
			// A complete packet also proves that an unfinished header before it
			// was noise.
			out, keep = append(out, p), -1
			i += size
			continue
		case more && keep < 0:
			keep = i
		}
		i++
	}
	if keep < 0 {
		d.buf = nil
	} else {
		d.buf = bytes.Clone(d.buf[keep:])
	}
	return out
}

// parse reads the packet at the start of b. size is 0 when there is none, and
// more tells that further bytes could complete it.
func parse(b []byte) (p Packet, size int, more bool) {
	if b[0] != 0x55 || len(b) > 1 && b[1] != 0x55 {
		return p, 0, false
	}
	if len(b) < 4 || len(b) < int(b[3])+7 {
		return p, 0, true
	}
	n := int(b[3])
	data := b[4 : 4+n]
	if b[4+n] != checksum(b[2], data) || b[5+n] != 0xaa || b[6+n] != 0xaa {
		return p, 0, false
	}
	return Packet{Cmd: b[2], Data: bytes.Clone(data)}, n + 7, false
}
