package desktop

import (
	"fmt"
	"time"
)

type hostMode uint8

const (
	hostInactive  hostMode = iota // includes waiting for a pairing code
	hostConnected                 // partner connected, no active picture
	hostViewing
	hostControlling
)

type reportHost func(hostMode, string)

type hostBarState struct {
	mode       hostMode
	since      time.Time
	generation int
}

func (p *panel) hostStatus(id int, mode hostMode, message string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.generation == id {
		p.status = message
		p.setBarLocked(mode)
	}
}

// Selection, switching screens and pausing are not new connections. Notify
// only on a real state change; the native window runs its own elapsed timer.
func (p *panel) setBarLocked(mode hostMode) {
	if mode == p.bar.mode {
		return
	}
	if mode == hostInactive {
		p.bar = hostBarState{}
	} else {
		if p.bar.mode == hostInactive {
			p.bar.since = time.Now()
			p.bar.generation = p.generation
		}
		p.bar.mode = mode
	}
	if p.notifyBar != nil {
		p.notifyBar()
	}
}

func (s hostBarState) title(compact bool) string {
	switch s.mode {
	case hostControlling:
		if compact {
			return "被控中"
		}
		return "远程控制中"
	case hostViewing:
		if compact {
			return "查看中"
		}
		return "仅查看画面"
	case hostConnected:
		if compact {
			return "已连接"
		}
		return "远程已连接"
	default:
		return ""
	}
}

func (s hostBarState) elapsed(now time.Time) string {
	seconds := max(0, int(now.Sub(s.since)/time.Second))
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}
