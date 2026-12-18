package session

import (
	"context"
	"strings"
	"sync"
	"time"
)

// Keep the capture geometry stable. Adjust the coded byte budget to
// observed delivery pressure, not to the first slow independent frame.
const (
	relayMaxRate   = 1_700_000
	relayStartRate = relayMaxRate
	relayStep      = 150_000
	relayMaxFPS    = 72
)

// Count from the very first send (even if the viewer never acknowledges).
// A backlog can consist of one very large IDR or many tiny P pictures.
type flight struct {
	id      string
	sent    time.Time
	size    int
	avc     bool
	avcSync bool
}
type window struct {
	sync.Mutex
	pending               []flight
	bytes                 int
	keyNeeded, direct     bool
	suspended             bool // survives direct-to-relay resets until the next selection
	rate                  int
	healthySince, changed time.Time
	ackTime               time.Duration
	slowACKs              int
	pressure              relayPressure
	wakeup                chan struct{}
	epoch                 uint64
}

func (w *window) reset() {
	w.Lock()
	defer w.Unlock()
	w.discardLocked()
	w.direct = false
	w.rate = relayStartRate
	w.changed = time.Time{}
}

func (w *window) waitLocked() <-chan struct{} {
	if w.wakeup == nil {
		w.wakeup = make(chan struct{})
	}
	return w.wakeup
}

func (w *window) wakeLocked() {
	if w.wakeup != nil {
		close(w.wakeup)
		w.wakeup = nil
	}
}

func (w *window) discardLocked() {
	w.epoch++
	clear(w.pending)
	w.pending = w.pending[:0]
	w.bytes = 0
	w.keyNeeded = true
	w.slowACKs = 0
	w.ackTime = 0
	w.pressure = relayPressure{}
	w.healthySince = time.Time{}
	w.wakeLocked()
}

// Reject final frames racing a tab switch under the same lock as reserve.
// A paused receiver deliberately drops late frames without an ACK.
func (w *window) suspend(paused bool) {
	w.Lock()
	defer w.Unlock()
	w.suspended = paused
	w.discardLocked()
}

func (w *window) refresh() {
	w.Lock()
	defer w.Unlock()
	w.discardLocked()
}

func (w *window) age(now time.Time) time.Duration {
	if len(w.pending) == 0 {
		return 0
	}
	return now.Sub(w.pending[0].sent)
}
func (w *window) blocked(now time.Time, nextBytes int) bool {
	if w.direct {
		return len(w.pending) >= 12 || w.bytes >= 384<<10 || w.age(now) >= 300*time.Millisecond
	}
	// Four frames until an actual ACK arrives. A 180 ms round trip at 72 Hz
	// needs thirteen slots. Bound both the time and bytes in flight, including
	// when a single slow IDR temporarily increases the measured delay.
	rtt := w.ackTime
	if now.Before(w.pressure.drainUntil) {
		// After a measured slowdown, don't treat the queue as extra
		// propagation delay and immediately fill it back up.
		rtt = min(rtt, w.pressure.beforeGrowth)
	}
	depth := min(14, max(4, int((rtt*relayMaxFPS+time.Second-1)/time.Second)+1))
	bdp := int(int64(w.rate) * int64(w.ackTime) / int64(8*time.Second))
	bytes := min(224<<10, max(96<<10, bdp+24<<10))
	// An occasional sync picture can fill the byte window on a healthy
	// path. Allow up to two further short samples while its ACK is in
	// flight. No allowance on startup, missing feedback or slow links.
	if len(w.pending) > 0 && len(w.pending) < 3 && w.pending[0].avcSync &&
		w.ackTime > 0 && w.ackTime <= 55*time.Millisecond && w.age(now) < 55*time.Millisecond {
		extraLimit := min(224<<10, w.pending[0].size+(16<<10))
		if w.bytes+nextBytes <= extraLimit {
			bytes = max(bytes, extraLimit)
		}
	}
	age := min(340*time.Millisecond, max(220*time.Millisecond, w.ackTime+70*time.Millisecond))
	return len(w.pending) >= depth || w.bytes >= bytes || w.age(now) >= age
}

// A keyframe is independent. Never resume a dropped prediction chain on a delta.
func (w *window) reserve(id string, n int, key, direct bool, now time.Time) bool {
	w.Lock()
	defer w.Unlock()
	return w.reserveLocked(id, n, key, direct, now, false)
}

// An AVC encoder can produce a reference before the previous IDR is ACKed.
// Hold just the current access unit on the producer, not a queue of pictures.
// A true timeout still breaks the chain and requires the next IDR. The
// network reader, input lane and Stop never wait on the encoder's deadline.
func (w *window) reserveAVC(ctx context.Context, id string, n int, key bool) bool {
	w.Lock()
	defer w.Unlock()
	now := time.Now()
	if !w.direct && !w.keyNeeded && w.blocked(now, n) {
		epoch := w.epoch
		limit := now.Add(160 * time.Millisecond)
		if hard := w.pending[0].sent.Add(350 * time.Millisecond); hard.Before(limit) {
			limit = hard
		}
		for w.blocked(now, n) && now.Before(limit) {
			wake := w.waitLocked()
			w.Unlock()
			select {
			case <-wake:
			case <-ctx.Done():
			case <-time.After(limit.Sub(now)):
			}
			w.Lock()
			if w.epoch != epoch || ctx.Err() != nil {
				return false
			}
			now = time.Now()
		}
	}
	return ctx.Err() == nil && w.reserveLocked(id, n, key, false, now, true)
}

func (w *window) reserveLocked(id string, n int, key, direct bool, now time.Time, avc bool) bool {
	if w.suspended {
		return false
	}
	if w.direct != direct {
		w.discardLocked()
		w.direct = direct
	}
	if w.blocked(now, n) {
		w.keyNeeded = true
		return false
	}
	if !key && w.keyNeeded {
		return false
	}
	w.keyNeeded = false
	w.pending = append(w.pending, flight{id: id, sent: now, size: n, avc: avc, avcSync: avc && key})
	w.bytes += n
	return true
}
func (w *window) seen(id string, now time.Time) {
	w.Lock()
	defer w.Unlock()
	for i, p := range w.pending {
		if !strings.EqualFold(p.id, id) {
			continue
		}
		if !w.direct {
			rtt := now.Sub(p.sent)
			if p.avc {
				w.observeAVC(p, now)
			} else {
				w.observe(rtt, p.size, now)
			}
			// React quickly to a delayed keyframe, then retire the extra
			// allowance over several healthy acknowledgments.
			sample := min(300*time.Millisecond, max(0, rtt))
			w.ackTime = max(sample, (7*w.ackTime+sample)/8)
		}
		for _, f := range w.pending[:i+1] {
			w.bytes -= f.size
		}
		n := copy(w.pending, w.pending[i+1:])
		clear(w.pending[n:])
		w.pending = w.pending[:n]
		w.wakeLocked()
		return
	}
}

// Only positive evidence of actual decoding can increase the bitrate.
// Use the sender's monotonic clock, never a mobile device's wall clock.
func (w *window) observe(rtt time.Duration, size int, now time.Time) {
	// A single IDR can take longer to serialize than a delta. Restarting
	// an encoder for each such spike just generates another large IDR.
	if rtt <= 240*time.Millisecond {
		w.slowACKs = 0
	}
	switch {
	case rtt > 240*time.Millisecond:
		w.healthySince = time.Time{}
		w.slowACKs++
		if w.slowACKs < 3 && size < 96<<10 && rtt < 350*time.Millisecond {
			return
		}
		if now.Sub(w.changed) >= time.Second {
			w.rate = max(550_000, w.rate*2/3)
			w.changed = now
		}
	case rtt < 130*time.Millisecond:
		w.recoverRate(now)
	default:
		w.healthySince = time.Time{}
	}
}

func (w *window) recoverRate(now time.Time) {
	if w.healthySince.IsZero() {
		w.healthySince = now
	}
	if w.rate < relayMaxRate && now.Sub(w.healthySince) >= 4*time.Second {
		w.rate = min(relayMaxRate, w.rate+relayStep)
		w.changed = now
		w.healthySince = now
	}
}
