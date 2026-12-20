package desktop

import (
	"context"
	"encoding/json"
	"errors"
)

var virtualUnavailable = errors.New("虚拟显示器不可用或已改变，已停止输出。请检查虚拟显示驱动和扩展模式。")

type virtualTarget struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Active bool   `json:"active"`
}
type virtualService interface {
	targets() ([]virtualTarget, error)
	attach(context.Context, desktop, string) (desktop, func(), error)
}

// Expose exactly one source in this mode. It is not an OS sandbox: graphics
// and keyboard focus still belong to the logged-in Windows desktop.
type scopedDisplay struct {
	desktop
	screen monitor
	valid  func(monitor, bool) bool
}

func (s *scopedDisplay) windows() []windowTarget { return []windowTarget{} }
func (s *scopedDisplay) reveal(string) error     { return virtualUnavailable }
func (s *scopedDisplay) captureWindow(target string, p stillProfile) ([]byte, screenContext, string, error) {
	if target != mainDisplay || !s.valid(s.screen, false) {
		return nil, screenContext{}, "", virtualUnavailable
	}
	pixels, ok := s.desktop.(pixelSource)
	if !ok {
		return nil, screenContext{}, "", virtualUnavailable
	}
	data, sc, title, err := pixels.captureWindow(s.screen.id, p)
	if err != nil || sc.monitor != s.screen {
		return nil, screenContext{}, "", virtualUnavailable
	}
	return data, sc, title, nil
}
func (s *scopedDisplay) control(g map[string]json.RawMessage, frame screenContext) error {
	keyboard := g["keyEvent"] != nil || g["manualKey"] != nil || g["manualText"] != nil
	if frame.monitor != s.screen || !s.valid(s.screen, keyboard) {
		return virtualUnavailable
	}
	return s.desktop.control(g, frame)
}
