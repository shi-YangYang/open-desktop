package main

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"spark-sharkode/Update"
)

func TestUbuntuReleaseTarget(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for _, name := range []string{"Ubuntu/control", "Ubuntu/open-desktop.desktop", "Shared/Web/open-desktop.svg"} {
		body, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(name, body, 0644); err != nil {
			t.Fatal(err)
		}
	}
	const target = "linux-amd64"
	exe := make([]byte, 64)
	copy(exe, "\x7fELF\x02\x01")
	binary.LittleEndian.PutUint16(exe[18:], uint16(elf.EM_X86_64))
	if err := os.WriteFile("launcher", exe, 0755); err != nil {
		t.Fatal(err)
	}
	pack := func() string {
		t.Helper()
		if err := os.WriteFile(update.ClientName, exe, 0755); err != nil {
			t.Fatal(err)
		}
		if err := ubuntuPackage(update.ClientName, "launcher"); err != nil {
			t.Fatal(err)
		}
		return update.Manifest{Target: target, Version: update.Version}.Filename()
	}
	path := pack()
	if err := checkFormat(path, target); err != nil {
		t.Fatal(err)
	}
	// A minimal system may not have desktop directories yet. dpkg needs
	// each parent before any of its children, not just somewhere in the tar.
	if dpkg, err := exec.LookPath("dpkg-deb"); err == nil {
		list, err := exec.Command(dpkg, "--contents", path).Output()
		if err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{"lib/open-desktop", "share/applications", "share/icons",
			"share/icons/hicolor", "share/icons/hicolor/scalable", "share/icons/hicolor/scalable/apps"} {
			first := bytes.Index(list, []byte("./usr/"+dir+"/"))
			if first < 0 || !bytes.HasPrefix(list[first:], []byte("./usr/"+dir+"/\n")) {
				t.Fatalf("missing or late directory %s:\n%s", dir, list)
			}
		}
	}
	if update.ValidDeb(path, target, "0.0.0-invalid") || update.ValidDeb(path, "windows-amd64", update.Version) {
		t.Fatal("accepted unrelated release")
	}
	if update.ValidTarget("linux-arm64") || update.ValidDeb(path, "linux-arm64", update.Version) {
		t.Fatal("accepted discontinued Ubuntu ARM64 release")
	}
	// A correct launcher must not hide a GUI for another architecture.
	binary.LittleEndian.PutUint16(exe[18:], uint16(elf.EM_AARCH64))
	if checkFormat(pack(), target) == nil {
		t.Fatal("accepted mismatched GUI architecture")
	}
	if err := os.WriteFile("launcher", exe, 0755); err != nil {
		t.Fatal(err)
	}
	binary.LittleEndian.PutUint16(exe[18:], uint16(elf.EM_X86_64))
	if checkFormat(pack(), target) == nil {
		t.Fatal("accepted mismatched launcher architecture")
	}
}
