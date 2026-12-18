package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"spark-sharkode/Update"
)

// Only validated, single-line values may reach GITHUB_OUTPUT. Notes stay in
// the dispatch input, never in a shell fragment or a workflow output.
func plan(args []string, out io.Writer) error {
	f := flag.NewFlagSet("plan", flag.ContinueOnError)
	desktop := f.String("version", "", "桌面版 x.y.z，默认 Update/version.txt")
	android := f.String("android-version", "", "Android x.y.z，默认跟随桌面版")
	notes := f.String("notes", "", "更新说明")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("不支持额外的发布参数")
	}
	if *desktop == "" {
		*desktop = update.Version
	}
	if *android == "" {
		*android = *desktop
	}
	if _, err := update.Number(*desktop); err != nil {
		return fmt.Errorf("version: %w", err)
	}
	code, err := update.Number(*android)
	if err != nil {
		return fmt.Errorf("android_version: %w", err)
	}
	if len(*notes) > update.MaxNotes || !utf8.ValidString(*notes) {
		return fmt.Errorf("更新说明必须为 UTF-8，最多 %d 字节", update.MaxNotes)
	}
	address := os.Getenv(relayKey)
	if !relayChars.MatchString(address) {
		return errors.New("请在 Actions 仓库变量 " + relayKey + " 中填写公开 HTTPS 地址")
	}
	origin, err := readRelay(strings.NewReader(relayKey + "=" + address))
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "version=%s\nandroid_version=%s\nandroid_code=%d\norigin=%s\n", *desktop, *android, code, origin)
	return err
}
