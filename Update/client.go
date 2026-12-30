package update

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// DownloadTimeout covers one signed package, including all range requests.
// The relay must allow at least this much time for a progressing download.
const DownloadTimeout = 30 * time.Minute

type Report struct {
	Current string    `json:"current"`
	Target  string    `json:"target"`
	Release *Manifest `json:"release,omitempty"`
}

func Target() string {
	if runtime.GOOS == "ios" {
		return "ios"
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

func Server(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	bad := errors.New("请填写完整的 HTTPS 更新服务器地址，不含路径、账号和参数")
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.Hostname() == "" || u.User != nil || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(u.Hostname(), "% \t\n\r") || strings.HasSuffix(u.Host, ":") {
		return "", bad
	}
	if port := u.Port(); port != "" {
		if n, e := strconv.Atoi(port); e != nil || n < 1 || n > 65535 {
			return "", bad
		}
	}
	return "https://" + u.Host, nil
}

var updateUnavailable = errors.New("无法连接更新服务，请检查网络、地址和 HTTPS 证书")

type client struct {
	target, current string
	key             ed25519.PublicKey
	transport       http.RoundTripper
}

func native() client                                           { return client{target: Target(), current: Version, key: PublicKey()} }
func Check(ctx context.Context, server string) (Report, error) { return native().check(ctx, server) }
func Download(ctx context.Context, server string, m Manifest, directory string) (string, error) {
	return native().download(ctx, server, m, directory)
}

func (c client) get(ctx context.Context, server, suffix string, offset int64) (*http.Response, error) {
	endpoint, err := Server(server)
	if err != nil {
		return nil, err
	}
	if !ValidTarget(c.target) {
		return nil, errors.New("此平台暂不支持在线更新")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/v1/releases/"+c.target+suffix, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
		req.Header.Set("If-Range", strconv.Quote(strings.TrimPrefix(suffix, "/")))
	}
	h := http.Client{Transport: c.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := h.Do(req)
	if err != nil {
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			return nil, updateUnavailable
		}
		return nil, temporary{updateUnavailable, 0}
	}
	switch resp.StatusCode {
	case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		resp.Body.Close()
		return nil, busyError(resp.Header.Get("Retry-After"))
	}
	return resp, nil
}

// Both callers verify the signed manifest before comparing versions.
func (c client) available(m Manifest) (bool, error) {
	if m.Target != c.target {
		return false, errors.New("版本与设备平台不匹配")
	}
	if _, err := Number(c.current); err != nil {
		return false, err
	}
	return m.Version != c.current, nil
}

func (c client) check(ctx context.Context, server string) (Report, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// A handover can fail before any response arrives. Try at 1, 3 and 6s
	// within the original deadline. Once a server replies, retry at most once.
	retries := 3
	for attempt := 1; ; attempt++ {
		info, err := c.lookup(ctx, server)
		retry, ok := err.(temporary)
		if !ok {
			return info, err
		}
		if retry.error != updateUnavailable {
			retries = 1
		}
		if attempt > retries || !waitRetry(ctx, attempt, retry.after) {
			return info, err
		}
	}
}

func (c client) lookup(ctx context.Context, server string) (Report, error) {
	info := Report{Current: c.current, Target: c.target}
	resp, err := c.get(ctx, server, "", 0)
	if err != nil {
		return info, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 204:
		return info, nil
	case 404:
		return info, errors.New("服务器尚未启用客户端更新")
	case 200:
	default:
		return info, errors.New("更新服务暂不可用")
	}
	m, err := Decode(resp.Body, c.key)
	if err == errReadManifest {
		return info, temporary{err, 0}
	}
	if err != nil {
		return info, err
	}
	ready, err := c.available(m)
	if ready {
		info.Release = &m
	}
	return info, err
}

// Stage in the destination directory. No executable content is launched, and
// a truncated or unsigned package never reaches its final filename.
func (c client) download(ctx context.Context, server string, m Manifest, directory string) (string, error) {
	return c.save(ctx, server, m, directory, nil)
}

func (c client) save(ctx context.Context, server string, m Manifest, directory string, progress func(int64)) (string, error) {
	if err := m.Verify(c.key); err != nil {
		return "", err
	}
	if ready, e := c.available(m); e != nil || !ready || m.Target == "ios" {
		return "", errors.New("当前版本无需下载，或此安装包不适用于本机")
	}
	if !filepath.IsAbs(directory) {
		return "", errors.New("下载目录无效")
	}
	ctx, cancel := context.WithTimeout(ctx, DownloadTimeout)
	defer cancel()
	stream := packageStream{ctx: ctx, client: c, server: server, manifest: m, progress: progress}
	if err := stream.open(); err != nil {
		return "", err
	}
	defer stream.close()
	f, err := os.CreateTemp(directory, ".spark-sharkode-*.part")
	if err != nil {
		return "", errors.New("下载目录不可写")
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	err = m.CopyPackage(f, &stream)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if ctx.Err() == context.DeadlineExceeded {
		return "", errors.New("下载超时，请检查网络后重试")
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	tag := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(tmp), ".spark-sharkode-"), ".part")
	name := filepath.Join(directory, strings.TrimSuffix(m.Filename(), Extension(c.target))+"-"+tag+Extension(c.target))
	if e := os.Rename(tmp, name); e != nil {
		return "", errors.New("无法保存安装包")
	}
	return name, nil
}

// These two small adapters are shared by the Apple C ABI and Android JNI.
func CheckJSON(server string) (string, error) {
	return CheckJSONContext(context.Background(), server)
}
func CheckJSONContext(ctx context.Context, server string) (string, error) {
	info, e := Check(ctx, server)
	if e != nil {
		return "", e
	}
	b, e := json.Marshal(info)
	return string(b), e
}
func DownloadJSON(server, raw, directory string) (string, error) {
	return NewTransfer(context.Background(), server).Run(raw, directory)
}
