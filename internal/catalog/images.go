package catalog

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"html"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dlecorfec/progjpeg"

	"doramaw/internal/adrama"
)

// Images serves catalog artwork through the local asset server: posters and
// backdrops are cached on disk.
type Images struct {
	dir    string
	maxMB  func() int
	client *http.Client
	// direct — тот же клиент с проверкой IP при соединении (см. directClient);
	// nil, когда транспорт не позволяет её поставить.
	direct *http.Client
	mu     sync.Mutex
	lastGC time.Time
}

func NewImages(dir string, maxMB func() int, hc *http.Client) *Images {
	_ = os.MkdirAll(dir, 0o755)
	return &Images{dir: dir, maxMB: maxMB, client: hc, direct: directClient(hc)}
}

// directClient copies hc with a dialer that refuses local networks by the IP
// actually connected to. HostAllowed checks only the name, so a public name
// resolving to 127.0.0.1 (DNS rebinding, e.g. 127.0.0.1.nip.io) would pass it.
func directClient(hc *http.Client) *http.Client {
	base, ok := hc.Transport.(*http.Transport)
	if !ok {
		return nil
	}
	tr := base.Clone()
	dial := tr.DialContext
	if dial == nil {
		d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		dial = d.DialContext
	}
	tr.DialContext = adrama.GuardDial(dial)
	c := *hc
	c.Transport = tr
	return &c
}

// remoteClient picks the client for an artwork request. A request that goes
// through a configured proxy uses the shared client: the proxy does the
// resolving, and the dial-time check would only see the proxy's own address.
func (i *Images) remoteClient(req *http.Request) *http.Client {
	if i.direct == nil {
		return i.client
	}
	if tr, ok := i.client.Transport.(*http.Transport); ok && tr.Proxy != nil {
		if proxy, err := tr.Proxy(req); err == nil && proxy != nil {
			return i.client
		}
	}
	return i.direct
}

var imageSizes = map[string]bool{
	"w92": true, "w154": true, "w185": true, "w300": true, "w342": true,
	"w500": true, "w780": true, "w1280": true, "original": true,
}

// Serve writes an image for /img/{size}/{src}. It returns false when the request
// is invalid.
func (i *Images) Serve(w http.ResponseWriter, r *http.Request, size, src string) bool {
	if size == "" || src == "" {
		return false
	}
	if !imageSizes[size] {
		return false
	}
	if !strings.HasPrefix(src, "/") || strings.Contains(src, "..") {
		return false
	}
	i.serveTMDB(w, r, size, src)
	return true
}

func (i *Images) serveTMDB(w http.ResponseWriter, r *http.Request, size, src string) {
	ext := strings.ToLower(filepath.Ext(src))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".svg":
	default:
		ext = ".jpg"
	}
	sum := sha1.Sum([]byte(size + "|" + src))
	name := hex.EncodeToString(sum[:]) + ext
	path := filepath.Join(i.dir, name)

	// Кэшируются только миниатюры: полноразмерную картинку при просмотре
	// каждый раз тянем из сети, а не держим на диске.
	cacheable := size != "original"

	if cacheable {
		if f, err := os.Open(path); err == nil {
			defer f.Close()
			if info, err := f.Stat(); err == nil {
				w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
				http.ServeContent(w, r, name, info.ModTime(), f)
				return
			}
		}
	}

	url := "https://image.tmdb.org/t/p/" + size + src
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		writePlaceholder(w, "?")
		return
	}
	req.Header.Set("User-Agent", "DoramaW/0.1")
	resp, err := i.client.Do(req)
	if err != nil {
		writePlaceholder(w, "?")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writePlaceholder(w, "?")
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	if err != nil || len(body) == 0 {
		writePlaceholder(w, "?")
		return
	}
	if cacheable {
		body = asProgressive(body)
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, body, 0o644); err == nil {
			_ = os.Rename(tmp, path)
		}
	}
	w.Header().Set("Content-Type", http.DetectContentType(body))
	w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
	_, _ = w.Write(body)
	if cacheable {
		i.maybeGC()
	}
}

// ServeRemote caches an absolute artwork URL (the ADrama CDN) on disk and
// serves it. Only thumbnails go through it: the lightbox loads full-size
// originals directly from the CDN and never stores them locally.
func (i *Images) ServeRemote(w http.ResponseWriter, r *http.Request, size, rawURL string) bool {
	if size == "" || size == "original" || rawURL == "" || !imageSizes[size] {
		return false
	}
	if !adrama.HostAllowed(rawURL) {
		return false
	}
	// Удалённый URL уже указывает на конкретный размер, поэтому ключ кэша —
	// сам URL: один файл на миниатюру, сколько бы мест её ни запрашивало.
	sum := sha1.Sum([]byte(rawURL))
	path := filepath.Join(i.dir, hex.EncodeToString(sum[:])+".img")
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		if info, err := f.Stat(); err == nil && info.Size() > 0 {
			w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
			// У файла нет расширения — ServeContent сам определит тип по содержимому.
			http.ServeContent(w, r, "image", info.ModTime(), f)
			return true
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		writePlaceholder(w, "?")
		return true
	}
	req.Header.Set("User-Agent", "DoramaW/0.1")
	req.Header.Set("Accept", "image/avif,image/webp,image/*,*/*;q=0.8")
	resp, err := i.remoteClient(req).Do(req)
	if err != nil {
		writePlaceholder(w, "?")
		return true
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writePlaceholder(w, "?")
		return true
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	if err != nil || len(body) == 0 {
		writePlaceholder(w, "?")
		return true
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o644); err == nil {
		_ = os.Rename(tmp, path)
	}
	w.Header().Set("Content-Type", http.DetectContentType(body))
	w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
	_, _ = w.Write(body)
	i.maybeGC()
	return true
}

// maybeGC evicts the oldest artwork when the cache grows beyond its budget.
func (i *Images) maybeGC() {
	limitMB := i.maxMB()
	if limitMB <= 0 {
		limitMB = 512
	}
	limit := int64(limitMB) << 20
	i.mu.Lock()
	if time.Since(i.lastGC) < time.Minute {
		i.mu.Unlock()
		return
	}
	i.lastGC = time.Now()
	i.mu.Unlock()

	entries, err := os.ReadDir(i.dir)
	if err != nil {
		return
	}
	type fileInfo struct {
		path string
		size int64
		mod  time.Time
	}
	files := make([]fileInfo, 0, len(entries))
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		files = append(files, fileInfo{filepath.Join(i.dir, e.Name()), info.Size(), info.ModTime()})
	}
	if total <= limit {
		return
	}
	sort.Slice(files, func(a, b int) bool { return files[a].mod.Before(files[b].mod) })
	target := limit * 9 / 10
	for _, f := range files {
		if total <= target {
			break
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
		}
	}
}

func writePlaceholder(w http.ResponseWriter, letter string) {
	writePosterSVG(w, letter, "placeholder")
}

// asProgressive re-encodes baseline JPEG as progressive so the webview draws
// it blur-up while loading. Anything that is not a decodable JPEG is returned
// unchanged.
func asProgressive(body []byte) []byte {
	if http.DetectContentType(body) != "image/jpeg" {
		return body
	}
	img, err := jpeg.Decode(bytes.NewReader(body))
	if err != nil {
		return body
	}
	var out bytes.Buffer
	if err := progjpeg.Encode(&out, img, &progjpeg.Options{Quality: 90, Progressive: true}); err != nil {
		return body
	}
	if out.Len() == 0 || out.Len() > len(body)*4 {
		return body
	}
	return out.Bytes()
}

// writePosterSVG draws a deterministic poster: gradient, grain circles and a
// large initial. Used as an image fallback.
func writePosterSVG(w http.ResponseWriter, letter, seed string) {
	h := sha1.Sum([]byte(seed))
	hue := int(h[0]) * 360 / 255
	hue2 := (hue + 40 + int(h[1])%80) % 360
	letter = html.EscapeString(strings.ToUpper(letter))
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 500 750" width="500" height="750">
<defs>
<linearGradient id="g" x1="0" y1="0" x2="1" y2="1">
<stop offset="0" stop-color="hsl(%d 42%% 22%%)"/>
<stop offset="1" stop-color="hsl(%d 48%% 9%%)"/>
</linearGradient>
<radialGradient id="r" cx="0.8" cy="0.15" r="0.7">
<stop offset="0" stop-color="hsl(%d 70%% 55%%)" stop-opacity="0.35"/>
<stop offset="1" stop-color="hsl(%d 70%% 55%%)" stop-opacity="0"/>
</radialGradient>
</defs>
<rect width="500" height="750" fill="url(#g)"/>
<rect width="500" height="750" fill="url(#r)"/>
<circle cx="88" cy="640" r="150" fill="hsl(%d 60%% 50%%)" opacity="0.10"/>
<circle cx="430" cy="120" r="90" fill="hsl(%d 60%% 50%%)" opacity="0.12"/>
<text x="46" y="700" font-family="Segoe UI, Arial, sans-serif" font-size="300" font-weight="700"
 fill="hsl(%d 60%% 78%%)" opacity="0.16">%s</text>
<text x="46" y="96" font-family="Segoe UI, Arial, sans-serif" font-size="22" letter-spacing="6"
 fill="#ffffff" opacity="0.55">DORAMAW</text>
</svg>`, hue, hue2, hue, hue, hue, hue2, hue, letter)
	// Заглушку нельзя кэшировать: иначе разовый сбой загрузки (обрыв сети,
	// лимит CDN) прилипает в HTTP-кэше вебвью на недели и переживает рестарт.
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, svg)
}
