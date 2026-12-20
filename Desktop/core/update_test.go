package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPortableUpdateAndRestore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "client.exe")
	stage := filepath.Join(dir, "next.exe")
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if replacePortable(path, stage) == nil || read(path) != "old" {
		t.Fatal("failed update did not restore original")
	}
	if err := os.WriteFile(stage, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := replacePortable(path, stage); err != nil {
		t.Fatal(err)
	}
	if read(path) != "new" || read(stage+".previous") != "old" {
		t.Fatal("binary or backup changed")
	}
}
