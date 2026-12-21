// Package paircode defines the user-facing credentials for a new invitation.
// Bound-device verification, login, server admission and media keys are separate.
package paircode

func digits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func Number(s string) bool   { return len(s) == 9 && s[0] != '0' && digits(s) }
func Password(s string) bool { return len(s) >= 4 && len(s) <= 8 && digits(s) }
