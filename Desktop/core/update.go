package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"spark-sharkode/Session"
	"spark-sharkode/Update"
)

type updater struct {
	server     string
	offer      *update.Manifest
	transfer   *session.DownloadTask
	attempt    uint64 // distinct even for retries of the same signed release
	checking   bool   // background metadata lookup must never block sharing
	busy       bool   // exclusive package transfer / installation
	stopping   bool
	installing bool
	installed  string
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
	p.update.stopping = false
	p.update.installing = false
	p.update.transfer = nil
}

func (p *panel) cancelUpdate(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Signature string
		Attempt   uint64
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&input) != nil || input.Signature == "" || input.Attempt == 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	task, offer := p.update.transfer, p.update.offer
	stopped := task != nil && offer != nil && input.Attempt == p.update.attempt &&
		input.Signature == offer.Signature && task.Cancel()
	if stopped {
		p.update.stopping = true
	}
	p.mu.Unlock()
	if !stopped {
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
func (p *panel) installUpdate(w http.ResponseWriter, r *http.Request) {
	var input struct{ Version, Signature, Action string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil || input.Action != "save" && input.Action != "install" {
		w.WriteHeader(400)
		return
	}
	p.mu.Lock()
	m, server := p.update.offer, p.update.server
	if p.busy() || p.update.checking || m == nil || input.Version != m.Version || input.Signature != m.Signature {
		p.mu.Unlock()
		writeUpdate(w, 409, object{"error": "请先断开远程连接或停止共享，再重新检查更新。"})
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
	exe, e := os.Executable()
	if e != nil {
		w.WriteHeader(500)
		return
	}
	directory := filepath.Dir(exe)
	if input.Action == "save" {
		directory = p.downloads
		if !filepath.IsAbs(directory) || os.MkdirAll(directory, 0700) != nil {
			writeUpdate(w, 500, object{"error": "下载目录不可用，请检查目录和写入权限。"})
			return
		}
	} else if runtime.GOOS != "windows" {
		// Never write the disk image inside a signed bundle or a system directory.
		directory, e = os.MkdirTemp("", "open-desktop-update-*")
		if e != nil {
			writeUpdate(w, 500, object{"error": "无法创建更新目录，请检查磁盘空间和权限。"})
			return
		}
		defer os.RemoveAll(directory)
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
	p.update.attempt++
	p.update.transfer = task
	p.mu.Unlock()
	path, e := task.Start(string(manifest), directory)
	if e != nil {
		p.mu.Lock()
		stopped := p.update.stopping
		if task.Withdrawn() {
			p.update.offer = nil
		}
		p.mu.Unlock()
		if stopped {
			// No package was saved or handed to an installer.
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if task.Withdrawn() {
			writeUpdate(w, http.StatusGone, object{"error": e.Error()})
			return
		}
		writeUpdate(w, 400, object{"error": e.Error()})
		return
	}
	// Transfer.Run has already verified signature, target, version, size
	// and hash. Never marshal a large executable into a WebView response.
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(path)
		}
	}()
	valid := false
	switch runtime.GOOS {
	case "linux":
		valid = update.ValidDeb(path, m.Target, m.Version)
	case "darwin":
		valid = update.ValidDiskImage(path)
	case "windows":
		valid = update.ValidWindows(path)
	}
	if !valid || m.Target != update.Target() {
		writeUpdate(w, 400, object{"error": "安装包与当前客户端不匹配。"})
		return
	}
	if !stillCurrent() {
		return
	}
	if input.Action == "save" {
		keep = true
		writeUpdate(w, 200, object{"saved": filepath.Base(path)})
		return
	}
	// Cancellation ends at the hand-off. Do not interrupt a system package
	// transaction or promise a cancellation after it has already committed.
	p.mu.Lock()
	p.update.installing = true
	p.mu.Unlock()
	if e = installClient(exe, path, *m); e != nil {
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
