//go:build linux && !android

package desktop

import (
	"spark-sharkode/Session"
	"testing"
)

func TestPortalGrantLimitsControlAndSourceList(t *testing.T) {
	d := &ubuntuDesktop{displays: []monitor{
		{id: mainDisplay, primary: true, handle: 27, width: 1920, height: 1080},
		{id: "$display-2", handle: 42, width: 1280, height: 720},
	}}
	l := new(session.Link)
	h := &host{desktop: d}
	if !l.Allows("control") || h.allowsControl(l) || h.capabilities(l)["readOnly"] != true {
		t.Fatal("a peer permission alone must not grant desktop input")
	}
	d.input = true
	if !h.allowsControl(l) || h.capabilities(l)["readOnly"] != false {
		t.Fatal("the authorized session should accept input")
	}
	if all := d.windows(); len(all) != 1 || all[0].ID != "$display-2" {
		t.Fatal(all)
	}
	if _, err := selectMonitor(d.displays, "$display-3"); err == nil {
		t.Fatal("unexpected display")
	}
	d.endShare()
	if h.allowsControl(l) || len(d.windows()) != 0 {
		t.Fatal("a closed grant was retained")
	}
}
