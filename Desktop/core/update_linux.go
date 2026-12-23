//go:build !android

package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"

	"spark-sharkode/Update"
)

func installClient(exe, path string, m update.Manifest) error {
	if exe != "/usr/lib/open-desktop/open-desktop" {
		return errors.New("仅从系统软件包安装的 Open Desktop 可以原位更新。")
	}
	file, err := os.Open(path)
	if err != nil {
		return errors.New("无法读取已下载的更新，请重试。")
	}
	defer file.Close()
	manifest, err := json.Marshal(m)
	if err != nil {
		return errors.New("请重新检查更新。")
	}
	// Polkit owns the password prompt. The system launcher consumes bytes,
	// not a user-writable file path, and verifies the signature again as root.
	cmd := exec.Command("/usr/bin/pkexec", "--disable-internal-agent", "/usr/bin/open-desktop", "--install-update")
	cmd.Stdin = io.MultiReader(bytes.NewReader(append(manifest, '\n')), file)
	if err = cmd.Run(); err == nil {
		return nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 126:
			return errors.New("已取消系统授权，未安装更新。")
		case 127:
			return errors.New("未获得系统安装权限，请使用管理员账号授权。")
		}
	}
	return errors.New("系统未能安装更新，请检查软件包管理器和磁盘空间后重试。")
}
