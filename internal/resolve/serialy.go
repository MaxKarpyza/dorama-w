package resolve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Источники serialy-novinki.vip: плеер CDNVideoHub (JSON со ссылкой на HLS),
// плеер Alloha (каталог /bnsi/movies под заголовком Borth) и прямые ссылки
// на манифесты или файлы.

const serialyReferer = "https://serialy-novinki.vip/"
const serialyOrigin = "https://serialy-novinki.vip"

var (
	// cvhInterval — минимальный интервал между запросами к API CDNVideoHub:
	// сервер отвечает 429 после ~30 запросов подряд с одного IP.
	cvhInterval = 2500 * time.Millisecond
	// cvhCooldown — пауза после 429 перед повтором.
	cvhCooldown = 30 * time.Second
	// cvhAttempts — сколько раз пытаться при 429.
	cvhAttempts = 4
)

var (
	cvhMu   sync.Mutex
	cvhNext time.Time
)

// cvhWait ждёт, пока можно отправить следующий запрос к CDNVideoHub.
func cvhWait(ctx context.Context) error {
	for {
		cvhMu.Lock()
		wait := time.Until(cvhNext)
		if wait <= 0 {
			cvhNext = time.Now().Add(cvhInterval)
			cvhMu.Unlock()
			return nil
		}
		cvhMu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// cvhBlock откладывает следующие запросы после ответа 429.
func cvhBlock(d time.Duration) {
	cvhMu.Lock()
	if t := time.Now().Add(d); t.After(cvhNext) {
		cvhNext = t
	}
	cvhMu.Unlock()
}

var allohaHosts = []string{
	"stloadi.live", "allohalive.com", "allohastream.com", "thealloha.club",
	"alloeclub.com", "newplayjj.com", "playjjnow.online", "allarknow.online",
	"pljjalgo.online", "stravers.live",
}

// IsCdnVideoHub сообщает, что ссылка ведёт на API плеера CDNVideoHub.
func IsCdnVideoHub(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	return strings.ToLower(u.Hostname()) == "plapi.cdnvideohub.com"
}

// IsAlloha сообщает, что ссылка ведёт на плеер Alloha: хост или его поддомен.
func IsAlloha(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range allohaHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// IsDirectMedia сообщает, что ссылка ведёт напрямую на манифест или файл.
func IsDirectMedia(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	path := strings.ToLower(u.Path)
	return strings.HasSuffix(path, ".m3u8") || strings.HasSuffix(path, ".mpd") ||
		strings.HasSuffix(path, ".mp4") || strings.HasSuffix(path, ".m4v")
}

// resolveCdnVideoHub забирает JSON плеера CDNVideoHub: адрес потока лежит в
// sources.hlsUrl, запасной вариант — hlsUrl верхнего уровня.
func (r *Resolver) resolveCdnVideoHub(ctx context.Context, req Request, proxy string) ([]Media, error) {
	if err := r.checkTarget(req.URL); err != nil {
		return nil, err
	}
	ua := r.ua
	if ua == "" {
		ua = defaultUA
	}
	var resp *http.Response
	for attempt := 0; attempt < cvhAttempts; attempt++ {
		if err := cvhWait(ctx); err != nil {
			return nil, err
		}
		pageReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
		if err != nil {
			return nil, err
		}
		pageReq.Header.Set("User-Agent", ua)
		pageReq.Header.Set("Referer", serialyReferer)
		pageReq.Header.Set("Origin", serialyOrigin)
		resp, err = r.clientFor(proxy).Do(pageReq)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusTooManyRequests {
			break
		}
		resp.Body.Close()
		cvhBlock(cvhCooldown)
	}
	if resp == nil {
		return nil, ErrNoSources
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("resolver: CDNVideoHub перегружен (HTTP 429)")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("resolver: cdnvideohub HTTP %d", resp.StatusCode)
	}
	var data struct {
		Sources struct {
			HLSURL string `json:"hlsUrl"`
		} `json:"sources"`
		HLSURL string `json:"hlsUrl"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}
	hls := data.Sources.HLSURL
	if hls == "" {
		hls = data.HLSURL
	}
	if hls == "" {
		return nil, ErrNoSources
	}
	headers := map[string]string{
		"User-Agent": ua,
		"Referer":    serialyReferer,
	}
	return []Media{{URL: hls, Kind: "hls", Headers: headers, Proxy: proxy}}, nil
}

// resolveDirect отдаёт прямую ссылку на манифест или файл как есть, тип
// определяется расширением пути.
func (r *Resolver) resolveDirect(ctx context.Context, req Request, proxy string) ([]Media, error) {
	if err := r.checkTarget(req.URL); err != nil {
		return nil, err
	}
	ua := r.ua
	if ua == "" {
		ua = defaultUA
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	path := strings.ToLower(u.Path)
	kind := "file"
	switch {
	case strings.HasSuffix(path, ".m3u8"):
		kind = "hls"
	case strings.HasSuffix(path, ".mpd"):
		kind = "dash"
	}
	headers := map[string]string{"User-Agent": ua}
	if req.Referer != "" {
		headers["Referer"] = req.Referer
	}
	return []Media{{URL: req.URL, Kind: kind, Headers: headers, Proxy: proxy}}, nil
}

var (
	allohaSeedRe  = regexp.MustCompile(`name=["']viewporti["']\s+content=["']([^"']+)["']`)
	allohaSeedRe2 = regexp.MustCompile(`content=["']([^"']+)["']\s+name=["']viewporti["']`)
)

// allohaSeed достаёт сид из meta-тега страницы плеера в любом порядке атрибутов.
func allohaSeed(page string) string {
	if m := allohaSeedRe.FindStringSubmatch(page); m != nil {
		return strings.TrimSpace(m[1])
	}
	if m := allohaSeedRe2.FindStringSubmatch(page); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// resolveAlloha разрешает плеер Alloha: страница плеера даёт сид, каталог
// потоков запросывается в /bnsi/movies/{id} с заголовком Borth.
func (r *Resolver) resolveAlloha(ctx context.Context, req Request, proxy string) ([]Media, error) {
	if err := r.checkTarget(req.URL); err != nil {
		return nil, err
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	ua := r.ua
	if ua == "" {
		ua = defaultUA
	}

	pageReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return nil, err
	}
	pageReq.Header.Set("User-Agent", ua)
	pageReq.Header.Set("Referer", serialyReferer)
	pageResp, err := r.clientFor(proxy).Do(pageReq)
	if err != nil {
		return nil, err
	}
	defer pageResp.Body.Close()
	pageBody, err := io.ReadAll(io.LimitReader(pageResp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if pageResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("resolver: alloha page HTTP %d", pageResp.StatusCode)
	}
	seed := allohaSeed(string(pageBody))

	fileID := req.EpisodeID
	if fileID <= 0 {
		return nil, ErrNoSources
	}
	origin := u.Scheme + "://" + u.Host

	form := url.Values{}
	form.Set("token", u.Query().Get("token"))
	form.Set("av1", "true")
	form.Set("autoplay", "0")
	form.Set("audio", "")
	form.Set("subtitle", "")

	postReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		origin+"/bnsi/movies/"+strconv.Itoa(fileID), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	postReq.Header.Set("User-Agent", ua)
	postReq.Header.Set("Referer", req.URL)
	postReq.Header.Set("Origin", origin)
	postReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	if seed != "" {
		postReq.Header.Set("Borth", borthHeader(seed))
	}
	postResp, err := r.clientFor(proxy).Do(postReq)
	if err != nil {
		return nil, err
	}
	defer postResp.Body.Close()
	postBody, err := io.ReadAll(io.LimitReader(postResp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if postResp.StatusCode < 200 || postResp.StatusCode > 299 {
		return nil, fmt.Errorf("resolver: alloha HTTP %d", postResp.StatusCode)
	}

	var data struct {
		HLSSource []struct {
			Quality map[string]any `json:"quality"`
		} `json:"hlsSource"`
	}
	if err := json.Unmarshal(postBody, &data); err != nil {
		return nil, err
	}
	if len(data.HLSSource) == 0 {
		return nil, ErrNoSources
	}
	quality := data.HLSSource[0].Quality
	streamURL, key := allohaPickQuality(quality)
	if streamURL == "" {
		return nil, ErrNoSources
	}
	q, _ := strconv.Atoi(key)
	headers := map[string]string{"User-Agent": ua, "Referer": req.URL, "Origin": origin}
	return []Media{{URL: streamURL, Quality: q, Kind: "hls", Headers: headers, Proxy: proxy}}, nil
}

// allohaPickQuality выбирает поток из quality: сначала ключи по убыванию
// разрешения, иначе первое непустое значение (ключи отсортированы, чтобы
// выбор был детерминированным). Значение вида «url or alt» обрезается по
// « or » с взятием левой части.
func allohaPickQuality(quality map[string]any) (streamURL, key string) {
	pick := func(k string) string {
		v, ok := quality[k].(string)
		if !ok {
			return ""
		}
		left, _, _ := strings.Cut(strings.TrimSpace(v), " or ")
		return strings.TrimSpace(left)
	}
	for _, k := range []string{"1080", "720", "480", "360", "240"} {
		if v := pick(k); v != "" {
			return v, k
		}
	}
	keys := make([]string, 0, len(quality))
	for k := range quality {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := pick(k); v != "" {
			return v, k
		}
	}
	return "", ""
}

// Borth — защитный заголовок плеера Alloha: hex(sha256(payload)) + "|" +
// payload. Сид проходит три преобразования: раскладку по бакетам длины
// бит индекса, раскладку по числу нулевых бит индекса и кольцевую тасовку.
func borthHeader(seed string) string {
	payload := borthRingShuffle(borthTrailingZeroBuckets(borthBitLengthBuckets([]byte(seed))))
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]) + "|" + string(payload)
}

// borthBitsFor возвращает минимальное b, при котором 1<<b >= n.
func borthBitsFor(n int) int {
	b := 0
	for (1 << b) < n {
		b++
	}
	return b
}

// borthBitLengthBuckets режет данные на отрезки по длинам бит индекса
// (индекс 0 — бакет 0), отрезки берутся в порядке убывания бакетов и
// собираются обратно по позициям.
func borthBitLengthBuckets(data []byte) []byte {
	n := len(data)
	if n == 0 {
		return data
	}
	bits := borthBitsFor(n)
	key := func(i int) int {
		if i == 0 {
			return 0
		}
		k := 1
		for i > 1 {
			i >>= 1
			k++
		}
		return k
	}
	counts := make([]int, bits+1)
	for i := 0; i < n; i++ {
		counts[key(i)]++
	}
	groups := make([][]byte, bits+1)
	pos := 0
	for b := bits; b >= 0; b-- {
		groups[b] = data[pos : pos+counts[b]]
		pos += counts[b]
	}
	taken := make([]int, bits+1)
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		k := key(i)
		out[i] = groups[k][taken[k]]
		taken[k]++
	}
	return out
}

// borthTrailingZeroBuckets режет данные на отрезки по числу нулевых бит
// младших разрядов индекса (индекс 0 — бакет «bits»), отрезки берутся в
// порядке возрастания бакетов и собираются обратно по позициям.
func borthTrailingZeroBuckets(data []byte) []byte {
	n := len(data)
	if n == 0 {
		return data
	}
	bits := borthBitsFor(n)
	key := func(i int) int {
		if i == 0 {
			return bits
		}
		k := 0
		for i&1 == 0 {
			i >>= 1
			k++
		}
		return k
	}
	counts := make([]int, bits+1)
	for i := 0; i < n; i++ {
		counts[key(i)]++
	}
	groups := make([][]byte, bits+1)
	pos := 0
	for b := 0; b <= bits; b++ {
		groups[b] = data[pos : pos+counts[b]]
		pos += counts[b]
	}
	taken := make([]int, bits+1)
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		k := key(i)
		out[i] = groups[k][taken[k]]
		taken[k]++
	}
	return out
}

// borthRingShuffle раскладывает данные по позициям кольца: указатель шагает
// на 2 по модулю наименьшего простого больше n, пропуская позиции >= n и
// занятые.
func borthRingShuffle(data []byte) []byte {
	n := len(data)
	if n <= 1 {
		return data
	}
	prime := n + 1
	for !borthIsPrime(prime) {
		prime++
	}
	visited := make([]bool, n)
	order := make([]int, 0, n)
	idx := 0
	for len(order) < n {
		idx = (idx + 2) % prime
		if idx < n && !visited[idx] {
			order = append(order, idx)
			visited[idx] = true
		}
	}
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[order[i]] = data[i]
	}
	return out
}

func borthIsPrime(n int) bool {
	if n < 2 {
		return false
	}
	if n%2 == 0 {
		return n == 2
	}
	for w := 3; w*w <= n; w += 2 {
		if n%w == 0 {
			return false
		}
	}
	return true
}
