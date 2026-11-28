package app

import (
	"context"
	"embed"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// AssetHandler serves catalog artwork, local media (with Range support) and
// generated thumbnails, falling back to the embedded frontend.
func (a *App) AssetHandler(assets embed.FS) http.Handler {
	frontend := application.AssetFileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case strings.HasPrefix(p, "/img/"):
			rest := strings.TrimPrefix(p, "/img/")
			slash := strings.IndexByte(rest, '/')
			if slash <= 0 {
				http.NotFound(w, r)
				return
			}
			size, src := rest[:slash], rest[slash+1:]
			if src == "" {
				http.NotFound(w, r)
				return
			}
			if !strings.HasPrefix(src, "demo:") {
				src = "/" + src
			}
			if !a.Catalog.Images().Serve(w, r, size, src) {
				http.NotFound(w, r)
			}
		case strings.HasPrefix(p, "/media/"):
			a.serveMedia(w, r)
		case strings.HasPrefix(p, "/thumb/"):
			a.serveThumb(w, r)
		default:
			frontend.ServeHTTP(w, r)
		}
	})
}

func (a *App) serveMedia(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/media/"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := a.Store.LocalFile(id)
	if err != nil || f == nil {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(f.Path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if ct := mime.TypeByExtension(filepath.Ext(f.Path)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filepath.Base(f.Path), info.ModTime(), file)
}

func (a *App) serveThumb(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/thumb/"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	dst := filepath.Join(a.CacheDir, "thumbs", fmt.Sprintf("%d.jpg", id))
	if info, statErr := os.Stat(dst); statErr == nil && info.Size() > 0 {
		serveImageFile(w, r, dst)
		return
	}
	f, err := a.Store.LocalFile(id)
	if err != nil || f == nil {
		http.NotFound(w, r)
		return
	}
	if a.Tools == nil || !a.Tools.Available() {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := a.Tools.Thumbnail(ctx, f.Path, dst); err != nil {
		http.NotFound(w, r)
		return
	}
	serveImageFile(w, r, dst)
}

func serveImageFile(w http.ResponseWriter, r *http.Request, path string) {
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), f)
}
