package desktop

import (
	"errors"
	"fmt"
	"strings"
)

const mainDisplay = "$main-display"

type monitor struct {
	handle                   uintptr
	id                       string
	primary                  bool
	left, top, width, height int
}

func isDisplay(id string) bool { return id == mainDisplay || strings.HasPrefix(id, "$display-") }

func selectMonitor(all []monitor, id string) (monitor, error) {
	for _, m := range all {
		if (id == mainDisplay && m.primary || id == m.id && id != "") && m.width > 0 && m.height > 0 && m.handle != 0 {
			return m, nil
		}
	}
	return monitor{}, errors.New("显示器已断开，请刷新窗口列表并重新选择。")
}

func (m monitor) target() windowTarget {
	return windowTarget{ID: m.id, App: "显示器 " + strings.TrimPrefix(m.id, "$display-"), Title: fmt.Sprintf("%d × %d", m.width, m.height)}
}
func (m monitor) source() string { return fmt.Sprintf("hmonitor=%d", m.handle) }
