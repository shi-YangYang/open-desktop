package main

import (
	"bufio"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"spark-sharkode/Update"
)

// Never source or embed the .env file: even on a shared build machine only
// the public origin, not an owner key or application secret, may enter a binary.
const relayKey = "SPARK_SHARKODE_PUBLIC_URL"

var relaySetting = regexp.MustCompile(`^(?:export[ \t]+)?` + relayKey + `[ \t]*=[ \t]*(.*)$`)
var relayChars = regexp.MustCompile(`^https://[a-zA-Z0-9.:\[\]-]+/?$`)

var relayLabel = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

// net/url parses authorities, not DNS names. Reject mistakes before pinning
// an unusable address in every client, without requiring DNS during a build.
func validRelayHost(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	name := u.Hostname()
	if addr, err := netip.ParseAddr(name); err == nil {
		return addr.Is6() == strings.HasPrefix(u.Host, "[")
	}
	name = strings.TrimSuffix(name, ".")
	if len(name) > 253 || strings.HasPrefix(u.Host, "[") || strings.Trim(name, "0123456789.") == "" {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if !relayLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func readRelay(r io.Reader) (string, error) {
	var value string
	found := false
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(lines.Text(), "\uFEFF"))
		match := relaySetting.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		if found {
			return "", errors.New(".env 中重复设置了 " + relayKey)
		}
		found = true
		value = strings.TrimSpace(match[1])
		if i := strings.IndexAny(value, " \t"); i >= 0 && strings.HasPrefix(strings.TrimSpace(value[i:]), "#") {
			value = value[:i]
		}
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[0] == value[len(value)-1] {
			value = value[1 : len(value)-1]
		}
	}
	if err := lines.Err(); err != nil {
		return "", err
	}
	if value == "" {
		return "", nil
	}
	origin, err := update.Server(value)
	if err != nil || !relayChars.MatchString(value) || !validRelayHost(origin) {
		return "", errors.New(".env 中的 " + relayKey + " 必须是 HTTPS 域名或 IP，可含端口，不含账号、路径和参数")
	}
	return origin, nil
}

func relayFlag(dev bool) (string, error) {
	var origin string
	f, err := os.Open(".env")
	if err == nil {
		defer f.Close()
		origin, err = readRelay(f)
	}
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if origin == "" {
		if !dev {
			return "", errors.New("请先在根目录 .env 填写 " + relayKey + "，格式见 .env.example")
		}
		return "", nil // Unconfigured development builds retain manual server selection.
	}
	return "-X=spark-sharkode/Session.bundledRelay=" + origin, nil
}

func clientBuild(target string, args []string) error {
	flags := flag.NewFlagSet(target, flag.ContinueOnError)
	dev := flags.Bool("dev", false, "构建开发版")
	helper := flags.String("capture-sha", "", "Windows 采集程序 SHA-256")
	arch := runtime.GOARCH
	if target == "ubuntu" {
		flags.StringVar(&arch, "arch", ubuntuArch, "Ubuntu x64（amd64）")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("不支持额外的客户端构建参数")
	}
	if target == "ubuntu" && arch != ubuntuArch {
		return errors.New("Ubuntu 只支持 x64（amd64）")
	}
	relay, err := relayFlag(*dev)
	if err != nil {
		return err
	}
	if target == "relay-flags" {
		fmt.Println(relay)
		return nil
	}
	if _, err = update.Number(update.Version); err != nil {
		return err
	}
	path := "build"
	if *dev {
		path = filepath.Join(path, "dev", target)
	}
	if *helper != "" && target != "windows" {
		return errors.New("仅 Windows 支持指定采集程序")
	}
	binary := update.ClientName
	switch target {
	case "macos":
		if runtime.GOOS != "darwin" || arch != "arm64" {
			return errors.New("请在 Apple 芯片 Mac 上使用 arm64 工具链构建 macOS 客户端")
		}
		path = filepath.Join(path, binary+".app", "Contents", "MacOS")
	case "windows":
		binary += ".exe"
		arch = "amd64"
		if *helper != "" {
			sum, e := hex.DecodeString(*helper)
			if e != nil || len(sum) != 32 {
				return errors.New("采集程序 SHA-256 必须是 64 位十六进制值")
			}
			relay = strings.TrimSpace(relay + " -X=spark-sharkode/Desktop/core.captureHelperSHA=" + strings.ToLower(*helper))
		}
	case "ubuntu":
		if !*dev {
			path = filepath.Join(path, target, arch)
		}
	default:
		return errors.New("不支持的桌面系统")
	}
	if err := os.MkdirAll(path, 0755); err != nil {
		return err
	}
	out := filepath.Join(path, binary)
	if err := buildDesktop(target, arch, out, relay, *dev); err != nil {
		return err
	}
	fmt.Println(out)
	if target == "ubuntu" && !*dev {
		launcher := filepath.Join(path, "launcher")
		if err := buildLauncher(arch, launcher); err != nil {
			return err
		}
		return ubuntuPackage(out, launcher)
	}
	return nil
}
