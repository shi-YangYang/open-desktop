package main

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"time"
)

// Device codes are scoped to a single binding and its current host login.
// Like approvals they live only in memory, outside the saved device record.
type deviceCode struct {
	digest, host [32]byte
	until        time.Time
	left         int
}

func (e *deviceEntry) hostLocked(now time.Time) bool {
	return e.arm.locked && now.Before(e.arm.until) && e.rights().Allows("unattended")
}

func (e *deviceEntry) canReturn(now time.Time) bool {
	return e.arm.present && !e.arm.locked && now.Before(e.arm.until) && e.rights().Allows("unattended")
}

func numericPassword() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%08d", n), nil
}

// Only an authenticated host can issue a code. The directory never returns it to the viewer.
func (e *deviceEntry) issueCode(host [32]byte, now time.Time) (int, any) {
	code, err := numericPassword()
	if err != nil {
		return 500, nil
	}
	// A delayed presence poll cannot bring back an older window once a new code is issued.
	e.arm = unattended{}
	e.code = deviceCode{digest: digest(code), host: host, until: now.Add(5 * time.Minute), left: 3}
	return 200, map[string]string{"code": code}
}

func (c *deviceCode) consume(code string, now time.Time) ([32]byte, bool) {
	if c.left <= 0 || !now.Before(c.until) {
		return [32]byte{}, false
	}
	c.left--
	if !matches(c.digest, code) {
		return [32]byte{}, false
	}
	login := c.host
	*c = deviceCode{}
	return login, true
}
