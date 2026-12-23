//go:build !ios

package desktop

import (
	"debug/macho"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
	"spark-sharkode/Update"
)

func macBundleMatches(app, version string) bool {
	file := filepath.Join(app, "Contents", "Info.plist")
	for key, want := range map[string]string{
		"CFBundleIdentifier":         "app.opendesktop.desktop",
		"CFBundleExecutable":         update.ClientName,
		"CFBundleShortVersionString": version,
	} {
		out, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", file).Output()
		if err != nil || strings.TrimSpace(string(out)) != want {
			return false
		}
	}
	return true
}

func stageMacApp(image, staged, version string) error {
	mount, err := os.MkdirTemp("", "open-desktop-volume-*")
	if err != nil {
		return errors.New("无法创建更新目录。")
	}
	defer os.Remove(mount)
	if exec.Command("/usr/bin/hdiutil", "attach", "-readonly", "-nobrowse", "-noautoopen", "-mountpoint", mount, image).Run() != nil {
		return errors.New("无法打开更新镜像，请重新下载。")
	}
	defer exec.Command("/usr/bin/hdiutil", "detach", mount).Run()
	// The release DMG also contains an Applications shortcut. Only copy the
	// self-contained bundle, never follow links out of the read-only volume.
	source := filepath.Join(mount, "Open Desktop.app")
	err = filepath.WalkDir(source, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || (!entry.IsDir() && !entry.Type().IsRegular()) {
			return errors.New("更新镜像中的应用结构不正确。")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if exec.Command("/usr/bin/ditto", source, staged).Run() != nil {
		return errors.New("无法准备新版应用，请检查磁盘空间。")
	}
	if !macBundleMatches(staged, version) || exec.Command("/usr/bin/codesign", "--verify", "--strict", "--deep", staged).Run() != nil {
		return errors.New("应用标识、版本或签名不匹配，已保留当前版本。")
	}
	binary, err := macho.Open(filepath.Join(staged, "Contents", "MacOS", update.ClientName))
	if err != nil {
		return errors.New("新版应用的可执行文件无效。")
	}
	defer binary.Close()
	if binary.Cpu != macho.CpuArm64 || binary.Type != macho.TypeExec {
		return errors.New("此更新不适用于 Apple 芯片。")
	}
	return nil
}

func installClient(exe, image string, m update.Manifest) error {
	app := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if filepath.Ext(app) != ".app" || exe != filepath.Join(app, "Contents", "MacOS", update.ClientName) ||
		!macBundleMatches(app, update.Version) {
		return errors.New("请从已安装的 Open Desktop 应用中更新。")
	}
	// Staging on the destination volume allows one atomic exchange: the old
	// bundle stays intact until the new bundle has been completely verified.
	dir, err := os.MkdirTemp(filepath.Dir(app), ".open-desktop-update-*")
	requiresApproval := errors.Is(err, fs.ErrPermission)
	if requiresApproval {
		dir, err = os.MkdirTemp("", "open-desktop-update-*")
	}
	if err != nil {
		return errors.New("应用所在位置不可写，请从已安装的应用中更新。")
	}
	defer os.RemoveAll(dir)
	staged := filepath.Join(dir, "Open Desktop.app")
	if err = stageMacApp(image, staged, m.Version); err != nil {
		return err
	}
	if !requiresApproval {
		err = unix.RenamexNp(staged, app, unix.RENAME_SWAP)
		if err == nil {
			return nil
		}
		if !errors.Is(err, fs.ErrPermission) {
			return errors.New("无法替换应用，已保留当前版本。")
		}
	}
	// Let macOS mediate the write for administrator-owned installations.
	if _, err = macCall("replaceApp", staged); err != nil {
		return errors.New("未能完成系统授权或替换应用，请重试。")
	}
	return nil
}
