package webui

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path/filepath"
)

//go:embed assets/*
var embeddedAssets embed.FS

func assetHandler() http.Handler {
	sub, _ := fs.Sub(embeddedAssets, "assets")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := r.URL.Path
		if rel == "/" || rel == "" {
			rel = "index.html"
		} else if len(rel) > 8 && rel[:8] == "/assets/" {
			rel = rel[8:]
		} else {
			http.NotFound(w, r)
			return
		}
		data, err := fs.ReadFile(sub, rel)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		ct := mime.TypeByExtension(filepath.Ext(rel))
		if ct == "" {
			switch filepath.Ext(rel) {
			case ".html":
				ct = "text/html; charset=utf-8"
			case ".css":
				ct = "text/css; charset=utf-8"
			case ".js":
				ct = "application/javascript; charset=utf-8"
			default:
				ct = "application/octet-stream"
			}
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
}
