package session

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"spark-sharkode/internal/dinglogin"
)

const androidApp = runtime.GOOS == "android"
const nativeMobile = androidApp || runtime.GOOS == "ios"

var unexpectedReturn = errors.New("本次登录不匹配，请在原设备完成授权")
var sdkUnavailable = errors.New("中转服务暂不支持钉钉原生登录")
var wrongEnterprise = errors.New("企业不匹配，请使用管理员指定企业的钉钉账号登录。")
var authorizationDenied = errors.New("钉钉授权未完成，请重新登录。")

// Android prefers the SDK. In a browser, complete the exchange over
// loopback before trying to foreground the app; a blocked scheme is cosmetic.
func (a *Account) startLogin(server string, sdk bool) (string, error) {
	start := dinglogin.Start{Device: a.loginDevice(server), Mobile: runtime.GOOS == "ios", OpenDesktop: runtime.GOOS == "ios", Android: sdk}
	var listener net.Listener
	if !start.Mobile && !sdk {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return "", errors.New("无法接收本机登录结果，请重试")
		}
		listener = ln
		start.Port = uint16(ln.Addr().(*net.TCPAddr).Port)
		defer func() {
			if listener != nil {
				listener.Close()
			}
		}()
	}
	sent := time.Now()
	result, err := authCall(context.Background(), server, "dingtalk/start", "", start)
	if errors.Is(err, sdkUnavailable) {
		// Pre-SDK relays reject the new start mode; never open the old
		// embedded DingTalk web page that can swallow its own callback.
		return a.startLogin(server, false)
	}
	if err != nil {
		if errors.Is(err, policyChanged) {
			a.mu.Lock()
			a.reset(err.Error())
			a.mu.Unlock()
		}
		return "", err
	}
	if !isLoginToken(result.Proof) || result.TTL <= 0 || result.TTL > maxLoginWindow.Milliseconds() {
		return "", invalidResponse
	}
	var returnURL string
	if sdk {
		if result.Android == nil || result.Android.ClientID == "" || !isLoginToken(result.Android.State) || result.URL != "" {
			return "", invalidResponse
		}
	} else {
		if result.Android != nil || result.ReturnTo != start.Endpoint() {
			return "", errors.New("中转服务不支持自动登录，请先更新中转服务")
		}
		dest, err := url.Parse(result.URL)
		if err != nil || dest.User != nil || dest.Scheme != "https" || "https://"+dest.Host != server ||
			dest.EscapedPath() != "/v1/auth/dingtalk/authorize" || dest.Fragment != "" {
			return "", errors.New("授权地址与中转服务不一致，请检查 HTTPS 访问地址")
		}
		state := dest.Query().Get("request")
		if !isLoginToken(state) || dest.RawQuery != "request="+state {
			return "", invalidResponse
		}
		returnURL = result.ReturnTo + "?state=" + state + "&"
	}
	until := sent.Add(time.Duration(result.TTL) * time.Millisecond)
	if !time.Now().Before(until) {
		return "", authorizationExpired
	}
	ctx, cancel := context.WithDeadline(context.Background(), until)
	a.mu.Lock()
	a.ctx, a.cancel, a.expires = ctx, cancel, until
	a.phase, a.reason, a.proof = "authorizing", "", result.Proof
	a.returnURL, a.android = returnURL, result.Android
	a.mu.Unlock()
	if listener != nil {
		a.listenForLogin(ctx, listener)
		listener = nil // ownership transferred until completion, cancellation or expiry
	}
	return result.URL, nil
}

func (a *Account) listenForLogin(ctx context.Context, ln net.Listener) {
	addr := ln.Addr().String()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		if r.Method != "GET" || r.Host != addr || r.URL.IsAbs() || r.URL.Path != "/dingtalk/return" {
			http.NotFound(w, r)
			return
		}
		a.op.Lock()
		err := a.finishLogin("http://" + addr + r.RequestURI)
		a.op.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if androidApp {
			w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta http-equiv="refresh" content="0;url=` + dinglogin.MobileURL + `"><title>登录成功 · Open Desktop</title>
<main><h1>登录成功</h1><p>如未自动跳转，请直接切回 Open Desktop。</p><a href="` + dinglogin.MobileURL + `">打开 Open Desktop</a></main></html>`))
			return
		}
		w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>登录成功 · Open Desktop</title><main><h1>登录成功</h1>请返回 Open Desktop，可以关闭此页面。</main></html>`))
	})
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 4096}
	srv.SetKeepAlivesEnabled(false)
	context.AfterFunc(ctx, func() { ln.Close() })
	go srv.Serve(ln)
}

// Called with op held. A stale browser tab or unrelated app link must not
// resolve or cancel a different login. Only the relay can issue a real lease.
func (a *Account) finishLogin(raw string) error {
	a.mu.Lock()
	a.checkExpiry()
	value, match := strings.CutPrefix(raw, a.returnURL)
	if a.phase != "authorizing" || a.returnURL == "" || !match {
		a.mu.Unlock()
		return unexpectedReturn
	}
	ctx, server, proof := a.ctx, a.server, a.proof
	a.mu.Unlock()

	var result loginReply
	var sent time.Time
	var err error
	switch value {
	case "error=enterprise":
		err = wrongEnterprise
	case "error=identity":
		err = errors.New(dinglogin.ProfileUnavailable)
	case "error=denied":
		err = authorizationDenied
	default:
		ticket, ok := strings.CutPrefix(value, "ticket=")
		if !ok || !isLoginToken(ticket) {
			return unexpectedReturn
		}
		sent = time.Now()
		result, err = authCall(ctx, server, "dingtalk/finish", proof, dinglogin.Finish{Ticket: ticket})
	}
	return a.acceptLogin(ctx, server, sent, result, err)
}

func (a *Account) finishAndroid(raw string) error {
	var in dinglogin.AndroidResult
	if json.Unmarshal([]byte(raw), &in) != nil || in.AuthCode == "" || len(in.AuthCode) > 2048 {
		return unexpectedReturn
	}
	a.mu.Lock()
	a.checkExpiry()
	if a.android == nil || a.android.State != in.State {
		a.mu.Unlock()
		return unexpectedReturn
	}
	ctx, server, proof := a.ctx, a.server, a.proof
	a.mu.Unlock()
	sent := time.Now()
	result, err := authCall(ctx, server, "dingtalk/android", proof, in)
	return a.acceptLogin(ctx, server, sent, result, err)
}

func (a *Account) acceptLogin(ctx context.Context, server string, sent time.Time, result loginReply, err error) error {
	var deadline time.Time
	if err == nil {
		if !isLoginToken(result.Token) {
			err = invalidResponse
		} else {
			deadline, err = result.deadline(sent)
		}
	}
	a.mu.Lock()
	if a.ctx != ctx || ctx.Err() != nil || errors.Is(err, loginExpired) {
		err = authorizationExpired
	}
	if err != nil {
		a.reset(err.Error())
		a.phase = "login"
		a.mu.Unlock()
		return err
	}
	a.enter(result.Token, deadline)
	a.mu.Unlock()
	if a.store != nil {
		a.store.WriteLogin(loginKey(server), result.Token)
	}
	return nil
}
