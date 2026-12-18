// Command release signs releases locally. Only public manifests and installers
// are uploaded to the web console; never send publisher.key to the relay.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"spark-sharkode/Update"
)

func keyPath() (string, error) {
	if p := os.Getenv("SPARK_SHARKODE_SIGNING_KEY"); p != "" {
		return filepath.Abs(p)
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(home, ".config", "spark-sharkode", "publisher.key"), nil
}
func initKey() error {
	path, e := keyPath()
	if e != nil {
		return e
	}
	const pubPath = "Update/release.pub"
	old, e := os.ReadFile(pubPath)
	if e != nil {
		return e
	}
	if len(bytes.TrimSpace(old)) > 0 {
		return errors.New("已有发布公钥，未更改。请使用与其匹配的私钥")
	}
	pub, private, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.WriteString(base64.StdEncoding.EncodeToString(private.Seed()) + "\n")
	if c := f.Close(); e == nil {
		e = c
	}
	if e != nil {
		os.Remove(path)
		return e
	}
	if e = os.WriteFile(pubPath, []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0644); e != nil {
		os.Remove(path)
		return e
	}
	fmt.Println("已创建本地签名密钥（仅备份，不上传）：", path)
	fmt.Println("发布公钥：", pubPath)
	return nil
}
func checkFormat(path, target string) error {
	invalid := errors.New("文件与目标平台不匹配")
	if strings.ToLower(filepath.Ext(path)) != update.Extension(target) {
		return invalid
	}
	switch target {
	case "windows-amd64":
		info, e := buildinfo.ReadFile(path)
		if e != nil || info.Path != "spark-sharkode/Windows" {
			return invalid
		}
		env := map[string]string{}
		for _, s := range info.Settings {
			env[s.Key] = s.Value
		}
		if env["GOOS"] != "windows" || env["GOARCH"] != "amd64" {
			return invalid
		}
	case "android-arm64":
		z, e := zip.OpenReader(path)
		if e != nil {
			return invalid
		}
		defer z.Close()
		for _, n := range []string{"AndroidManifest.xml", "lib/arm64-v8a/libgojni.so", "classes.dex"} {
			entry, e := z.Open(n)
			if e != nil {
				return invalid
			}
			entry.Close()
		}
	case "darwin-amd64", "darwin-arm64":
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		if _, e = f.Seek(-512, io.SeekEnd); e != nil {
			return invalid
		}
		var b [4]byte
		if _, e = io.ReadFull(f, b[:]); e != nil || string(b[:]) != "koly" {
			return invalid
		}
	default:
		return invalid
	}
	return nil
}
func sign(args []string) error {
	flags := flag.NewFlagSet("sign", flag.ContinueOnError)
	m := update.Manifest{Product: update.Product, Version: update.Version}
	flags.StringVar(&m.Target, "target", "", "windows-amd64 | darwin-arm64 | darwin-amd64 | android-arm64 | ios")
	flags.StringVar(&m.Notes, "notes", "", "更新说明")
	flags.StringVar(&m.Store, "store", "", "App Store / TestFlight URL (iOS only)")
	file := flags.String("file", "", "本机安装包路径")
	out := flags.String("out", "", "输出清单路径")
	if e := flags.Parse(args); e != nil {
		return e
	}
	if flags.NArg() != 0 || !update.ValidTarget(m.Target) {
		return errors.New("请指定正确的 -target")
	}
	if m.Target != "ios" {
		if e := checkFormat(*file, m.Target); e != nil {
			return e
		}
		f, e := os.Open(*file)
		if e != nil {
			return e
		}
		defer f.Close()
		h := sha256.New()
		m.Size, e = io.Copy(h, io.LimitReader(f, update.MaxPackage+1))
		if e != nil {
			return e
		}
		m.SHA256 = hex.EncodeToString(h.Sum(nil))
	} else if *file != "" {
		return errors.New("iOS 请用 -store，不上传安装包")
	}
	path, e := keyPath()
	if e != nil {
		return e
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	seed, e := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if e != nil || len(seed) != ed25519.SeedSize {
		return errors.New("无法读取发布私钥")
	}
	if e = m.Sign(ed25519.NewKeyFromSeed(seed)); e != nil {
		return e
	}
	if e = m.Verify(update.PublicKey()); e != nil {
		return errors.New("私钥与客户端内置公钥不匹配")
	}
	data, e := json.MarshalIndent(m, "", "  ")
	if e != nil {
		return e
	}
	if *out == "" {
		*out = filepath.Join("build", m.Filename()+".json")
	}
	if filepath.Ext(*out) != ".json" {
		return errors.New("输出文件必须是 .json")
	}
	if e = os.MkdirAll(filepath.Dir(*out), 0755); e != nil {
		return e
	}
	if e = os.WriteFile(*out, append(data, '\n'), 0644); e != nil {
		return e
	}
	fmt.Println(*out)
	return nil
}
func run() error {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "relay-flags", "windows":
			return clientBuild(os.Args[1], os.Args[2:])
		case "plan":
			return plan(os.Args[2:], os.Stdout)
		case "keygen":
			return initKey()
		case "sign":
			return sign(os.Args[2:])
		case "version", "build-code":
			code, e := update.Number(update.Version)
			if e != nil {
				return e
			}
			if os.Args[1] == "version" {
				fmt.Println(update.Version)
			} else {
				fmt.Println(code)
			}
			return nil
		}
	}
	return errors.New("用法：go run ./Tools/release keygen | plan -h | version | build-code | sign -h | windows | relay-flags")
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
