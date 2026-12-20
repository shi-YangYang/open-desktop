package desktop

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type testDesktop struct{ calls int }

func (d *testDesktop) windows() []windowTarget { return nil }
func (d *testDesktop) captureWindow(string, stillProfile) ([]byte, screenContext, string, error) {
	panic("unexpected capture")
}
func (d *testDesktop) reveal(string) error { return nil }
func (d *testDesktop) releasePeerInput()   {}
func (d *testDesktop) control(g map[string]json.RawMessage, f screenContext) error {
	x, y, _, err := coordinates(g["click"], f, 0)
	if err != nil || x != 319 || y != 239 {
		return errors.New("bad click")
	}
	d.calls++
	return nil
}
func TestControlRequiresCurrentFrame(t *testing.T) {
	d := &testDesktop{}
	epoch, frame := uuid.NewString(), uuid.NewString()
	ctx := screenContext{width: 640, height: 480, at: time.Now()}
	h := &host{desktop: d, instance: epoch, frames: map[string]screenContext{frame: ctx}, receipts: map[string]receipt{}}
	a := action{ID: uuid.NewString(), Instance: strings.ToUpper(epoch), Frame: strings.ToUpper(frame), Gesture: map[string]json.RawMessage{"click": json.RawMessage(`{"_0":0.5,"_1":0.5}`)}}
	if h.control(a).Reason != "" {
		t.Fatal("valid click rejected")
	}
	a.ID = strings.ToUpper(a.ID)
	if h.control(a).Reason != "" || d.calls != 1 {
		t.Fatal("duplicate click")
	}
	ctx.at = time.Now().Add(-6 * time.Second)
	h.frames[frame] = ctx
	a.ID = uuid.NewString()
	if h.control(a).Reason == "" || d.calls != 1 {
		t.Fatal("stale frame accepted")
	}
	h.reset()
	if h.control(a).Reason == "" || d.calls != 1 {
		t.Fatal("action after stop")
	}
}
