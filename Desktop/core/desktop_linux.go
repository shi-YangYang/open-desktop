//go:build linux && !android

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"spark-sharkode/Session"
	"spark-sharkode/Ubuntu"
)

type ubuntuDesktop struct {
	ui       *ubuntu.Bridge
	scope    atomic.Int64
	displays []monitor
	link     *session.Link
	avc      bool
	input    bool
}

func (d *ubuntuDesktop) canControl() bool { return d.input }

func (d *ubuntuDesktop) ready() error {
	reply, err := d.ui.Request("unlocked", nil)
	if reply.Locked {
		return errDesktopLocked
	}
	return err
}

func (d *ubuntuDesktop) prepareInvitation(ctx context.Context, l *session.Link) error {
	if err := d.chooseSource(ctx, l, true); err != nil {
		d.endShare()
		return err
	}
	return nil
}

func (d *ubuntuDesktop) beginShare(ctx context.Context, l *session.Link) error {
	if d.link == l && d.scope.Load() != 0 {
		return d.ready()
	}
	return d.chooseSource(ctx, l, false)
}

func (d *ubuntuDesktop) chooseSource(ctx context.Context, l *session.Link, pairing bool) error {
	scope := time.Now().UnixNano()
	d.scope.Store(scope)
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	// During initial pairing no peer has joined yet. For a bound device the
	// system chooser must close if the requesting peer has already left.
	expired := func() bool {
		if pairing {
			return l.InviteSeconds() == 0
		}
		return l.Bitrate() == 0
	}
	go func() {
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if expired() {
					cancel()
					return
				}
			}
		}
	}()
	reply, err := d.ui.Call(ctx, "begin", object{"scope": scope, "control": l.Allows("control")})
	if ctx.Err() != nil || expired() {
		return errors.New("连接已结束或屏幕选择超时")
	}
	if err != nil {
		return err
	}
	if len(reply.Displays) == 0 {
		return errors.New("未选择可用的屏幕")
	}
	for i, s := range reply.Displays {
		id := mainDisplay
		if i > 0 {
			id = fmt.Sprintf("$display-%d", i+1)
		}
		d.displays = append(d.displays, monitor{id: id, primary: i == 0, handle: uintptr(s.ID), width: s.Width, height: s.Height})
	}
	d.link = l
	d.avc = reply.Video
	d.input = reply.Control
	return nil
}

func (d *ubuntuDesktop) endShare() {
	if scope := d.scope.Swap(0); scope != 0 {
		_, _ = d.ui.Request("end", scope)
	}
	d.displays, d.link, d.avc, d.input = nil, nil, false, false
}

func (d *ubuntuDesktop) windows() []windowTarget {
	var rows []windowTarget
	for _, m := range d.displays {
		if !m.primary {
			rows = append(rows, m.target())
		}
	}
	return rows
}
func (d *ubuntuDesktop) reveal(string) error {
	return errors.New("仅能查看本机在系统中选定的屏幕")
}

func (d *ubuntuDesktop) releasePeerInput() {
	if scope := d.scope.Load(); scope != 0 {
		_, _ = d.ui.Request("reset", scope)
	}
}

func (d *ubuntuDesktop) control(gesture map[string]json.RawMessage, sc screenContext) error {
	if !d.input || d.link == nil || !d.link.Allows("control") || d.link.Bitrate() == 0 || len(gesture) != 1 {
		return errors.New("当前连接不可控制")
	}
	m, err := selectMonitor(d.displays, sc.displayID)
	if err != nil || m != sc.monitor {
		return errors.New("屏幕已变化，请重新选择")
	}
	_, err = d.ui.Request("input", object{"scope": d.scope.Load(), "node": m.handle, "gesture": gesture})
	return err
}

func (d *ubuntuDesktop) frame(ctx context.Context, m monitor, profile stillProfile, fps, bitrate int, refresh bool) ([]byte, screenContext, error) {
	w, h := profile.dimensions(m.width, m.height)
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	r, err := d.ui.Call(ctx, "frame", object{
		"scope": d.scope.Load(), "node": m.handle, "w": w &^ 1, "h": h &^ 1, "quality": profile.quality,
		"fps": fps, "bitrate": bitrate, "refresh": refresh,
	})
	if err != nil {
		return nil, screenContext{}, err
	}
	return r.Data, screenContext{displayID: m.id, monitor: m, width: m.width, height: m.height, at: time.Now()}, nil
}

func (d *ubuntuDesktop) captureWindow(target string, p stillProfile) ([]byte, screenContext, string, error) {
	m, err := selectMonitor(d.displays, target)
	if err != nil {
		return nil, screenContext{}, "", err
	}
	data, sc, err := d.frame(context.Background(), m, p, 30, 0, false)
	return data, sc, "", err
}

func (d *ubuntuDesktop) videoReady() bool { return d.avc }
func (d *ubuntuDesktop) runVideo(ctx context.Context, target string, plan capturePlan, push func(screenContext, []byte, [][]byte) error) error {
	m, err := selectMonitor(d.displays, target)
	if err != nil {
		return err
	}
	t := tuning(ctx)
	profile := t.profile(plan.mode)
	fps := t.fps(min(60, captureFPS(true)), true)
	delay := time.Second / time.Duration(fps)
	var sent time.Time
	var clock frameClock
	for ctx.Err() == nil {
		start := time.Now()
		if !d.link.WaitForFrame(40) {
			if d.link.Bitrate() == 0 {
				return context.Canceled
			}
			// A paused connection can return immediately without an ACK.
			if left := 16*time.Millisecond - time.Since(start); left > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(left):
				}
			}
			continue
		}
		start = time.Now()
		key := sent.IsZero() || d.link.NeedsKeyframe()
		data, sc, err := d.frame(ctx, m, profile, fps, t.rate(plan.bitrate), key)
		if err != nil {
			return err
		}
		if len(data) > 0 {
			body, sets, err := parseAnnexB(data, key)
			if err != nil {
				return err
			}
			if err = push(sc, body, sets); err != nil {
				return err
			}
			sent = time.Now()
		}
		wait := time.Until(clock.advance(start, delay, true))
		if wait > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
	}
	return ctx.Err()
}
