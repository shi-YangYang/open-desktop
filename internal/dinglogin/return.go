// Package dinglogin defines the native return routes. The public DingTalk
// redirect URI is always the relay's HTTPS callback, never a client-supplied URL.
package dinglogin

import "strconv"

const (
	MobileURL       = "app.opendesktop.mobile://dingtalk/return"
	LegacyMobileURL = "app.spark-sharkode.mobile://dingtalk/return"
)

type Start struct {
	Mobile      bool   `json:"mobile,omitempty"`
	Port        uint16 `json:"port,omitempty"`
	Android     bool   `json:"android,omitempty"`
	OpenDesktop bool   `json:"openDesktop,omitempty"`
}

func (s Start) Endpoint() string {
	switch {
	case s.Android || s.OpenDesktop && !s.Mobile:
		return ""
	case s.Mobile && s.Port == 0 && !s.OpenDesktop:
		return LegacyMobileURL
	case s.Mobile && s.Port == 0:
		return MobileURL
	case !s.Mobile && s.Port >= 1024:
		return "http://127.0.0.1:" + strconv.Itoa(int(s.Port)) + "/dingtalk/return"
	default:
		return ""
	}
}

type Finish struct {
	Ticket string `json:"ticket"`
}

// Android's SDK delivers the provider code to the calling app, not a web page.
type AndroidLogin struct {
	ClientID string `json:"clientId"`
	State    string `json:"state"`
}

type AndroidResult struct {
	State    string `json:"state"`
	AuthCode string `json:"authCode"`
}
