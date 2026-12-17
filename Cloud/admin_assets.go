//go:build !sparkdev

package main

import (
	_ "embed"
	"io"
	"net/http"
)

var (
	//go:embed admin/index.html
	adminHTML adminAsset
	//go:embed admin/dist/app.js
	adminScript adminAsset
	//go:embed admin/dist/style.css
	adminStyle adminAsset
)

func (body adminAsset) write(w http.ResponseWriter) {
	io.WriteString(w, string(body))
}
