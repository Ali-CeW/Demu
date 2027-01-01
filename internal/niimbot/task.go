package niimbot

import (
	"context"
	"errors"
	"time"

	"olfe.tr/disksentinel-pro/internal/printers"
)

// print sends a job with the sequence of this printer family and waits until
// the last copy is out.
func (s *session) print(ctx context.Context, job printers.Job, progress func(page, total int)) error {
	if progress == nil {
		progress = func(int, int) {}
	}
	b := rasterize(job, s.info.DPI, s.head, s.sideways)
	j := &task{
		session: s, ctx: ctx, b: b, copies: max(1, job.Copies), progress: progress,
		density: byte(min(max(job.Density, s.minDens), s.maxDens)), label: byte(job.LabelType),
	}
	if j.label == 0 {
		j.label = 1
	}
	s.resetPage()
	progress(1, j.copies)
	err := j.run()
	if err != nil && s.alive() {
		j.abort()
	}
	if errors.Is(err, errTimeout) {
		err = ErrNoAnswer
	}
	if err == nil {
		progress(j.copies, j.copies)
	}
	return err
}

type task struct {
	*session
	ctx            context.Context
	b              *bitmap
	copies         int
	density, label byte
	progress       func(page, total int)
	started        bool // the printer waits for an end command
}

// do sends packets that must be answered.
func (j *task) do(timeout time.Duration, ps ...Packet) error {
	for _, p := range ps {
		if err := j.takeFailure(); err != nil {
			return err
		}
		if _, err := j.ask(j.ctx, p, timeout); err != nil {
			return err
		}
	}
	return nil
}

func (j *task) begin(start ...byte) error {
	if err := j.do(j.t.answer, pkt(cmdSetDensity, j.density), pkt(cmdSetLabelType, j.label)); err != nil {
		return err
	}
	j.started = true
	return j.do(j.t.page, pkt(cmdPrintStart, start...))
}

// size builds the page size packet: rows, columns and what the family adds.
func (j *task) size(more ...byte) Packet {
	rh, rl := be16(j.b.h)
	ch, cl := be16(j.b.w)
	return pkt(cmdSetPageSize, append([]byte{rh, rl, ch, cl}, more...)...)
}

// rows sends the picture. check is for printers that confirm every 200 rows.
func (j *task) rows(check bool) error {
	for _, r := range j.b.runs() {
		if err := j.takeFailure(); err != nil {
			return err
		}
		if err := j.send(j.ctx, r.packet(j.head, check)); err != nil {
			return err
		}
		if check && r.check {
			hi, lo := be16(r.y + r.count - 1)
			switch err := j.do(j.t.answer, pkt(cmdCheckLine, hi, lo, 1)); {
			case errors.Is(err, errTimeout), errors.Is(err, errUnsupported):
				check = false // this one does not know the command
			case err != nil:
				return err
			}
		}
	}
	return nil
}

func (j *task) run() error {
	ch, cl := be16(j.copies)
	switch j.task {
	case taskV4:
		if err := j.do(j.t.answer, pkt(cmdSetLabelType, j.label), pkt(cmdSetDensity, j.density)); err != nil {
			return err
		}
		j.started = true
		if err := j.do(j.t.page, pkt(cmdPrintStart, ch, cl, 0, 0, 0, 0, 0, 1, 0)); err != nil {
			return err
		}
		// Over Bluetooth the B21 Pro ignores the first packet after the start,
		// so send one that does not matter.
		if err := j.send(j.ctx, pkt(cmdPrintStatus, 1)); err != nil {
			return err
		}
		if err := j.do(j.t.page, j.size(ch, cl, 0, 0, 0, 0, 0, 0, 0)); err != nil {
			return err
		}
		if err := j.page(false); err != nil {
			return err
		}
		if err := j.waitStatus(); err != nil {
			return err
		}
		if err := j.end(); err != nil {
			return err
		}
		// The same happens after the end.
		return j.send(j.ctx, pkt(cmdHeartbeat, 1))

	case taskB1, taskH1S:
		start, size := []byte{ch, cl, 0, 0, 0, 0, 0}, []byte{ch, cl}
		if j.task == taskH1S {
			start, size = start[:2], []byte{ch, cl, 0, 0, 0}
		}
		if err := j.begin(start...); err != nil {
			return err
		}
		if err := j.do(j.t.page, pkt(cmdPageStart, 1), j.size(size...)); err != nil {
			return err
		}
		if err := j.page(false); err != nil {
			return err
		}
		if err := j.waitStatus(); err != nil {
			return err
		}
		return j.end()

	case taskD110, taskD11:
		if err := j.begin(1); err != nil {
			return err
		}
		size := j.size()
		if j.task == taskD11 {
			size.Data = size.Data[:2]
		}
		if err := j.do(j.t.page, pkt(cmdPrintClear, 1), pkt(cmdPageStart, 1), size, pkt(cmdQuantity, ch, cl)); err != nil {
			return err
		}
		if err := j.page(false); err != nil {
			return err
		}
		if j.task == taskD110 {
			if err := j.waitStatus(); err != nil {
				return err
			}
		} else if err := j.waitIndex(); err != nil {
			return err
		}
		return j.end()

	default: // taskB21 and taskB21L2 print every copy as a page of its own
		if err := j.begin(1); err != nil {
			return err
		}
		for n := 1; n <= j.copies; n++ {
			j.progress(n, j.copies)
			if j.task == taskB21L2 {
				if err := j.until(pkt(cmdPageStart, 1)); err != nil {
					return err
				}
			} else if err := j.do(j.t.page, pkt(cmdPageStart, 1)); err != nil {
				return err
			}
			if err := j.do(j.t.page, j.size()); err != nil {
				return err
			}
			if err := j.page(true); err != nil {
				return err
			}
			if j.task == taskB21L2 {
				if err := j.until(pkt(cmdPageEnd, 1)); err != nil {
					return err
				}
			}
		}
		return j.end()
	}
}

// page sends the rows and the end of the page.
func (j *task) page(check bool) error {
	if err := j.rows(check); err != nil {
		return err
	}
	return j.do(j.t.page, pkt(cmdPageEnd, 1))
}

// until repeats a command until the printer says yes.
func (j *task) until(p Packet) error {
	deadline := time.Now().Add(j.t.stall)
	for {
		if err := j.takeFailure(); err != nil {
			return err
		}
		r, err := j.ask(j.ctx, p, j.t.answer)
		if err != nil && !errors.Is(err, errTimeout) {
			return err
		}
		if err == nil && (len(r.Data) == 0 || r.Data[0] == 1) {
			return nil
		}
		if time.Now().After(deadline) {
			return ErrStalled
		}
		if err := j.sleep(j.ctx, j.t.poll); err != nil {
			return err
		}
	}
}

// end closes the job. Old printers refuse it until the paper has moved out.
func (j *task) end() error {
	if err := j.until(pkt(cmdPrintEnd, 1)); err != nil {
		return err
	}
	j.started = false
	return nil
}

// waitStatus asks for the progress until all copies are printed.
func (j *task) waitStatus() error {
	last, moved := [3]int{-1}, time.Now()
	for {
		if err := j.sleep(j.ctx, j.t.poll); err != nil {
			return err
		}
		if err := j.takeFailure(); err != nil {
			return err
		}
		r, err := j.ask(j.ctx, pkt(cmdPrintStatus, 1), j.t.answer)
		if err != nil && !errors.Is(err, errTimeout) {
			return err
		}
		if err == nil && len(r.Data) >= 4 {
			if len(r.Data) == 10 && r.Data[6] != 0 {
				return printerError(r.Data[6])
			}
			now := [3]int{u16(r.Data), int(r.Data[2]), int(r.Data[3])}
			if now != last {
				last, moved = now, time.Now()
			}
			if now[0] >= j.copies {
				return nil
			}
			j.progress(now[0]+1, j.copies)
		}
		if time.Since(moved) > j.t.stall {
			return ErrStalled
		}
	}
}

// waitIndex waits for the page numbers the first D11 announces by itself.
// Firmware that stays silent is left to the end command.
func (j *task) waitIndex() error {
	last, moved := 0, time.Now()
	for {
		n := j.pageIndex()
		if n >= j.copies {
			return nil
		}
		if n != last {
			last, moved = n, time.Now()
			j.progress(n+1, j.copies)
		}
		if err := j.takeFailure(); err != nil {
			return err
		}
		if time.Since(moved) > j.t.stall/6 {
			return nil
		}
		if err := j.sleep(j.ctx, j.t.poll/3); err != nil {
			return err
		}
	}
}

// abort leaves the printer ready for the next job after an error or a cancel.
func (j *task) abort() {
	if !j.started {
		return
	}
	ctx, stop := context.WithTimeout(context.Background(), 3*j.t.answer)
	defer stop()
	if j.ctx.Err() != nil {
		_, _ = j.ask(ctx, pkt(cmdCancelPrint, 1), j.t.answer)
	}
	_, _ = j.ask(ctx, pkt(cmdPrintEnd, 1), j.t.answer)
	_ = j.send(ctx, pkt(cmdHeartbeat, 1))
}
