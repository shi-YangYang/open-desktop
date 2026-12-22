// Package dinglogin defines the native return routes. The public DingTalk
// redirect URI is always the relay's HTTPS callback, never a client-supplied URL.
package dinglogin

import "strconv"

const (
	MaxDevices         = 5
	DeviceLimit        = "该账号已登录 5 台设备，请先在一台设备上退出登录。"
	ProfileUnavailable = "无法获取钉钉账号信息，请稍后重试或联系管理员检查通讯录个人信息读权限。"

	MobileURL       = "app.opendesktop.mobile://dingtalk/return"
	LegacyMobileURL = "app.spark-sharkode.mobile://dingtalk/return"
)

type Start struct {
	Device      string `json:"device,omitempty"`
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
