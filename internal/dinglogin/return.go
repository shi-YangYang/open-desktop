// Package dinglogin defines the two native return routes. The public DingTalk
// redirect URI is always the relay's HTTPS callback, never a client-supplied URL.
package dinglogin

import "strconv"

const MobileURL = "app.spark-sharkode.mobile://dingtalk/return"

type Start struct {
	Mobile bool   `json:"mobile,omitempty"`
	Port   uint16 `json:"port,omitempty"`
}

func (s Start) Endpoint() string {
	switch {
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
