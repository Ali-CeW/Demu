// Package rate measures how fast a counter grows.
package rate

import "time"

const window = 6 * time.Second

type point struct {
	t time.Time
	n int64
}

// Meter keeps the last few seconds of a counter. The zero value is ready.
type Meter struct{ p []point }

// Add records the counter and returns its growth per second over the last
// seconds, 0 as long as there is too little to tell.
func (m *Meter) Add(t time.Time, n int64) float64 {
	if l := len(m.p); l > 0 && n < m.p[l-1].n {
		m.p = nil // the counter started again
	}
	m.p = append(m.p, point{t, n})
	for len(m.p) > 2 && t.Sub(m.p[1].t) >= window {
		m.p = m.p[1:]
	}
	d := t.Sub(m.p[0].t).Seconds()
	if d < 0.5 {
		return 0
	}
	return float64(n-m.p[0].n) / d
}

// Left estimates the seconds until the rest is done, -1 when that is unknown.
func Left(rest int64, perSecond float64) int64 {
	if rest <= 0 {
		return 0
	}
	if perSecond < 1 {
		return -1
	}
	return int64(float64(rest)/perSecond + 0.5)
}
