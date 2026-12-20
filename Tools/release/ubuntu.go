package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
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
		if err := t.WriteHeader(&tar.Header{Name: "./" + f.name, Mode: f.mode, Size: int64(len(f.data)), Uname: "root", Gname: "root"}); err != nil {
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
	desktop, err := os.ReadFile("Ubuntu/spark-sharkode.desktop")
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
		debFile{"usr/bin/spark-sharkode", 0755, stub},
		debFile{"usr/lib/spark-sharkode/spark-sharkode", 0755, body},
		debFile{"usr/share/applications/spark-sharkode.desktop", 0644, desktop},
		debFile{"usr/share/icons/hicolor/scalable/apps/spark-sharkode.svg", 0644, icon},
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
