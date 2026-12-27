//go:build !android && !ios

package session

import "context"

// NewDesktopAccount ties relay requests to the native engine. Shutdown
// cancels them before it waits for in-flight UI calls to leave the bridge.
func NewDesktopAccount(ctx context.Context) *Account {
	a := NewAccount()
	a.lifetime = ctx
	return a
}
