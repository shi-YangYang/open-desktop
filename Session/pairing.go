// Package session is the shared transport for the two native hosts and viewers.
package session

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"spark-sharkode/Session/devicepolicy"
	"spark-sharkode/internal/accesscode"
	"spark-sharkode/internal/devicebook"
)

const scheme = "spark-sharkode"

var encoding = base64.RawURLEncoding
var expired = errors.New("配对已过期或已停止，请在电脑端重新开启共享")
var httpClient = &http.Client{Timeout: 14 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type grant struct {
	display string               // host-only display restriction for a returning device
	binding string               // local identity of a previously bound device, never supplied by the relay
	Rights  *devicepolicy.Rights `json:"rights"`
	Device  string               `json:"device"`
	Session string               `json:"session"`
	Token   string               `json:"token"`
	Claim   string               `json:"claim"`
	Number  string               `json:"number,omitempty"`
}

// Async close and reconnects must keep the exact transport (including
// its TLS trust roots) that the session was created with.
func sessionClient() *http.Client {
	transport := httpClient.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	return &http.Client{Transport: transport, Timeout: httpClient.Timeout, CheckRedirect: httpClient.CheckRedirect, Jar: httpClient.Jar}
}

func (l *Link) post(ctx context.Context, op string, data, reply any) error {
	return enrollWith(l.client, ctx, l.endpoint, op, l.grant.Token, "", data, reply)
}

func enroll(ctx context.Context, endpoint, op, token, login string, data any, reply any) error {
	return enrollWith(httpClient, ctx, endpoint, op, token, login, data, reply)
}
func enrollWith(client *http.Client, ctx context.Context, endpoint, op, token, login string, data any, reply any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint+"/v1/enroll/"+op, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Spark-Policy", "1")
	if presence, ok := data.(devicePresence); ok {
		req.Header.Set(devicepolicy.ShareListHeader, "1")
		if login != "" {
			req.Header.Set(devicebook.Header, "1")
			req.Header.Set(devicebook.HistoryHeader, cmp.Or(presence.historyTag, "1"))
		}
		if presence.state != "" {
			req.Header.Set(devicepolicy.DesktopStateHeader, presence.state)
		}
	}
	if op == "share" && login != "" {
		req.Header.Set(devicepolicy.AccountShareHeader, "1")
	}
	if op == "arm" {
		req.Header.Set(devicepolicy.RollingApprovalHeader, "1")
	}
	if login != "" {
		req.Header.Set("X-Spark-Session", login)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		if reply != nil {
			if op == "presence" {
				// The result can remove saved bindings. A valid prefix of a
				// broken or oversized response is not a complete directory.
				limit := int64(64 << 10)
				if login != "" {
					limit = 128 << 10 // includes the account's display-only history
				}
				raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
				if err != nil {
					return err
				}
				if int64(len(raw)) > limit {
					return invalidResponse
				}
				return json.Unmarshal(raw, reply)
			}
			return json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(reply)
		}
	case 204:
	case 403:
		return loginRequired
	case 401, 410:
		if op == "device-note" {
			return errors.New("设备记录已变化，请刷新后重试")
		}
		if op == "share" && resp.StatusCode == 401 {
			if resp.Header.Get("X-Spark-Activation") == "owner" {
				return ErrOwnerSetup
			}
			return ErrActivationRequired
		}
		if op == "start" {
			return errors.New("中转密钥不正确")
		}
		return expired
	case 404:
		if op == "device-note" || op == "device-group" {
			return errors.New("请先升级中转服务以同步设备设置")
		}
		if op == "share" || op == "join" || op == "join-account" || op == "share-password" {
			return errors.New("中转服务尚不支持设备代码，请先升级中转服务")
		}
		return errors.New("中转服务未找到对应功能")
	case 409:
		if op == "device-group" {
			return errors.New("分组已在其他设备上变更，请核对后再保存")
		}
		if op == "device-note" {
			return errors.New("设备资料已在另一端修改，请核对后重试")
		}
		if op == "share" {
			return errors.New("本机已有连接，请先结束当前会话")
		}
		return errors.New("设备离线、正在使用或另一端未同意绑定")
	case 422:
		if op == "join-account" {
			return errors.New("请刷新设备列表，确认电脑仍在共享且登录同一钉钉账号")
		}
		if op == "join" {
			return errors.New("设备代码或连接密码不正确，或共享已结束。多次输错请稍后再试")
		}
		if op == "request" {
			return errors.New("连接密码或设备验证码不正确，请重新输入")
		}
		return errors.New("设备验证码错误或已过期，请重新获取")
	case 428:
		if op == "claim" {
			return errors.New("不同账号请使用设备代码和连接密码")
		}
		return errors.New("请刷新设备列表，输入被控电脑上的验证码")
	case 423:
		if resp.Header.Get(devicepolicy.DesktopStateHeader) == devicepolicy.DesktopLocked {
			return errors.New("电脑已锁屏，解锁后可重新连接")
		}
		return errors.New("管理策略不允许此操作，请检查设备权限或更新客户端")
	case 429:
		if op == "device-note" {
			return errors.New("设备设置已满，请先移除旧记录")
		}
		if op == "share" {
			return errors.New("暂时无法开启共享，请稍后再试")
		}
		if op == "start" && resp.Header.Get("Retry-After") == "60" {
			return errors.New("中转密钥尝试次数过多，请稍后再试")
		}
		return errors.New("中转连接已满，请稍后再试")
	default:
		return errors.New("中转服务响应异常：" + strconv.Itoa(resp.StatusCode))
	}
	return nil
}

func address(u *url.URL) bool {
	if u == nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Path != "" && u.Path != "/" {
		return false
	}
	if port := u.Port(); port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return !strings.ContainsAny(u.Hostname(), "% \t\r\n")
}

func (g grant) valid() bool {
	d, err := uuid.Parse(g.Device)
	s, err2 := uuid.Parse(g.Session)
	return err == nil && err2 == nil && d.String() == g.Device && s.String() == g.Session && len(g.Token) == 43
}

func OpenHost(server, ownerKey string) (*Link, error) {
	return openHost(nil, server, ownerKey)
}

func (a *Account) OpenHost(server, ownerKey string) (*Link, error) {
	return openHost(a, server, ownerKey)
}

func openHost(a *Account, server, ownerKey string) (*Link, error) {
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil || !address(u) || u.Scheme != "https" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("请填写 HTTPS 中转地址，例如 https://desk.example.org")
	}
	if !accesscode.Valid(ownerKey) {
		return nil, errors.New("中转密钥：" + accesscode.Requirement)
	}
	var g grant
	endpoint := "https://" + u.Host
	access := permission{ctx: context.Background()}
	if a != nil {
		access, err = a.permit(endpoint)
		if err != nil {
			return nil, err
		}
	}
	if err = enroll(access.ctx, endpoint, "start", ownerKey, access.token, nil, &g); err != nil {
		return nil, err
	}
	return startInvitation(access, endpoint, u.Host, g, &invitation{})
}

func startInvitation(access permission, endpoint, host string, g grant, offer *invitation) (*Link, error) {
	if !g.valid() || !isLoginToken(g.Claim) {
		return nil, errors.New("中转配对信息无效")
	}
	var key [32]byte
	rand.Read(key[:])
	invite := url.URL{Scheme: scheme, Host: host, RawQuery: url.Values{"device": {g.Device}, "claim": {g.Claim}}.Encode(), Fragment: encoding.EncodeToString(key[:])}
	g.Claim = ""
	offer.value = invite.String()
	return access.protect(startRole(endpoint, g, key, offer, true, nil, nil)), nil
}

func OpenViewer(link string) (*Link, error) {
	return openViewer(nil, link)
}

func (a *Account) OpenViewer(link string) (*Link, error) {
	return openViewer(a, link)
}

func openViewer(a *Account, link string) (*Link, error) {
	u, err := url.Parse(strings.TrimSpace(link))
	invalid := errors.New("请粘贴被控电脑上的完整配对链接")
	if err != nil || len(link) > 2048 || !address(u) || u.Scheme != scheme {
		return nil, invalid
	}
	key, err := encoding.DecodeString(u.Fragment)
	device, claim := u.Query().Get("device"), u.Query().Get("claim")
	if err != nil || len(key) != 32 || len(device) != 36 || len(claim) != 43 {
		return nil, invalid
	}
	var g grant
	endpoint := "https://" + u.Host
	access := permission{ctx: context.Background()}
	if a != nil {
		access, err = a.permit(endpoint)
		if err != nil {
			return nil, err
		}
	}
	if err = enroll(access.ctx, endpoint, "claim", "", access.token, map[string]string{"device": device, "secret": claim}, &g); err != nil {
		return nil, err
	}
	if g.Device != device || !g.valid() {
		return nil, invalid
	}
	return access.protect(start(endpoint, g, [32]byte(key), "")), nil
}

func (l *Link) waitForViewer(ctx context.Context) error {
	poll := map[string]string{"device": l.grant.Device}
	if offer := l.invite.Load(); offer != nil && offer.name != "" {
		poll["name"] = offer.name
	}
	for ctx.Err() == nil {
		var result struct {
			Ready  bool
			Public string
		}
		err := l.post(ctx, "poll", poll, &result)
		if err != nil {
			return err
		}
		if result.Ready {
			if result.Public != "" {
				offer := l.invite.Load()
				if offer == nil || offer.private == nil {
					return badPacket
				}
				key, err := numberKey(offer.private, result.Public, l.grant, true)
				if err != nil {
					return err
				}
				l.key = key
			}
			return nil
		}
	}
	return ctx.Err()
}
