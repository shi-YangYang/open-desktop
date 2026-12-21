package desktop

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"spark-sharkode/Session"
	"spark-sharkode/Update"
)

type accountView struct {
	Fixed         bool   `json:"fixed"`
	Phase         string `json:"phase"`
	Server        string `json:"server"`
	Authenticated bool   `json:"authenticated"`
	Retrying      bool   `json:"retrying"`
	ExpiresAt     int64  `json:"expiresAt"`
	Error         string `json:"error"`
	URL           string `json:"url,omitempty"`
	DingTalkURL   string `json:"dingTalkURL,omitempty"`
	ViaDingTalk   bool   `json:"viaDingTalk,omitempty"`
}

func (p *panel) accountState(op, input string) accountView {
	var state accountView
	if json.Unmarshal([]byte(p.account.Action(op, input)), &state) != nil {
		return accountView{Phase: "server", Error: "无法获取登录状态"}
	}
	state.Fixed = session.BundledRelay() != ""
	if state.URL != "" {
		// Only the native account constructs either URL. Neither goes to JS.
		state.ViaDingTalk = state.DingTalkURL != "" && p.openDingTalk != nil && p.openDingTalk(state.DingTalkURL) == nil
		if !state.ViaDingTalk && (p.openBrowser == nil || p.openBrowser(state.URL) != nil) {
			state = p.accountState("cancel", "")
			state.Error = "无法打开钉钉或浏览器，请重新登录。"
		}
		state.URL, state.DingTalkURL = "", ""
	}
	return state
}

func serverPreference() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "spark-sharkode", "relay-server.txt")
}

func (p *panel) accountRoutes(mux *http.ServeMux, route string) {
	if p.account == nil {
		p.account = session.NewAccount()
	}
	mux.HandleFunc("GET "+route+"account", func(w http.ResponseWriter, r *http.Request) {
		state := p.accountState("status", "")
		if state.Phase == "server" && state.Server == "" {
			if raw, err := os.ReadFile(serverPreference()); err == nil {
				state.Server, _ = update.Server(string(raw))
			}
		}
		writeUpdate(w, 200, state)
	})
	mux.HandleFunc("POST "+route+"account", func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Op, Value string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		if input.Op == "logout" {
			p.stop()
		}
		state := p.accountState(input.Op, input.Value)
		if path := serverPreference(); !state.Fixed && path != "" {
			if input.Op == "logout" {
				_ = os.Remove(path)
			}
			if input.Op == "connect" && state.Error == "" && state.Server != "" {
				if os.MkdirAll(filepath.Dir(path), 0700) == nil {
					_ = os.WriteFile(path, []byte(state.Server), 0600)
				}
			}
		}
		writeUpdate(w, 200, state)
	})
}

func (p *panel) signedIn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p.accountState("status", "").Phase != "ready" {
			writeUpdate(w, 401, object{"error": "请先登录"})
			return
		}
		next(w, r)
	}
}
