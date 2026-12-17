//go:build sparkdev

package main

import (
	"net/http"
	"os"
)

// Only the three routes registered by the console can read development files.
// The launcher sets the working directory to the repository root.
const (
	adminHTML   adminAsset = "Cloud/admin/index.html"
	adminScript adminAsset = "build/dev/web/app.js"
	adminStyle  adminAsset = "build/dev/web/style.css"
)

func (path adminAsset) write(w http.ResponseWriter) {
	body, err := os.ReadFile(string(path))
	if err != nil {
		http.Error(w, "开发资源不可用", http.StatusInternalServerError)
		return
	}
	w.Write(body)
}
