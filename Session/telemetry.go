package session

import (
	"encoding/json"
	"strconv"
	"sync/atomic"
	"time"
)

type probeTime struct {
	id    string
	start time.Time
}

// A tab can outlive several transports. Only duration and byte totals follow
// the link; RTT, frame counts and bitrate belong to the current transport.
type sessionUsage struct {
	started time.Time
	bytes   uint64
}

type telemetry struct {
	ready           atomic.Bool
	drawn, received atomic.Uint64
	pending         atomic.Pointer[probeTime]
	result          atomic.Int64 // store RTT+1 so an absent echo isn't reported as zero

	usage sessionUsage
}
type measurement struct {
	RTT           int64  `json:"rtt"`
	FPS           int    `json:"fps"`
	Kbps          int    `json:"kbps"`
	ElapsedSec    int64  `json:"elapsedSec"`
	ReceivedBytes uint64 `json:"receivedBytes"`
}

func (t *telemetry) observe(id string, now time.Time) {
	p := t.pending.Load()
	if p == nil || p.id != id || now.Before(p.start) || !t.pending.CompareAndSwap(p, nil) {
		return
	}
	t.result.Store(now.Sub(p.start).Milliseconds() + 1)
}
func (t *telemetry) sample(now time.Time, period time.Duration) measurement {
	seconds := max(period.Seconds(), 0.001)
	received := t.received.Swap(0)
	t.usage.bytes += received
	return measurement{
		RTT:           t.result.Swap(0) - 1,
		FPS:           int(float64(t.drawn.Swap(0))/seconds + 0.5),
		Kbps:          int(float64(received)*8/1000/seconds + 0.5),
		ElapsedSec:    int64(now.Sub(t.usage.started) / time.Second),
		ReceivedBytes: t.usage.bytes,
	}
}

// Called after serve has joined the reader and sampler. Include the last
// partial interval even when no stats event reached the UI before a drop.
func (t *telemetry) finish() sessionUsage {
	t.usage.bytes += t.received.Swap(0)
	return t.usage
}

// Measure round trips on the same channel as interactive events.
func (c *connection) publishStats(now time.Time, period time.Duration) {
	s := &c.stats
	msg, _ := json.Marshal(s.sample(now, period))
	// Never put control or video behind a telemetry event.
	select {
	case c.owner.events <- &Event{Kind: "stats", Body: string(msg)}:
	default:
	}
	if old := s.pending.Load(); old != nil && now.Sub(old.start) < 3*time.Second {
		return
	}
	probe := &probeTime{id: strconv.FormatInt(now.UnixNano(), 36), start: time.Now()}
	s.pending.Store(probe)
	if c.send("probe", probe.id, nil) != nil {
		c.stop()
	}
}
