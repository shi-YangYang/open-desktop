package session

import "time"

// A high propagation delay is not itself a queue. Measure excess time
// above the recent path floor and require feedback spanning several real
// frame intervals. A burst of ACKs after one delayed packet is one event.
type relayPressure struct {
	floor                        time.Duration
	last, since, sent, holdUntil time.Time
	samples                      int
}

func (p *relayPressure) clearRun() {
	p.since, p.sent = time.Time{}, time.Time{}
	p.samples = 0
}

func (p *relayPressure) update(now, sent time.Time, sync bool) (busy, reduce bool) {
	elapsed := now.Sub(p.last)
	if elapsed < 0 || elapsed >= time.Second {
		*p = relayPressure{}
	}
	p.last = now
	if sync {
		p.clearRun()
		// Never treat serializing a single sync picture as a trend.
		p.holdUntil = now.Add(90 * time.Millisecond)
		return false, false
	}
	rtt := now.Sub(sent)
	if rtt <= 0 || now.Before(p.holdUntil) {
		return false, false
	}
	if p.floor == 0 || rtt < p.floor {
		p.floor = rtt
	} else {
		// Let an old minimum expire gradually (one millisecond per second).
		p.floor = min(rtt, p.floor+elapsed/1000)
	}
	if rtt <= p.floor+20*time.Millisecond {
		p.clearRun()
		return false, false
	}
	if p.since.IsZero() {
		p.since, p.sent = now, sent
	}
	p.samples++
	if p.samples >= 5 && now.Sub(p.since) >= 80*time.Millisecond && sent.Sub(p.sent) >= 65*time.Millisecond {
		p.clearRun()
		return true, true
	}
	return true, false
}

// Keep JPEG's existing absolute latency limits. AVC changes rate in place:
// one stalled decoder, a large IDR, or a long fixed RTT is not a queue.
func (w *window) observeAVC(frame flight, now time.Time) {
	busy, reduce := w.pressure.update(now, frame.sent, frame.avcSync)
	rtt := now.Sub(frame.sent)
	switch {
	case frame.avcSync || now.Before(w.pressure.holdUntil):
		w.slowACKs = 0
	case !busy:
		w.observe(min(rtt, 240*time.Millisecond), frame.size, now)
	default:
		w.slowACKs = 0
		w.healthySince = time.Time{}
		if reduce && now.Sub(w.changed) >= 600*time.Millisecond {
			budget := w.rate * 3 / 4
			if rtt > 240*time.Millisecond {
				budget = w.rate * 2 / 3
			}
			w.rate = max(550_000, budget)
			w.changed = now
		}
	}
}
