package desktop

import (
	"sync"
	"syscall"
	"time"
)

var viewWake struct {
	sync.Mutex
	last time.Time
}

func wakeDisplayForView() {
	viewWake.Lock()
	defer viewWake.Unlock()
	now := time.Now()
	idle := now.Sub(viewWake.last)
	viewWake.last = now
	if idle > 3*time.Second && captureDesktopAccess() == nil {
		// A one-shot display request leaves the user's persistent power policy intact.
		const displayRequired = 0x00000002
		syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState").Call(displayRequired)
	}
}
