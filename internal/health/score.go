package health

import (
	"fmt"
	"slices"
)

// rating collects penalties and limits of the 0-100 health score.
type rating struct {
	score    int
	caps     []int  // applied after all penalties
	atLeast  string // lowest allowed severity, used for heat
	problems []string
}

func (r *rating) penalty(points int, format string, args ...any) {
	r.score -= points
	r.problems = append(r.problems, fmt.Sprintf(format, args...))
}

func (r *rating) limit(score int, format string, args ...any) {
	r.caps = append(r.caps, score)
	r.problems = append(r.problems, fmt.Sprintf(format, args...))
}

func (r *rating) life(left *int) {
	if left == nil {
		return
	}
	r.score = min(r.score, *left)
	if *left < 20 {
		r.problems = append(r.problems, fmt.Sprintf("Remaining life is %d%%", *left))
	}
}

func (r *rating) heat(t *int, limit int) {
	if t != nil && *t >= limit {
		r.atLeast = StatusWarning
		r.problems = append(r.problems, fmt.Sprintf("High temperature: %d °C", *t))
	}
}

func (r *rating) finish(d *Disk) {
	d.Health = max(0, slices.Min(append(r.caps, r.score, 100)))
	switch {
	case d.Health >= 80:
		d.Status = StatusGood
	case d.Health >= 50:
		d.Status = StatusWarning
	default:
		d.Status = StatusCritical
	}
	if d.Status == StatusGood && r.atLeast != "" {
		d.Status = r.atLeast
	}
	d.Problems = r.problems
}

// scaled is base + step*n, limited to top.
func scaled(n uint64, base, step, top int) int {
	if n >= uint64(top) {
		return top
	}
	return min(base+step*int(n), top)
}

func rateATA(d *Disk, at map[int]Attribute) {
	r := rating{score: 100}
	for _, a := range d.Attributes {
		if a.Threshold == 0 || a.Current > a.Threshold {
			continue
		}
		if a.PreFail {
			r.limit(10, "The disk predicts its own failure: %s", a.Name)
		} else if a.ID != 190 && a.ID != 194 { // heat is rated from the real temperature
			r.penalty(10, "Below the limit set by the maker: %s", a.Name)
		}
	}
	r.life(d.LifeRemainingPercent)
	value := func(id int) uint64 {
		if a, ok := at[id]; ok {
			return count(a)
		}
		return 0
	}
	if n := value(5); n > 0 {
		r.penalty(scaled(n, 0, 2, 60), "Reallocated sectors: %d", n)
	}
	pending, lost := value(197), value(198)
	if pending > 0 {
		r.penalty(scaled(pending, 20, 2, 60), "Pending sectors: %d", pending)
	}
	if lost > 0 {
		points := scaled(lost, 20, 2, 60)
		if pending > 0 { // mostly the same sectors, do not count them twice
			points = 5
		}
		r.penalty(points, "Uncorrectable sectors: %d", lost)
	}
	if n := value(187); n > 0 {
		r.penalty(scaled(n, 5, 1, 40), "Reported uncorrectable errors: %d", n)
	}
	if n := value(10); n > 0 && d.MediaType != "SSD" {
		r.penalty(scaled(n, 10, 5, 40), "Spin retries: %d", n)
	}
	if n := value(184); n > 0 {
		r.penalty(scaled(n, 20, 5, 50), "End-to-end errors: %d", n)
	}
	if n := value(199); n > 0 { // usually the cable, and the counter never goes back
		r.penalty(scaled(n/10, 1, 1, 10), "Interface CRC errors, check the cable: %d", n)
	}
	r.heat(d.TemperatureC, 55)
	r.finish(d)
}

func rateNVMe(d *Disk) {
	n := d.NVMe
	r := rating{score: 100}
	r.life(d.LifeRemainingPercent)
	spare := n.AvailableSpareThreshold > 0 && n.AvailableSpare < n.AvailableSpareThreshold
	if n.CriticalWarning&1 != 0 || spare {
		r.limit(30, "Spare area is low: %d%%", n.AvailableSpare)
	}
	if n.CriticalWarning&2 != 0 {
		r.atLeast = StatusWarning
		r.problems = append(r.problems, "Temperature is outside the limits of the disk")
	}
	if n.CriticalWarning&4 != 0 {
		r.limit(10, "The disk reports reduced reliability")
	}
	if n.CriticalWarning&8 != 0 {
		r.limit(10, "The disk has become read-only")
	}
	if n.CriticalWarning&16 != 0 {
		r.limit(60, "The cache backup of the disk has failed")
	}
	if n.MediaErrors > 0 {
		r.penalty(scaled(n.MediaErrors, 10, 2, 50), "Media errors: %d", n.MediaErrors)
	}
	r.heat(d.TemperatureC, 70)
	r.finish(d)
}

func rateSCSI(d *Disk) {
	h := d.SCSI
	r := rating{score: 100}
	if h.FailurePredicted {
		r.limit(10, "The disk predicts its own failure: %s", fmt.Sprintf("%02Xh/%02Xh", h.InfoExceptionASC, h.InfoExceptionASCQ))
	}
	r.life(d.LifeRemainingPercent)
	if h.GrownDefects != nil && *h.GrownDefects > 0 {
		r.penalty(scaled(*h.GrownDefects, 0, 2, 60), "Reallocated sectors: %d", *h.GrownDefects)
	}
	if n := h.ReadUncorrectedErrors; n != nil && *n > 0 {
		r.penalty(scaled(*n, 10, 2, 40), "Uncorrected read errors: %d", *n)
	}
	if n := h.WriteUncorrectedErrors; n != nil && *n > 0 {
		r.penalty(scaled(*n, 20, 2, 50), "Uncorrected write errors: %d", *n)
	}
	limit := 55
	if h.ReferenceTemperatureC != nil {
		limit = *h.ReferenceTemperatureC
	}
	r.heat(d.TemperatureC, limit)
	r.finish(d)
}
