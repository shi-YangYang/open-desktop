package main

import (
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"spark-sharkode/Session"
	"spark-sharkode/Update"
)

type updater struct {
	server    string
	offer     *update.Manifest
	transfer  *session.DownloadTask
	checking  bool // background metadata lookup must never block sharing
	busy      bool // exclusive package transfer / installation
	installed string
}

func updatePreference() string {
	base, e := os.UserConfigDir()
	if e != nil {
		return ""
	}
	return filepath.Join(base, "spark-sharkode", "update-server.txt")
}
func readUpdateServer() string {
	b, e := os.ReadFile(updatePreference())
	if e != nil {
		return ""
	}
	host, _ := update.Server(string(b))
	return host
}
func saveUpdateServer(host string) error {
	path := updatePreference()
	if path == "" {
		return errors.New("无法读取本机配置目录")
	}
	if host == "" {
		if e := os.Remove(path); e != nil && !os.IsNotExist(e) {
			return e
		}
		return nil
	}
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	return os.WriteFile(path, []byte(host), 0600)
}
func writeUpdate(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func (p *panel) saveAutoCheck(w http.ResponseWriter, r *http.Request) {
	var input struct{ Enabled *bool }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&input) != nil || input.Enabled == nil {
		writeUpdate(w, 400, object{"error": "请选择是否自动检查更新"})
		return
	}
	pref := ""
	if *input.Enabled {
		state := p.accountState("status", "")
		server, err := update.Server(state.Server)
		if state.Phase != "ready" || err != nil {
			writeUpdate(w, 401, object{"error": "请重新登录后再设置"})
			return
		}
		pref = server
	}
	if saveUpdateServer(pref) != nil {
		writeUpdate(w, 500, object{"error": "无法保存自动提醒设置"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (p *panel) checkUpdate(w http.ResponseWriter, r *http.Request) {
	// The panel has no independent update server. Always use the active
	// account's relay, even while the startup check is in the background.
	state := p.accountState("status", "")
	server, err := update.Server(state.Server)
	if state.Phase != "ready" || err != nil {
		writeUpdate(w, 401, object{"error": "请先登录"})
		return
	}
	p.mu.Lock()
	if p.update.busy || p.update.checking || p.update.installed != "" {
		p.mu.Unlock()
		writeUpdate(w, 409, object{"error": "已有更新任务进行中"})
		return
	}
	p.update.offer = nil
	p.update.checking = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.update.checking = false
		p.mu.Unlock()
	}()
	result, err := update.Check(r.Context(), server)
	if err != nil {
		writeUpdate(w, 400, object{"error": err.Error()})
		return
	}
	current := p.accountState("status", "")
	if r.Context().Err() != nil || current.Phase != "ready" || current.Server != server {
		writeUpdate(w, 409, object{"error": "登录状态已变更，请重新检查更新"})
		return
	}
	p.mu.Lock()
	p.update.server = server
	p.update.offer = result.Release
	p.mu.Unlock()
	writeUpdate(w, 200, result)
}
func (p *panel) finishUpdate() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.update.busy = false
	p.update.transfer = nil
	p.last = time.Now()
}

func (p *panel) cancelUpdate(w http.ResponseWriter, r *http.Request) {
	var input struct{ Signature string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&input) != nil || input.Signature == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	task, offer := p.update.transfer, p.update.offer
	p.mu.Unlock()
	if task == nil || offer == nil || input.Signature != offer.Signature || !task.Cancel() {
		writeUpdate(w, http.StatusConflict, object{"error": "当前没有可停止的下载，请等待操作结果。"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Keep a local backup of the running portable client. Nothing is executed on
// behalf of the server: the user explicitly chooses to replace and restart.
func replacePortable(exe, staged string) error {
	info, e := os.Lstat(exe)
	if e != nil || !info.Mode().IsRegular() || filepath.Dir(exe) != filepath.Dir(staged) {
		return errors.New("客户端路径无效")
	}
	backup := staged + ".previous"
	if _, err := os.Lstat(backup); !os.IsNotExist(err) {
		return errors.New("无法创建旧版本备份")
	}
	if e = os.Rename(exe, backup); e != nil {
		return errors.New("系统禁止替换运行中的客户端，请另存新版")
	}
	if e = os.Rename(staged, exe); e != nil {
		if os.Rename(backup, exe) != nil {
			return errors.New("无法还原旧版本，请将 " + backup + " 改回原程序名")
		}
		return errors.New("更新未完成，旧版本已恢复")
	}
	return nil
}
func validWindowsBinary(path string) bool {
	info, e := buildinfo.ReadFile(path)
	if e != nil || info.Path != "spark-sharkode/Windows" {
		return false
	}
	var arch, osName string
	for _, s := range info.Settings {
		if s.Key == "GOOS" {
			osName = s.Value
		}
		if s.Key == "GOARCH" {
			arch = s.Value
		}
	}
	return osName == "windows" && arch == "amd64"
}
func (p *panel) installUpdate(w http.ResponseWriter, r *http.Request) {
	var input struct{ Version, Signature, Action string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil || input.Action != "save" && input.Action != "install" {
		w.WriteHeader(400)
		return
	}
	p.mu.Lock()
	m, server := p.update.offer, p.update.server
	if m == nil || p.update.busy || p.update.checking || p.link != nil || p.opening || p.confirming || p.viewers != 0 || p.update.installed != "" || input.Version != m.Version || input.Signature != m.Signature {
		p.mu.Unlock()
		writeUpdate(w, 409, object{"error": "请先停止共享，并重新检查更新。"})
		return
	}
	p.update.busy = true
	p.mu.Unlock()
	defer p.finishUpdate()
	stillCurrent := func() bool {
		account := p.accountState("status", "")
		if account.Phase != "ready" || server != account.Server {
			writeUpdate(w, 409, object{"error": "登录状态已变更，请重新检查更新"})
			return false
		}
		return r.Context().Err() == nil
	}
	if !stillCurrent() {
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Minute))
	exe, e := os.Executable()
	if e != nil {
		w.WriteHeader(500)
		return
	}
	directory := filepath.Dir(exe)
	if input.Action == "save" {
		directory = os.TempDir()
	}
	task, e := p.account.NewDownload()
	if e != nil {
		writeUpdate(w, 409, object{"error": "登录状态已变更，请重新检查更新"})
		return
	}
	defer task.Cancel()
	if !stillCurrent() {
		return
	}
	stop := context.AfterFunc(r.Context(), func() { task.Cancel() })
	defer stop()
	manifest, e := json.Marshal(m)
	if e != nil {
		writeUpdate(w, 400, object{"error": "请重新检查更新"})
		return
	}
	p.mu.Lock()
	p.update.transfer = task
	p.mu.Unlock()
	path, e := task.Start(string(manifest), directory)
	if e != nil {
		writeUpdate(w, 400, object{"error": e.Error()})
		return
	}
	defer os.Remove(path)
	if !validWindowsBinary(path) {
		writeUpdate(w, 400, object{"error": "不是对应的 Windows 客户端"})
		return
	}
	if !stillCurrent() {
		return
	}
	if input.Action == "save" {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+m.Filename()+`"`)
		http.ServeFile(w, r, path)
		return
	}
	if e = replacePortable(exe, path); e != nil {
		writeUpdate(w, 409, object{"error": e.Error()})
		return
	}
	p.mu.Lock()
	p.update.installed = m.Version
	p.mu.Unlock()
	writeUpdate(w, 200, object{"installed": m.Version})
}
func (p *panel) updateConfig(w http.ResponseWriter, _ *http.Request) {
	state := p.accountState("status", "")
	pref := readUpdateServer()
	writeUpdate(w, 200, object{"current": update.Version, "automatic": pref != "" && (state.Fixed || state.Server == pref)})
}
