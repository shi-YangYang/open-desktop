package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"spark-sharkode/Session"
	"strings"
	"sync"
	"time"
)

type object = map[string]any
type screenContext struct {
	displayID     string
	monitor       monitor
	width, height int
	window        uintptr
	at            time.Time
	pinned        string
	left, top     int
	title         string
}
type windowTarget struct {
	Minimized           bool   `json:"minimized,omitempty"`
	OutsideCurrentSpace *bool  `json:"outsideCurrentSpace,omitempty"`
	ID                  string `json:"id"`
	App                 string `json:"app"`
	Title               string `json:"title"`
}
type pixelSource interface {
	captureWindow(string, stillProfile) ([]byte, screenContext, string, error)
}

type selectionStream interface {
	streamSelection(context.Context, *session.Link, string, func(string, screenContext, []byte, [][]byte) error) error
}

type desktop interface {
	windows() []windowTarget
	control(map[string]json.RawMessage, screenContext) error
	reveal(string) error
	releasePeerInput()
}

// Compositor-managed desktops require a fresh local grant for each peer.
// Do not bind the device or advertise auxiliary channels before consent.
type sessionDesktop interface {
	beginShare(context.Context, *session.Link) error
	canControl() bool
	endShare()
}

func (h *host) allowsControl(l *session.Link) bool {
	managed, ok := h.desktop.(sessionDesktop)
	return l.Allows("control") && (!ok || managed.canControl())
}

// Match coordinates() rounding before translating into virtual desktop space.
func relativePoint(bounds screenContext, x, y float64) (int, int) {
	return bounds.left + int(x*float64(bounds.width-1)), bounds.top + int(y*float64(bounds.height-1))
}

func coordinates(raw json.RawMessage, ctx screenContext, maxDelta int) (int, int, int, error) {
	var p struct {
		X     *float64 `json:"_0"`
		Y     *float64 `json:"_1"`
		Delta int      `json:"_2"`
	}
	if json.Unmarshal(raw, &p) != nil || p.X == nil || p.Y == nil || *p.X < 0 || *p.X > 1 || *p.Y < 0 || *p.Y > 1 || p.Delta < -maxDelta || p.Delta > maxDelta {
		return 0, 0, 0, fmt.Errorf("位置或滚动距离无效。")
	}
	return int(*p.X * float64(ctx.width-1)), int(*p.Y * float64(ctx.height-1)), p.Delta, nil
}

type action struct {
	ID       string                     `json:"id"`
	Instance string                     `json:"instance"`
	Frame    string                     `json:"frame"`
	Gesture  map[string]json.RawMessage `json:"gesture"`
}
type receipt struct {
	ID     string `json:"id"`
	Reason string `json:"reason,omitempty"`
}

type host struct {
	mu        sync.Mutex
	desktop   desktop
	codec     *encoderBridge
	bind      func(*session.Link)
	options   shareOptions
	clip      *clipHub
	side      *sideChannel
	audio     *audioHub
	virtual   virtualService
	tuning    videoTuning
	instance  string
	frames    map[string]screenContext
	nextSweep time.Time
	receipts  map[string]receipt
	order     []string
	capture   context.CancelFunc
	done      chan struct{}
}

func (h *host) reset() {
	h.mu.Lock()
	h.instance = ""
	cancel, done := h.capture, h.done
	h.capture = nil
	h.done = nil
	h.frames = nil
	h.nextSweep = time.Time{}
	h.receipts = nil
	h.order = nil
	h.desktop.releasePeerInput()
	h.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (h *host) control(a action) receipt {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := receipt{ID: a.ID}
	id := strings.ToLower(a.ID)
	if _, err := uuid.Parse(id); err != nil || len(id) != 36 || h.instance == "" || !strings.EqualFold(a.Instance, h.instance) || len(a.Gesture) != 1 {
		r.Reason = "共享已变更，请重新选择画面。"
		return r
	}
	if prior, ok := h.receipts[id]; ok {
		return prior
	}
	frame, ok := h.frames[strings.ToLower(a.Frame)]
	if !ok || time.Since(frame.at) >= 5*time.Second {
		r.Reason = "画面已过期，请在新画面上操作。"
	} else if err := h.desktop.control(a.Gesture, frame); err != nil {
		r.Reason = err.Error()
	}
	h.receipts[id] = r
	h.order = append(h.order, id)
	if len(h.order) > 512 {
		delete(h.receipts, h.order[0])
		h.order = h.order[1:]
	}
	return r
}

func (h *host) selectTarget(ctx context.Context, l *session.Link, target string, status reportHost) error {
	h.reset()
	allowControl := h.allowsControl(l)
	if allowControl && !isDisplay(target) {
		if err := h.desktop.reveal(target); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancel(context.WithValue(ctx, tuneKey{}, h.tuning))
	done := make(chan struct{})
	epoch := uuid.NewString()
	h.mu.Lock()
	h.instance = epoch
	h.capture, h.done = cancel, done
	h.frames = map[string]screenContext{}
	h.receipts = map[string]receipt{}
	h.mu.Unlock()
	if allowControl {
		status(hostControlling, "正在共享桌面和键鼠")
	} else {
		status(hostViewing, "正在共享画面 · 仅查看，键鼠已禁用")
	}
	go func() {
		defer close(done)
		if err := h.stream(ctx, l, epoch, target); err != nil && ctx.Err() == nil {
			h.mu.Lock()
			if h.instance != epoch {
				h.mu.Unlock()
				return
			}
			h.instance = ""
			h.frames = nil
			h.desktop.releasePeerInput()
			h.mu.Unlock()
			status(hostConnected, "画面已暂停，等待对方重新选择")
			_ = l.Send("problem", err.Error(), nil)
		}
	}()
	return nil
}

func (h *host) run(ctx context.Context, l *session.Link, status reportHost) {
	managed, _ := h.desktop.(sessionDesktop)
	if managed != nil {
		defer managed.endShare()
	}
	var release func()
	defer func() {
		if release != nil {
			release()
		}
	}()
	defer h.reset()
	if h.clip != nil {
		defer h.clip.disable(l)
	}
	if h.side != nil {
		defer h.side.stop(l)
	}
	if h.audio != nil {
		defer h.audio.detach(l)
	}
	var extended bool
	var known map[string]bool
	for ctx.Err() == nil {
		e := l.Next()
		if e == nil || ctx.Err() != nil {
			return
		}
		// Queued messages from the previous picture (including files and
		// clipboard) are invalid on both sides of a lock transition.
		if l.DesktopPaused() && e.Kind != "desktopPause" && e.Kind != "desktopResume" && e.Kind != "ended" {
			continue
		}
		switch e.Kind {
		case "connected", "desktopResume":
			if managed != nil {
				status(hostConnected, "请在本机选择要共享的屏幕")
				if err := managed.beginShare(ctx, l); err != nil {
					status(hostInactive, err.Error())
					return
				}
			}
			if h.options.Virtual != "" && e.Kind == "connected" {
				if h.virtual == nil {
					status(hostInactive, "未找到可用虚拟显示器")
					return
				}
				scoped, restore, err := h.virtual.attach(ctx, h.desktop, h.options.Virtual)
				if err != nil {
					status(hostInactive, err.Error())
					return
				}
				h.desktop, release = scoped, restore
			}
			if h.bind != nil {
				h.bind(l)
				h.bind = nil
			}
			known = map[string]bool{mainDisplay: true}
			h.reset()
			if e.Kind == "desktopResume" && !l.FinishDesktopResume() {
				status(hostInactive, "原连接已失效")
				return
			}
			status(hostConnected, "已配对，等待选择画面")
		case "offline", "desktopPause":
			if e.Kind == "offline" {
				if h.options.Virtual != "" {
					status(hostInactive, "连接中断，显示已恢复")
					return
				}
				h.options = shareOptions{}
			} else {
				// Retain the exact display restriction. Never re-enable a tool
				// the owner disabled, nor carry a pending transfer across lock.
				h.options.Sound = h.audio != nil && h.audio.allowed(l)
				h.options.Clipboard = h.clip != nil && h.clip.enabled(l)
			}
			extended = false
			if h.audio != nil {
				h.audio.detach(l)
			}
			if h.side != nil {
				h.side.stop(l)
			}
			if h.clip != nil {
				h.clip.disable(l)
			}
			known = nil
			h.reset()
			if managed != nil {
				managed.endShare()
			}
			if e.Kind == "desktopPause" {
				if !l.FinishDesktopPause() {
					return
				}
				status(hostConnected, "电脑已锁屏，已暂停共享")
			} else {
				status(hostInactive, e.Body)
			}
		case "ended":
			status(hostInactive, e.Body)
			return
		case "suspend":
			h.reset()
			status(hostConnected, "主控端已暂停画面")
		case "aux":
			if extended {
				h.handleAux(l, e.Body)
			}
		case "list":
			if e.Body == session.DesktopExtensions && !extended {
				extended = true
				h.options.Clipboard = h.options.Clipboard && l.Allows("clipboard")
				h.options.Sound = h.options.Sound && l.Allows("sound")
				h.options.Files = h.options.Files && l.Allows("files")
				if h.clip != nil && h.options.Clipboard {
					h.clip.enable(l)
				}
				if h.audio != nil && h.options.Sound {
					h.audio.arm(l)
				}
				_ = sendAux(l, h.capabilities(l))
				if h.side != nil {
					h.side.open(l, h.options)
				}
			}
			targets := h.desktop.windows()
			// A single monitor with no selectable windows still has the main
			// display. The protocol represents its additional targets as [].
			if targets == nil {
				targets = []windowTarget{}
			}
			raw, _ := json.Marshal(targets)
			for len(raw) > 60000 {
				targets = targets[:len(targets)*3/4]
				raw, _ = json.Marshal(targets)
			}
			known = map[string]bool{mainDisplay: true}
			for _, item := range targets {
				known[item.ID] = true
			}
			_ = l.Send("targets", string(raw), nil)
		case "select":
			if !known[e.Body] {
				h.reset()
				status(hostConnected, "画面已暂停，等待对方重新选择")
				_ = l.Send("problem", "画面列表已变更，请刷新。", nil)
				continue
			}
			if err := h.selectTarget(ctx, l, e.Body, status); err != nil {
				status(hostConnected, "画面已暂停，等待对方重新选择")
				_ = l.Send("problem", err.Error(), nil)
			}
		case "action":
			var input action
			if !h.allowsControl(l) || json.Unmarshal([]byte(e.Body), &input) != nil || l.Bitrate() == 0 || ctx.Err() != nil {
				continue
			}
			response, _ := json.Marshal(h.control(input))
			_ = l.Send("receipt", string(response), nil)
		}
	}
}

func (h *host) publish(l *session.Link, epoch, target, codec string, sc screenContext, data []byte, sets [][]byte) error {
	h.mu.Lock()
	if h.instance != epoch || l.Bitrate() == 0 {
		h.mu.Unlock()
		return context.Canceled
	}
	id := uuid.NewString()
	// control checks each input's exact frame age independently. Avoid a
	// full map walk and a clock read per retained frame on every capture.
	now := time.Now()
	if !now.Before(h.nextSweep) {
		h.nextSweep = now.Add(time.Second)
		for k, f := range h.frames {
			if now.Sub(f.at) >= 5*time.Second {
				delete(h.frames, k)
			}
		}
	}
	h.frames[id] = sc
	h.mu.Unlock()
	frame := object{"id": id, "instance": epoch, "source": target, "codec": codec, "sampledAt": time.Since(sampleClock).Seconds()}
	if len(sets) > 0 {
		frame["avcParameterSets"] = sets
	}
	meta, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return errors.New("画面为空。")
	}
	return l.Send("frame", string(meta), data)
}
