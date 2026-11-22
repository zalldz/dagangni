// Package web menyajikan hasil build frontend (SvelteKit) yang dibundel ke dalam binary.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Handler: file statis bila ada; selain itu index.html (SPA, rute ditangani di HP).
func Handler() http.Handler {
	root, _ := fs.Sub(dist, "dist")
	files := http.FileServer(http.FS(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if strings.HasPrefix(p, "_app/immutable/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // nama file berisi hash
		} else {
			w.Header().Set("Cache-Control", "no-cache") // index, service worker, manifest: selalu cek versi baru
		}
		if p == "" || p == "index.html" {
			serveIndex(w, r, root)
			return
		}
		if f, err := root.Open(p); err == nil {
			f.Close()
			files.ServeHTTP(w, r)
			return
		}
		if path.Ext(p) != "" { // file yang memang tidak ada (mis. aset lama): 404, jangan kirim HTML
			http.NotFound(w, r)
			return
		}
		serveIndex(w, r, root)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request, root fs.FS) {
	b, err := fs.ReadFile(root, "index.html")
	if err != nil {
		http.Error(w, "Frontend belum di-build: jalankan npm run build di folder frontend", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}
