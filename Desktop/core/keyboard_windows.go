package desktop

import (
	"errors"
	"sync"
	"time"
)

func (k mappedKey) record(up bool) inputRecord {
	r := keyRecord(k.code, false, up)
	if k.extended {
		r.Body[4] |= 1
	}
	return r
}

// Release only keys depressed by this peer. Losing focus, a stale ACK,
// changing display or a broken connection cannot leave Ctrl/Alt held.
type heldKeys struct {
	mu         sync.Mutex
	held       map[mappedKey]bool
	timer      *time.Timer
	generation uint64
}

func (h *heldKeys) releaseLocked() {
	h.generation++
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	var ups []inputRecord
	for k := range h.held {
		ups = append(ups, k.record(true))
	}
	_ = send(ups)
	clear(h.held)
}
func (h *heldKeys) release() { h.mu.Lock(); defer h.mu.Unlock(); h.releaseLocked() }
func (h *heldKeys) event(name string, down bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	k, ok := mapKey(name)
	if !ok {
		return errors.New("不支持这个按键。")
	}
	if !down && !h.held[k] {
		return nil
	}
	if h.held == nil {
		h.held = make(map[mappedKey]bool)
	}
	if down && k.code == 46 {
		ctrl, alt := false, false
		for held := range h.held {
			ctrl = ctrl || held.code == 162 || held.code == 163
			alt = alt || held.code == 164 || held.code == 165
		}
		if ctrl && alt {
			return errors.New("系统保留组合键不可用。")
		}
	}
	if err := send([]inputRecord{k.record(!down)}); err != nil {
		h.releaseLocked()
		return err
	}
	if down {
		h.held[k] = true
	} else {
		delete(h.held, k)
	}
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	h.generation++
	seq := h.generation
	if len(h.held) > 0 {
		h.timer = time.AfterFunc(5*time.Second, func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if seq == h.generation {
				h.releaseLocked()
			}
		})
	}
	return nil
}
