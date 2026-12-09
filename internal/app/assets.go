package app

import (
	"context"
	"embed"
	"encoding/base64"
	"fmt"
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
			if !a.Catalog.Images().Serve(w, r, size, "/"+src) {
				http.NotFound(w, r)
			}
		case strings.HasPrefix(p, "/rimg/"):
			// Миниатюры со сторонних CDN (ADrama): /rimg/{size}/{base64url(url)}.
			// Адрес едет в пути, а не в query: Android-мост ассетов
			// (WebViewAssetLoader) отбрасывает query-строку. Старый вид
			// /rimg/{size}?u={url} всё ещё принимается.
			size, raw := rimgTarget(p, r.URL.Query().Get("u"))
			if !a.Catalog.Images().ServeRemote(w, r, size, raw) {
				http.NotFound(w, r)
			}
		case strings.HasPrefix(p, "/thumb/"):
			a.serveThumb(w, r)
		default:
			frontend.ServeHTTP(w, r)
		}
	})
}

// rimgTarget достаёт из маршрута /rimg размер и адрес картинки: основной вид —
// /rimg/{size}/{base64url(url)}, старый вид — /rimg/{size}?u={url} (query).
func rimgTarget(route, query string) (string, string) {
	size, encoded, ok := strings.Cut(strings.TrimPrefix(route, "/rimg/"), "/")
	if !ok {
		return size, query
	}
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return size, ""
	}
	return size, string(decoded)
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
		// Параллельный запрос того же id мог успеть положить миниатюру первым.
		if info, statErr := os.Stat(dst); statErr != nil || info.Size() == 0 {
			http.NotFound(w, r)
			return
		}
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
