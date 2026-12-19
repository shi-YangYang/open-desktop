// Package accesscode validates human-entered relay and admin access codes.
// It does not govern session tokens, pairing secrets or encryption keys.
package accesscode

import "strings"

const Requirement = "请输入 4～8 位可见 ASCII 字符或至少 32 字节的原有长密钥"

func Valid(value string) bool {
	if len(value) >= 32 {
		return strings.TrimSpace(value) == value
	}
	if len(value) < 4 || len(value) > 8 {
		return false
	}
	for _, c := range value {
		if c < '!' || c > '~' {
			return false
		}
	}
	return true
}
