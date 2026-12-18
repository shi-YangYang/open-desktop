package session

import "time"

// A high propagation delay is not itself a queue. Compare ACK spacing
// with the original sending cadence. A burst of ACKs after one delayed
// packet must not look like a bandwidth collapse.
type relayPressure struct {
	floor, low, beforeGrowth            time.Duration
	last, bucket, holdUntil, drainUntil time.Time
	since, sent                         time.Time
	samples                             int
}

func (p *relayPressure) clearRun() {
	p.since, p.sent = time.Time{}, time.Time{}
	p.samples = 0
}

// Keep the minimum of the current and previous second. This lets a new
// stable route replace an old, faster path without penalizing it forever.
func (p *relayPressure) minimum(now time.Time, rtt time.Duration) time.Duration {
	if now.Sub(p.bucket) >= time.Second {
		p.floor, p.low, p.bucket = p.low, 0, now
	}
	if p.low == 0 || rtt < p.low {
		p.low = rtt
	}
	if p.floor == 0 || rtt < p.floor {
		p.floor = rtt
	}
	return p.floor
}

func (w *window) observeAVC(frame flight, now time.Time) {
	p := &w.pressure
	w.slowACKs = 0
	if now.Before(p.last) || now.Sub(p.last) >= time.Second {
		*p = relayPressure{}
		w.healthySince = time.Time{}
	}
	p.last = now
	if frame.avcSync {
		p.clearRun()
		p.holdUntil = now.Add(90 * time.Millisecond)
		return
	}
	rtt := now.Sub(frame.sent)
	if rtt <= 0 || now.Before(p.holdUntil) {
		return
	}
	excess := rtt - p.minimum(now, rtt)
	if excess <= 12*time.Millisecond {
		p.clearRun()
		w.recoverRate(now)
		return
	}
	if p.samples == 0 {
		p.since, p.sent = now, frame.sent
	}
	p.samples++
	if p.samples < 4 {
		return
	}
	sent, received := frame.sent.Sub(p.sent), now.Sub(p.since)
	growth := received - sent
	// Don't extrapolate throughput from one late picture. Look for
	// sustained drift or a steep increase spanning several real sends.
	steep := sent >= 40*time.Millisecond && growth >= max(12*time.Millisecond, sent/6) && excess >= 24*time.Millisecond
	if !steep && (sent < 70*time.Millisecond || received < 90*time.Millisecond) {
		return
	}
	p.clearRun()
	if growth < max(6*time.Millisecond, sent/20) {
		return
	}
	// Preserve a step in propagation delay that preceded the buildup.
	// Subtract only the queue growth observed inside this run.
	if !now.Before(p.drainUntil) {
		p.beforeGrowth = max(p.floor+20*time.Millisecond, rtt-growth)
	}
	p.drainUntil = now.Add(400 * time.Millisecond)
	w.healthySince = time.Time{}
	if now.Sub(w.changed) < 600*time.Millisecond {
		return
	}
	next := w.rate * 3 / 4
	if steep {
		// Track measured drain speed with 10% headroom. Limit the step
		// in case the ACK path itself is briefly congested.
		safe := int(int64(w.rate) * int64(sent) * 9 / (int64(received) * 10))
		next = max(w.rate/2, min(next, safe))
	}
	w.rate = max(550_000, next)
	w.changed = now
}
