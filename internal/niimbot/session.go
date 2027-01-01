package niimbot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"olfe.tr/disksentinel-pro/internal/printers"
)

// timing holds the waits of a session, shortened by the tests.
type timing struct {
	gap    time.Duration // before each packet
	answer time.Duration // for an ordinary answer
	page   time.Duration // for an answer while a page is sent
	poll   time.Duration // between progress questions
	stall  time.Duration // without any progress before giving up
}

var defaultTiming = timing{
	gap: packetGap, answer: time.Second, page: 10 * time.Second,
	poll: 100 * time.Millisecond, stall: 30 * time.Second,
}

// session is an open connection to one printer. Its methods must not run at
// the same time; the backend takes care of that.
type session struct {
	*conn
	id       string
	t        timing
	modelID  int
	protocol int
	task     taskKind
	head     int
	sideways bool
	minDens  int
	maxDens  int
	info     printers.Info
}

// handshake identifies the printer behind the link.
func handshake(ctx context.Context, c *conn, id string, t timing) (*session, error) {
	s := &session{conn: c, id: id, t: t}
	r, err := s.retry(ctx, pkt(cmdConnect, 1), 3)
	if errors.Is(err, errTimeout) {
		return nil, ErrNoAnswer
	}
	if errors.Is(err, errUnsupported) {
		return nil, ErrNotPrinter
	}
	if err != nil {
		return nil, err
	}
	if len(r.Data) == 0 || r.Data[0] == 0 {
		return nil, ErrRefused
	}
	switch r.Data[0] {
	case 2:
		s.protocol = 1
	case 3:
		if r, err := s.retry(ctx, pkt(cmdStatusData, 1), 2); err == nil {
			s.protocol = protocolVersion(r.Data)
		}
	}
	r, err = s.retry(ctx, pkt(cmdPrinterInfo, infoModel), 3)
	switch {
	case errors.Is(err, errTimeout):
		return nil, ErrNoAnswer
	case err != nil:
		return nil, err
	case len(r.Data) == 1:
		s.modelID = int(r.Data[0]) << 8
	case len(r.Data) >= 2:
		s.modelID = u16(r.Data)
	}
	m, known := modelByID(s.modelID)
	if !known {
		m = model{name: fmt.Sprintf("NIIMBOT %d", s.modelID), dpi: 203, minDens: 1, maxDens: 5}
	}
	s.head, s.sideways, s.minDens, s.maxDens = m.head, m.sideways, m.minDens, m.maxDens
	s.info = printers.Info{Model: m.name, DPI: m.dpi}
	s.task = pickTask(s.modelID, s.protocol)
	if l, ok := c.rw.(interface{ viaUSB() bool }); ok && l.viaUSB() && s.protocol >= 4 {
		c.gap = min(c.gap, usbGap)
	}

	if r, err := s.ask(ctx, pkt(cmdPrinterInfo, infoSerial), t.answer); err == nil {
		s.info.Serial = serialText(r.Data)
	}
	if r, err := s.ask(ctx, pkt(cmdPrinterInfo, infoBattery), t.answer); err == nil && len(r.Data) > 0 {
		s.info.Battery = batteryPercent(r.Data[0])
	}
	if s.protocol >= 4 {
		if r, err := s.ask(ctx, pkt(cmdCapabilities, 1), t.answer); err == nil {
			s.capabilities(r.Data)
		}
	}
	// Firmware and print head in one answer; older printers only know the first.
	if r, err := s.ask(ctx, pkt(cmdHeartbeat, 3), t.answer); err == nil && len(r.Data) == 10 && (r.Cmd == 0xde || r.Cmd == 0xdf) {
		s.info.Firmware = versionText(r.Data[2:4])
		if px := u16(r.Data[4:]); px >= 48 {
			s.head = px
		}
		switch r.Data[6] {
		case 2:
			s.info.DPI = 203
		case 3:
			s.info.DPI = 300
		}
	} else if r, err := s.ask(ctx, pkt(cmdPrinterInfo, infoFirmware), t.answer); err == nil && len(r.Data) == 2 {
		s.info.Firmware = versionText(r.Data)
	}
	s.info.PrintheadPx = s.head
	if err := s.heartbeat(ctx); errors.Is(err, ErrLost) {
		return nil, err
	}
	s.readPaper(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !s.alive() {
		return nil, ErrLost
	}
	return s, nil
}

// retry repeats a question that got no answer.
func (s *session) retry(ctx context.Context, p Packet, tries int) (r Packet, err error) {
	for ; tries > 0; tries-- {
		if r, err = s.ask(ctx, p, s.t.answer); !errors.Is(err, errTimeout) {
			break
		}
	}
	return r, err
}

func protocolVersion(d []byte) int {
	if len(d) < 13 {
		return 0
	}
	switch n := int(d[11])*100 + int(d[12]); {
	case n >= 302:
		return 5
	case n >= 300:
		return 4
	case n >= 204:
		return 3
	}
	return 0
}

func versionText(d []byte) string { return fmt.Sprintf("%.2f", float64(d[0])+float64(d[1])/100) }

func serialText(d []byte) string {
	if len(d) >= 8 {
		return strings.TrimSpace(strings.Map(func(r rune) rune {
			if r < ' ' || r > '~' {
				return -1
			}
			return r
		}, string(d)))
	}
	if len(d) >= 4 {
		return fmt.Sprintf("%X", d[:4])
	}
	return ""
}

// batteryPercent converts the charge, which some models give in quarters.
func batteryPercent(b byte) *int {
	v := int(b)
	if v <= 4 {
		v *= 25
	}
	v = min(v, 100)
	return &v
}

// capabilities reads the list of type, length, value entries of new printers.
func (s *session) capabilities(d []byte) {
	for len(d) >= 2 && len(d) >= 2+int(d[1]) {
		v := d[2 : 2+d[1]]
		switch {
		case d[0] == 0x04 && len(v) == 2:
			if u16(v) >= 290 && u16(v) <= 310 {
				s.info.DPI = 300
			} else if u16(v) >= 190 && u16(v) <= 210 {
				s.info.DPI = 203
			}
		case d[0] == 0x07 && len(v) == 2 && v[1] >= 1 && v[0] >= v[1]:
			s.minDens, s.maxDens = int(v[1]), int(v[0])
		case d[0] == 0x0a && len(v) == 2 && u16(v) >= 48:
			s.head = u16(v)
		}
		d = d[2+d[1]:]
	}
}

// Models whose older heartbeat reports the lid the other way round.
var invertedLid = map[int]bool{
	512: true, 513: true, 514: true, 2304: true, 1792: true, 3584: true, 5120: true,
	2560: true, 3840: true, 4352: true, 272: true, 273: true, 274: true,
}

// heartbeat refreshes battery, lid and paper state.
func (s *session) heartbeat(ctx context.Context) error {
	kind := byte(1)
	if s.protocol >= 3 {
		kind = 4
	}
	r, err := s.ask(ctx, pkt(cmdHeartbeat, kind), s.t.answer)
	if err != nil {
		if errors.Is(err, errUnsupported) {
			return nil // it answers, so it is alive
		}
		return err
	}
	d, lid, power, paper := r.Data, -1, -1, -1
	switch {
	case r.Cmd == 0xd9 && len(d) >= 9:
		power, lid, paper = 2, 4, 5
	case r.Cmd == 0xdd && len(d) == 10:
		lid, power = 8, 9
	case r.Cmd == 0xdd && len(d) == 13:
		lid, power, paper = 9, 10, 11
	case r.Cmd == 0xdd && len(d) == 19:
		lid, power, paper = 15, 16, 17
	case r.Cmd == 0xdd && len(d) == 20:
		paper = 18
	}
	if power >= 0 {
		s.info.Battery = batteryPercent(d[power])
	}
	if lid >= 0 {
		closed := (d[lid] == 0) != (r.Cmd == 0xdd && invertedLid[s.modelID])
		s.info.LidClosed = &closed
	}
	if paper >= 0 {
		in := d[paper] == 0
		s.info.PaperInserted = &in
	}
	return nil
}

// readPaper asks for the label size. Only some printers know it, from the RFID
// tag of the roll or from their own measurement.
func (s *session) readPaper(ctx context.Context) {
	s.info.LabelWidthMm, s.info.LabelHeightMm = 0, 0
	r, err := s.ask(ctx, pkt(cmdPaperInfo, 1), s.t.answer)
	if err != nil || len(r.Data) != 18 {
		return
	}
	d := r.Data
	gap, height, width := float64(u16(d[5:]))/10, float64(u16(d[7:]))/10, float64(u16(d[11:]))/10
	if s.modelID == 785 { // the B21 Pro counts the gap as part of the label
		height -= gap
	}
	if width < 5 || width > 300 || height < 5 || height > 300 {
		return
	}
	if s.sideways {
		width, height = height, width
	}
	s.info.LabelWidthMm, s.info.LabelHeightMm = width, height
}

// ready refuses a job early when the printer clearly cannot print. Only the
// newer heartbeat is trusted for this, older models disagree about its meaning.
func (s *session) ready() error {
	if s.protocol < 3 {
		return nil
	}
	if s.info.LidClosed != nil && !*s.info.LidClosed {
		return ErrLidOpen
	}
	if s.info.PaperInserted != nil && !*s.info.PaperInserted {
		return ErrNoPaper
	}
	return nil
}
