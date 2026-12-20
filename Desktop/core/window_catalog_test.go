package desktop

import "testing"

func TestWindowSelection(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    catalogWindow
		want bool
	}{
		{"open", catalogWindow{visible: true, bounds: true, title: "Document"}, true},
		{"minimized", catalogWindow{visible: true, minimized: true, title: "Document"}, true},
		{"hidden tray", catalogWindow{title: "Tray"}, false},
		{"untitled resizable", catalogWindow{visible: true, bounds: true, style: 0x40000}, true},
		{"untitled app", catalogWindow{visible: true, bounds: true, extended: 0x40000}, true},
		{"untitled borderless", catalogWindow{visible: true, bounds: true, large: true, style: 0x80000000}, true},
		{"toolbar", catalogWindow{visible: true, bounds: true, style: 0xc00000, extended: 0x80}, false},
		{"shell", catalogWindow{visible: true, bounds: true, style: 0xc00000, class: "WorkerW"}, false},
		{"empty bounds", catalogWindow{visible: true, title: "empty"}, false},
		{"overlay", catalogWindow{visible: true, bounds: true, large: true, style: 0x80000000, extended: 0x08000000}, false},
	} {
		if tc.w.selectable() != tc.want {
			t.Error(tc.name)
		}
	}
}
