package desktop

import (
	"encoding/json"
	"testing"
)

type mockDisplay struct {
	testDesktop
	picture   monitor
	requested string
}

func (c *mockDisplay) captureWindow(id string, p stillProfile) ([]byte, screenContext, string, error) {
	c.requested = id
	return []byte{1}, screenContext{monitor: c.picture}, "virtual", nil
}
func TestVirtualScopeFailClosed(t *testing.T) {
	v := monitor{handle: 11, id: "$display-3", width: 1280, height: 720}
	d := &mockDisplay{picture: v}
	scope := scopedDisplay{d, v, func(m monitor, key bool) bool { return m == v && !key }}
	if len(scope.windows()) != 0 || scope.reveal("hidden") == nil {
		t.Fatal("physical target leaked")
	}
	if _, _, _, e := scope.captureWindow("$display-1", stillProfile{}); e == nil || d.requested != "" {
		t.Fatal("selected different monitor")
	}
	_, ctx, _, e := scope.captureWindow(mainDisplay, stillProfile{})
	if e != nil || d.requested != v.id {
		t.Fatal(e)
	}
	if e = scope.control(map[string]json.RawMessage{"manualText": json.RawMessage(`{}`)}, ctx); e != virtualUnavailable {
		t.Fatal("keyboard on another monitor")
	}
	d.picture.handle = 99
	if frame, _, _, e := scope.captureWindow(mainDisplay, stillProfile{}); e == nil || len(frame) > 0 {
		t.Fatal("reused display id exposed")
	}
}
