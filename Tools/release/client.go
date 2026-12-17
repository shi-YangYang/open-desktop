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
	"os/exec"
	"path/filepath"
	"regexp"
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

// Bash packaging scripts use relay-flags. Windows uses the same validation
// here rather than relying on a specific shell or a hand-written go build.
func clientBuild(target string, args []string) error {
	flags := flag.NewFlagSet(target, flag.ContinueOnError)
	dev := flags.Bool("dev", false, "构建开发版")
	helper := flags.String("capture-sha", "", "Windows 采集程序 SHA-256")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("不支持额外的客户端构建参数")
	}
	relay, err := relayFlag(*dev)
	if err != nil {
		return err
	}
	if target == "relay-flags" {
		fmt.Println(relay)
		return nil
	}
	path := "build"
	if *dev {
		path = filepath.Join(path, "dev", "windows")
	}
	if err := os.MkdirAll(path, 0755); err != nil {
		return err
	}
	out := filepath.Join(path, "spark-sharkode.exe")
	ld := "-H=windowsgui " + relay
	if *helper != "" {
		sum, e := hex.DecodeString(*helper)
		if e != nil || len(sum) != 32 {
			return errors.New("采集程序 SHA-256 必须是 64 位十六进制值")
		}
		ld += " -X=main.captureHelperSHA=" + strings.ToLower(*helper)
	}
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ld, "-o", out, "./Windows")
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	fmt.Println(out)
	return nil
}
