package desktop

import "testing"

func TestExtendedDisplays(t *testing.T) {
	portrait := monitor{17, "$display-1", false, 1920, 0, 1080, 1920}
	primary := monitor{34, "$display-2", true, 0, 0, 1920, 1080}
	for _, screens := range [][]monitor{{portrait, primary}, {primary, portrait}} {
		m, e := selectMonitor(screens, mainDisplay)
		if e != nil || m != primary || m.source() != "hmonitor=34" {
			t.Fatal(m, e)
		}
		m, e = selectMonitor(screens, portrait.target().ID)
		if e != nil || m != portrait || m.target().Title != "1080 × 1920" {
			t.Fatal(m, e)
		}
	}
	if _, err := selectMonitor([]monitor{primary}, portrait.id); err == nil {
		t.Fatal("disconnected display substituted")
	}
	portrait.left = -1080
	m, _ := selectMonitor([]monitor{portrait, primary}, portrait.id)
	if m.left != -1080 {
		t.Fatal("lost negative origin")
	}
}

func TestRelativePoint(t *testing.T) {
	b := screenContext{left: -1080, top: -740, width: 1080, height: 1920}
	for _, p := range []struct {
		x, y   float64
		px, py int
	}{{0, 0, -1080, -740}, {1, 1, -1, 1179}, {0.5, 0.5, -541, 219}} {
		if x, y := relativePoint(b, p.x, p.y); x != p.px || y != p.py {
			t.Fatal(x, y)
		}
	}
}
