package session

import (
	"encoding/json"
	"strconv"
	"sync/atomic"
	"time"
)

type probeTime struct {
	id     string
	start  time.Time
	direct bool
}
type telemetry struct {
	ready           atomic.Bool
	drawn, received atomic.Uint64
	pending         atomic.Pointer[probeTime]
	result          atomic.Int64 // store RTT+1 so an absent echo isn't reported as zero

	// Only the connection's watch loop samples intervals. Keep totals here,
	// not in the UI: a busy viewer can skip a stats event or hide a tab.
	elapsed time.Duration
	total   uint64
}
type measurement struct {
	RTT           int64  `json:"rtt"`
	FPS           int    `json:"fps"`
	Kbps          int    `json:"kbps"`
	ElapsedSec    int64  `json:"elapsedSec"`
	ReceivedBytes uint64 `json:"receivedBytes"`
}

func (t *telemetry) observe(id string, direct bool, now time.Time) {
	p := t.pending.Load()
	if p == nil || p.id != id || p.direct != direct || now.Before(p.start) || !t.pending.CompareAndSwap(p, nil) {
		return
	}
	t.result.Store(now.Sub(p.start).Milliseconds() + 1)
}
func (t *telemetry) sample(period time.Duration) measurement {
	seconds := max(period.Seconds(), 0.001)
	received := t.received.Swap(0)
	t.total += received
	t.elapsed += max(period, 0)
	return measurement{
		RTT:           t.result.Swap(0) - 1,
		FPS:           int(float64(t.drawn.Swap(0))/seconds + 0.5),
		Kbps:          int(float64(received)*8/1000/seconds + 0.5),
		ElapsedSec:    int64(t.elapsed / time.Second),
		ReceivedBytes: t.total,
	}
}

// Measure the interactive path, not the video timestamp or either device's
// wall clock. Reject samples which cross a direct/relay transition.
func (c *connection) timingMessage(kind, id string, direct bool) error {
	if direct {
		p := c.direct.Load()
		if p == nil || !p.InputReady() {
			return nil
		}
		if p.SendInput(pack(kind, id, nil)) != nil {
			c.useRelay()
		}
		return nil
	}
	return c.send(kind, id, nil)
}
func (c *connection) publishStats(now time.Time, period time.Duration) {
	s := &c.stats
	msg, _ := json.Marshal(s.sample(period))
	// Never put control or video behind a telemetry event.
	select {
	case c.owner.events <- &Event{Kind: "stats", Body: string(msg)}:
	default:
	}
	if old := s.pending.Load(); old != nil && now.Sub(old.start) < 3*time.Second {
		return
	}
	p := c.direct.Load()
	probe := &probeTime{id: strconv.FormatInt(now.UnixNano(), 36), start: time.Now(), direct: p != nil && p.InputReady()}
	s.pending.Store(probe)
	if c.timingMessage("probe", probe.id, probe.direct) != nil {
		c.stop()
	}
}
