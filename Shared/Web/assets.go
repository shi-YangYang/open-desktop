// Package web exposes the same artwork to the relay and desktop clients.
package web

import _ "embed"

//go:embed open-desktop.svg
var Logo string

//go:embed coast.svg
var Coast string
