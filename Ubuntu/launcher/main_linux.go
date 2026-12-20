// The dynamic loader runs before Tauri can display a missing-library error.
// The .deb installs this small preflight at /usr/bin/spark-sharkode. exec
// replaces it with the real client, leaving no launcher or Go sidecar running.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func main() {
	path, err := os.Executable()
	if err == nil {
		exe := filepath.Join(filepath.Dir(path), "../lib/spark-sharkode/spark-sharkode")
		check := exec.Command("/usr/bin/ldd", exe)
		check.Env = append(os.Environ(), "LC_ALL=C")
		data, failure := check.CombinedOutput()
		if failure == nil && !strings.Contains(string(data), "not found") {
			err = syscall.Exec(exe, append([]string{exe}, os.Args[1:]...), os.Environ())
		} else if strings.Contains(string(data), "libwebkit2gtk-4.1.so.0 => not found") {
			installWebKit()
			os.Exit(1)
		}
	}
	message := "无法载入桌面组件，请用系统软件安装器重新安装 Open Desktop。"
	fmt.Fprintln(os.Stderr, message, err)
	_ = exec.Command("/usr/bin/zenity", "--error", "--title=Open Desktop", "--text="+message).Run()
	os.Exit(1)
}

func installWebKit() {
	message := "运行此应用需要 WebKitGTK 4.1。请安装 libwebkit2gtk-4.1-0 后重新打开应用。"
	fmt.Fprintln(os.Stderr, message)
	if exec.Command("/usr/bin/zenity", "--question", "--title=Open Desktop", "--text="+message,
		"--ok-label=安装 WebKitGTK", "--cancel-label=退出").Run() != nil {
		return
	}
	if exec.Command("/usr/bin/xdg-open", "apt:libwebkit2gtk-4.1-0").Run() != nil {
		_ = exec.Command("/usr/bin/zenity", "--info", "--title=Open Desktop",
			"--text=请在终端运行：\nsudo apt install libwebkit2gtk-4.1-0").Run()
	}
}
