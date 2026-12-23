package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"spark-sharkode/Update"
)

// stdin is one compact signed manifest line followed by the DEB. Never let
// a privileged package manager reopen a file supplied by the desktop user.
func stageUpdate(src io.Reader, path string) (string, error) {
	in := bufio.NewReaderSize(src, update.MaxManifest+1)
	line, err := in.ReadSlice('\n')
	if err != nil {
		return "", errors.New("invalid manifest line")
	}
	m, err := update.Decode(bytes.NewReader(line[:len(line)-1]), update.PublicKey())
	if err != nil || m.Target != update.Target() || m.Version == update.Version {
		return "", errors.New("invalid signed update")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	err = m.CopyPackage(f, in)
	closed := f.Close()
	if err != nil || closed != nil || !update.ValidDeb(path, m.Target, m.Version) {
		return "", errors.New("invalid update package")
	}
	return m.Version, nil
}

func installUpdate() error {
	if os.Geteuid() != 0 {
		return errors.New("administrator authorization required")
	}
	dir, err := os.MkdirTemp("/var/tmp", "open-desktop-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "open-desktop.deb")
	version, err := stageUpdate(os.Stdin, path)
	if err != nil {
		return err
	}
	// Older signed packages used another name. Only update this installation.
	name, err := exec.Command("/usr/bin/dpkg-deb", "--field", path, "Package").Output()
	if err != nil || strings.TrimSpace(string(name)) != update.ClientName {
		return errors.New("unexpected package name")
	}
	apt := exec.Command("/usr/bin/apt-get", "-y", "--no-remove", "--no-install-recommends", "install", path)
	apt.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive"}
	apt.Stderr = os.Stderr
	if err = apt.Run(); err != nil {
		return err
	}
	state, err := exec.Command("/usr/bin/dpkg-query", "-W", "-f=${Status} ${Version}", update.ClientName).Output()
	if err != nil || string(state) != "install ok installed "+version {
		return errors.New("package installation incomplete")
	}
	return nil
}
