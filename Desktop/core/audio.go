package desktop

import (
	"context"
	"math"
	"sync"

	"spark-sharkode/Session"
)

type audioHub struct {
	mu         sync.Mutex
	owner      *session.Link
	cancel     context.CancelFunc
	generation uint64
	capture    func(context.Context, func(), func([]byte)) error
}

func (a *audioHub) allowed(l *session.Link) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return l != nil && a.owner == l
}
func (a *audioHub) playing(l *session.Link) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return l != nil && a.owner == l && a.cancel != nil
}
func (a *audioHub) arm(l *session.Link) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.capture != nil {
		a.owner = l
	}
}
func (a *audioHub) detach(l *session.Link) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.owner != l {
		return
	}
	a.generation++
	if a.cancel != nil {
		a.cancel()
	}
	a.owner = nil
	a.cancel = nil
}
func (a *audioHub) request(l *session.Link, on bool) {
	a.mu.Lock()
	if a.owner != l || !on {
		if a.owner == l && a.cancel != nil {
			a.generation++
			a.cancel()
			a.cancel = nil
		}
		a.mu.Unlock()
		// Viewers mute locally before requesting a stop. Echoing it would
		// silence a newer playback if the user has already switched back.
		if on {
			_ = sendAux(l, object{"type": "sound", "enabled": false})
		}
		return
	}
	if a.cancel != nil {
		a.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.generation++
	epoch := a.generation
	a.mu.Unlock()
	go func() {
		defer cancel()
		// Never block WASAPI's capture thread behind network congestion.
		packets := make(chan []byte, 2)
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case block := <-packets:
					if ctx.Err() != nil {
						return
					}
					if sendAux(l, object{"type": "audio", "data": block}) != nil {
						cancel()
						return
					}
				}
			}
		}()
		err := a.capture(ctx, func() {
			if ctx.Err() == nil {
				_ = sendAux(l, object{"type": "sound", "enabled": true})
			}
		}, func(block []byte) {
			select {
			case packets <- block:
			default:
			}
		})
		a.mu.Lock()
		same := a.owner == l && a.generation == epoch
		if same {
			a.cancel = nil
		}
		a.mu.Unlock()
		if same && err != nil {
			_ = sendAux(l, object{"type": "sound", "enabled": false, "error": "系统输出音频不可用，请检查默认播放设备。"})
		}
	}()
}

// 16 kHz mono, 40 ms per packet, 128 kbit/s before envelope overhead.
// Each companded sample is independent; dropping a late packet needs no reset.
func compand(sample float64) byte {
	if math.IsNaN(sample) {
		return 255
	}
	sign := byte(0)
	if sample < 0 {
		sample = -sample
		sign = 128
	}
	value := int(min(1.0, sample)*32635) + 132
	exp := 7
	for mask := 16384; exp > 0 && value&mask == 0; mask >>= 1 {
		exp--
	}
	return ^(sign | byte(exp<<4) | byte((value>>(exp+3))&15))
}

type downmix struct {
	rate, phase, count int
	sum                float64
	packet             []byte
}

func (d *downmix) sample(x float64, emit func([]byte)) {
	d.sum += x
	d.count++
	d.phase += 16000
	if d.phase < d.rate {
		return
	}
	d.phase -= d.rate
	if d.packet == nil {
		d.packet = make([]byte, 0, 640)
	}
	d.packet = append(d.packet, compand(d.sum/float64(d.count)))
	d.sum = 0
	d.count = 0
	if len(d.packet) == 640 {
		emit(d.packet)
		d.packet = nil
	}
}
