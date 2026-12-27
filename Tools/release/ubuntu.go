package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"spark-sharkode/Update"
)

const ubuntuArch = "amd64"

// A minimal, reproducible Debian binary package. Use only Go's standard library
// so "npm run build:ubuntu" also works on the Mac and Windows build hosts.
type debFile struct {
	name string
	mode int64
	data []byte
}

func debArchive(out *bytes.Buffer, name string, files ...debFile) error {
	var content bytes.Buffer
	compressed := gzip.NewWriter(&content)
	t := tar.NewWriter(compressed)
	for _, f := range files {
		header := &tar.Header{Name: "./" + f.name, Mode: f.mode, Size: int64(len(f.data)), Uname: "root", Gname: "root"}
		if strings.HasSuffix(f.name, "/") {
			header.Typeflag = tar.TypeDir
		}
		if err := t.WriteHeader(header); err != nil {
			return err
		}
		if _, err := t.Write(f.data); err != nil {
			return err
		}
	}
	if err := t.Close(); err != nil {
		return err
	}
	if err := compressed.Close(); err != nil {
		return err
	}
	arMember(out, name+".tar.gz", content.Bytes())
	return nil
}

func arMember(out *bytes.Buffer, name string, data []byte) {
	fmt.Fprintf(out, "%-16s%-12d%-6d%-6d%-8o%-10d`\n", name, 0, 0, 0, 0100644, len(data))
	out.Write(data)
	if len(data)%2 != 0 {
		out.WriteByte('\n')
	}
}

func ubuntuPackage(exe, launcher string) error {
	if _, err := update.Number(update.Version); err != nil {
		return err
	}
	body, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	stub, err := os.ReadFile(launcher)
	if err != nil {
		return err
	}
	template, err := os.ReadFile("Ubuntu/control")
	if err != nil {
		return err
	}
	desktop, err := os.ReadFile("Ubuntu/open-desktop.desktop")
	if err != nil {
		return err
	}
	icon, err := os.ReadFile("Shared/Web/open-desktop.svg")
	if err != nil {
		return err
	}
	var deb bytes.Buffer
	deb.WriteString("!<arch>\n")
	arMember(&deb, "debian-binary", []byte("2.0\n"))
	control := fmt.Appendf(nil, string(template), update.Version, ubuntuArch)
	if err := debArchive(&deb, "control", debFile{"control", 0644, control}); err != nil {
		return err
	}
	if err := debArchive(&deb, "data",
		debFile{"usr/bin/open-desktop", 0755, stub},
		debFile{"usr/lib/open-desktop/", 0755, nil},
		debFile{"usr/lib/open-desktop/open-desktop", 0755, body},
		// dpkg does not create missing parents when unpacking desktop assets.
		debFile{"usr/share/applications/", 0755, nil},
		debFile{"usr/share/applications/open-desktop.desktop", 0644, desktop},
		debFile{"usr/share/icons/", 0755, nil},
		debFile{"usr/share/icons/hicolor/", 0755, nil},
		debFile{"usr/share/icons/hicolor/scalable/", 0755, nil},
		debFile{"usr/share/icons/hicolor/scalable/apps/", 0755, nil},
		debFile{"usr/share/icons/hicolor/scalable/apps/open-desktop.svg", 0644, icon},
	); err != nil {
		return err
	}
	name := update.Manifest{Target: "linux-" + ubuntuArch, Version: update.Version, Product: update.Product}.Filename()
	path := filepath.Join(filepath.Dir(exe), name)
	if err := os.WriteFile(path, deb.Bytes(), 0644); err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}
