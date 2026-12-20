package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"strings"

	"spark-sharkode/Shared/Web"
	"spark-sharkode/Update"
)

//go:embed download/index.html
var downloadHTML string

//go:embed download/style.css
var downloadCSS string

var downloadPage = template.Must(template.New("download").Parse(downloadHTML))

func (g *gateway) downloadRoutes(mux *http.ServeMux) {
	mux.Handle("GET /{$}", http.RedirectHandler("/download", http.StatusFound))
	mux.Handle("GET /download/{$}", http.RedirectHandler("/download", http.StatusPermanentRedirect))
	mux.HandleFunc("GET /download", g.serveDownload)
	for _, asset := range []struct{ path, mime, body string }{
		{"/open-desktop.svg", "image/svg+xml", web.Logo},
		{"/download/coast.svg", "image/svg+xml", web.Coast},
		{"/download/style.css", "text/css", downloadCSS},
	} {
		mux.HandleFunc("GET "+asset.path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", asset.mime+"; charset=utf-8")
			io.WriteString(w, asset.body)
		})
	}
}

type downloadLink struct {
	Name, Platform, Icon string
	Version, Detail, URL string
}

// Only list live releases. Reuse the existing checksum-bound file endpoint,
// so withdrawing a release also invalidates links from an already open page.
func (g *gateway) serveDownload(w http.ResponseWriter, _ *http.Request) {
	live := make(map[string]update.Manifest)
	if g.admin != nil {
		for _, item := range g.admin.releases.list() {
			if item.Live {
				live[item.Manifest.Target] = item.Manifest
			}
		}
	}
	var links []downloadLink
	for _, p := range []struct{ target, name, platform, icon string }{
		{"windows-amd64", "Windows", "x64", "windows"},
		{"darwin-arm64", "macOS", "Apple 芯片", "mac"},
		{"linux-amd64", "Ubuntu", "x64", "linux"},
		{"android-arm64", "Android", "ARM64", "android"},
		{"ios", "iOS", "iPhone / iPad", "ios"},
	} {
		m, ok := live[p.target]
		if !ok {
			continue
		}
		link := downloadLink{Name: p.name, Platform: p.platform, Icon: p.icon, Version: m.Version}
		if p.target == "ios" {
			link.URL, link.Detail = m.Store, "App Store"
			if strings.HasPrefix(m.Store, "https://testflight.apple.com/") {
				link.Detail = "TestFlight"
			}
		} else {
			link.URL = "/v1/releases/" + m.Target + "/" + m.SHA256
			ext := strings.ToUpper(strings.TrimPrefix(update.Extension(m.Target), "."))
			link.Detail = fmt.Sprintf("%s · %.1f MB", ext, float64(m.Size)/1e6)
		}
		links = append(links, link)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	_ = downloadPage.Execute(w, links)
}
