//go:build linux && !android

package ubuntu

import (
	"context"
	"errors"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

// LoginStore only stores the scoped login token in the user's Secret Service.
// Missing or locked keyrings fail closed; the token is never an argument.
type LoginStore struct{}

func secret(op, key, value string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	args := []string{op}
	if op == "store" {
		args = append(args, "--label=Open Desktop")
	}
	args = append(args, "application", "spark-sharkode", "origin", key)
	cmd := exec.CommandContext(ctx, "/usr/bin/secret-tool", args...)
	cmd.Stdin = strings.NewReader(value)
	b, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (LoginStore) ReadLogin(key string) string { return secret("lookup", key, "") }
func (LoginStore) WriteLogin(key, value string) {
	if value == "" {
		secret("clear", key, "")
		return
	}
	secret("store", key, value)
}

func OpenBrowser(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("登录地址无效")
	}
	cmd := exec.Command("/usr/bin/xdg-open", address)
	if err = cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
