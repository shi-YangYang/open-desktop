package desktop

import "strings"

// Discovery can include minimized windows. Capture and input still require
// a fresh, visible, non-minimized windowGeometry for the same PID and HWND.
type catalogWindow struct {
	visible, minimized, bounds, owned, large bool
	style, extended                          uint32
	title, class                             string
}

func (w catalogWindow) selectable() bool {
	if !w.visible || (!w.minimized && !w.bounds) {
		return false
	}
	if strings.TrimSpace(w.title) != "" {
		return true
	}
	// Untitled top-level apps may draw their own frame. Avoid adding tool
	// palettes, the desktop, taskbars and non-activating overlays.
	const (
		tool       = 0x80
		noActivate = 0x08000000
		appWindow  = 0x40000
		child      = 0x40000000
		caption    = 0x00c00000
		thickFrame = 0x40000
	)
	if w.extended&(tool|noActivate) != 0 || w.style&child != 0 {
		return false
	}
	switch w.class {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "#32768", "tooltips_class32":
		return false
	}
	return w.extended&appWindow != 0 || !w.owned && (w.style&caption == caption || w.style&thickFrame != 0 || w.large && w.style&0x80000000 != 0)
}
