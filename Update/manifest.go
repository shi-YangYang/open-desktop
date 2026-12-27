// Package update defines the signed release format shared by publishers, relay
// and native clients. The signing key never belongs on the relay.
package update

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	ClientName        = "open-desktop"
	Product           = "spark-sharkode" // Stable identifier for existing signed manifests and installed clients.
	MaxPackage  int64 = 256 << 20
	MaxManifest       = 16 << 10
	MaxNotes          = 2400
)

//go:embed version.txt
var versionText string

//go:embed release.pub
var publicText string

var Version = strings.TrimSpace(versionText)

func PublicKey() ed25519.PublicKey {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicText))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil
	}
	return ed25519.PublicKey(b)
}

func Extension(target string) string {
	switch target {
	case "windows-amd64":
		return ".exe"
	case "linux-amd64":
		return ".deb"
	case "darwin-arm64":
		return ".dmg"
	case "android-arm64":
		return ".apk"
	}
	return ""
}

func ValidTarget(target string) bool { return target == "ios" || Extension(target) != "" }

// Use three decimal components. The same order is used by Android versionCode.
func Number(v string) (int, error) {
	bad := errors.New("版本号须为 x.y.z，不能带前导零")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return 0, bad
	}
	code := 0
	for i, p := range parts {
		n, e := strconv.Atoi(p)
		if e != nil || n < 0 || strconv.Itoa(n) != p || i == 0 && n > 2099 || i != 0 && n > 999 {
			return 0, bad
		}
		code = code*1000 + n
	}
	if code == 0 {
		return 0, bad
	}
	return code, nil
}

type Manifest struct {
	Product   string `json:"product"`
	Target    string `json:"target"`
	Version   string `json:"version"`
	Notes     string `json:"notes"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Store     string `json:"store,omitempty"`
	Signature string `json:"signature,omitempty"`
}

var appleURL = regexp.MustCompile(`^https://(apps\.apple\.com/([a-zA-Z]{2}/)?app/([A-Za-z0-9%._~-]+/)?id[0-9]{5,18}|testflight\.apple\.com/join/[a-zA-Z0-9]{6,32})$`)

func (m Manifest) Filename() string {
	return "opendesktop" + Extension(m.Target)
}
func (m Manifest) signedBytes() ([]byte, error) {
	if m.Product != Product || !ValidTarget(m.Target) || len(m.Notes) > MaxNotes || !utf8.ValidString(m.Notes) {
		return nil, errors.New("产品、平台或更新说明无效")
	}
	if _, err := Number(m.Version); err != nil {
		return nil, err
	}
	if m.Target == "ios" {
		if m.Size != 0 || m.SHA256 != "" || !appleURL.MatchString(m.Store) {
			return nil, errors.New("iOS 仅支持 App Store 或 TestFlight 的 HTTPS 链接")
		}
	} else {
		digest, e := hex.DecodeString(m.SHA256)
		if m.Store != "" || m.Size <= 0 || m.Size > MaxPackage || e != nil || len(digest) != sha256.Size || hex.EncodeToString(digest) != m.SHA256 {
			return nil, errors.New("安装包长度或摘要无效")
		}
	}
	m.Signature = ""
	return json.Marshal(m)
}
func (m *Manifest) Sign(private ed25519.PrivateKey) error {
	b, err := m.signedBytes()
	if err != nil {
		return err
	}
	if len(private) != ed25519.PrivateKeySize {
		return errors.New("签名密钥无效")
	}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, b))
	return nil
}
func (m Manifest) Verify(key ed25519.PublicKey) error {
	b, err := m.signedBytes()
	if err != nil {
		return err
	}
	sig, e := base64.StdEncoding.DecodeString(m.Signature)
	if len(key) != ed25519.PublicKeySize || e != nil || !ed25519.Verify(key, b, sig) {
		return errors.New("版本签名验证失败")
	}
	return nil
}

var errReadManifest = errors.New("版本清单传输中断，请重试")

func Decode(r io.Reader, key ed25519.PublicKey) (Manifest, error) {
	var m Manifest
	b, err := io.ReadAll(io.LimitReader(r, MaxManifest+1))
	if err != nil {
		return m, errReadManifest
	}
	if len(b) > MaxManifest {
		return m, errors.New("版本清单超过限制")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if !utf8.Valid(b) || dec.Decode(&m) != nil || dec.Decode(new(any)) != io.EOF {
		return m, errors.New("版本清单格式不正确")
	}
	return m, m.Verify(key)
}

// CopyPackage streams a bounded signed object. Never publish or expose the
// destination to an installer unless size and digest both match exactly.
func (m Manifest) CopyPackage(dst io.Writer, src io.Reader) error {
	if m.Size <= 0 || m.Size > MaxPackage {
		return errors.New("安装包大小无效")
	}
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(dst, h), io.LimitReader(src, m.Size+1))
	if errors.Is(e, ErrWithdrawn) {
		return ErrWithdrawn
	}
	if e != nil {
		return errors.New("安装包传输中断，请重试")
	}
	if n != m.Size || hex.EncodeToString(h.Sum(nil)) != m.SHA256 {
		return errors.New("安装包与已签名的清单不符")
	}
	return nil
}
