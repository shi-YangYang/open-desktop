// Package paircode defines the user-facing credentials for a new invitation.
// Bound-device verification, login, server admission and media keys are separate.
package paircode

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"time"
)

// Window belongs to the computer's displayed number and password, not a media session.
const Window = 24 * time.Hour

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

// Fresh returns an eight digit password distinct from the previous one.
func Fresh(previous string) (string, error) {
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(100000000))
		if err != nil {
			return "", err
		}
		if value := fmt.Sprintf("%08d", n); value != previous {
			return value, nil
		}
	}
}
