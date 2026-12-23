//go:build !ios

package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMacUpdateBundleIdentity(t *testing.T) {
	app := t.TempDir()
	if err := os.Mkdir(filepath.Join(app, "Contents"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, executable, version string
		want                    bool
	}{
		{"app.opendesktop.desktop", "open-desktop", "0.1.1", true},
		{"app.other", "open-desktop", "0.1.1", false},
		{"app.opendesktop.desktop", "other", "0.1.1", false},
		{"app.opendesktop.desktop", "open-desktop", "0.1.0", false},
	} {
		info := "<?xml version=\"1.0\"?><plist version=\"1.0\"><dict>" +
			"<key>CFBundleIdentifier</key><string>" + tc.id + "</string>" +
			"<key>CFBundleExecutable</key><string>" + tc.executable + "</string>" +
			"<key>CFBundleShortVersionString</key><string>" + tc.version + "</string></dict></plist>"
		if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(info), 0600); err != nil {
			t.Fatal(err)
		}
		if macBundleMatches(app, "0.1.1") != tc.want {
			t.Errorf("unexpected bundle match for %+v", tc)
		}
	}
}
