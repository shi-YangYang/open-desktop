package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/elf"
	"encoding/binary"
	"io"
	"os"
	"strconv"
	"strings"
)

// Check the exact package layout produced by Tools/release before signing or
// offering it to the system installer. Never extract files or run maintainer
// scripts. The manifest's signature and SHA-256 cover the whole package.
func ValidDeb(path, target, version string) bool {
	if target != "linux-amd64" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [8]byte
	if _, err = io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != "!<arch>\n" {
		return false
	}
	member := func(name string) io.Reader {
		var h [60]byte
		if _, err := io.ReadFull(f, h[:]); err != nil || strings.TrimSpace(string(h[:16])) != name || string(h[58:]) != "`\n" {
			return nil
		}
		n, err := strconv.ParseInt(strings.TrimSpace(string(h[48:58])), 10, 64)
		if err != nil || n < 1 || n > MaxPackage {
			return nil
		}
		pos, _ := f.Seek(0, io.SeekCurrent)
		if _, err = f.Seek(n+n%2, io.SeekCurrent); err != nil {
			return nil
		}
		return io.NewSectionReader(f, pos, n)
	}
	deb := member("debian-binary")
	if deb == nil {
		return false
	}
	format, err := io.ReadAll(io.LimitReader(deb, 5))
	if err != nil || string(format) != "2.0\n" {
		return false
	}
	archive := func(archive string, limit int64, check func(*tar.Reader) bool) bool {
		src := member(archive + ".tar.gz")
		if src == nil {
			return false
		}
		z, err := gzip.NewReader(src)
		if err != nil {
			return false
		}
		defer z.Close()
		return check(tar.NewReader(io.LimitReader(z, limit+2048)))
	}
	fields := make(map[string]string)
	if !archive("control", 8192, func(tr *tar.Reader) bool {
		h, err := tr.Next()
		if err != nil || h.Name != "./control" || h.Typeflag != tar.TypeReg || h.Size > 8192 {
			return false
		}
		ctrl, err := io.ReadAll(tr)
		if err != nil {
			return false
		}
		for line := range strings.SplitSeq(string(ctrl), "\n") {
			if k, v, ok := strings.Cut(line, ": "); ok {
				fields[k] = v
			}
		}
		return (fields["Package"] == ClientName || fields["Package"] == Product) && fields["Version"] == version && fields["Architecture"] == "amd64"
	}) {
		return false
	}
	// Older signed .deb files have the original product name in every path.
	name := fields["Package"]
	validELF := func(tr *tar.Reader, h *tar.Header) bool {
		var bin [64]byte
		_, err := io.ReadFull(tr, bin[:])
		return err == nil && h.Typeflag == tar.TypeReg && h.Mode&0111 != 0 &&
			bytes.Equal(bin[:6], []byte{0x7f, 'E', 'L', 'F', 2, 1}) && elf.Machine(binary.LittleEndian.Uint16(bin[18:])) == elf.EM_X86_64
	}
	return archive("data", MaxPackage, func(tr *tar.Reader) bool {
		h, err := tr.Next()
		if err != nil || h.Name != "./usr/bin/"+name || !validELF(tr, h) {
			return false
		}
		h, err = tr.Next()
		if err != nil {
			return false
		}
		// Older packages installed a single ELF followed by the desktop file.
		// Tauri installs a WebKit prerequisite launcher and a separate GUI.
		if h.Name == "./usr/share/applications/"+name+".desktop" {
			return h.Typeflag == tar.TypeReg
		}
		// dpkg needs the private directory before the GUI on a fresh install.
		// Signed packages produced before this change lack the directory entry.
		if h.Typeflag == tar.TypeDir && h.Name == "./usr/lib/"+name+"/" {
			h, err = tr.Next()
			if err != nil {
				return false
			}
		}
		return h.Name == "./usr/lib/"+name+"/"+name && validELF(tr, h)
	})
}
