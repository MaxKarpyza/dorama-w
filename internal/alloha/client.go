// Package alloha получает прямые ссылки на поток из JS-плеера Alloha
// (stravers.live и зеркала) без браузера: подпись Borth, API /bnsi, WebSocket.
package alloha

import (
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// UserAgent подставляется во все запросы к плееру и CDN, если сессия не задала
// свой.
const UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36"

var (
	uaRand = rand.New(rand.NewSource(time.Now().UnixNano()))
	uaMu   sync.Mutex
	uaUsed = map[string]bool{}
)

// RandomUserAgent выдаёт правдоподобный UA браузера. Alloha ограничивает
// квоту на пару (IP, UA): 20% плейлиста на клиента, поэтому каждая сессия
// получает новый UA — официальное приложение тоже генерирует его случайно.
// Уже выданные UA не повторяются, пока пул не исчерпан: повтор попал бы на
// «сожжённый» адрес и сервер не выдал бы токен.
func RandomUserAgent() string {
	uaMu.Lock()
	defer uaMu.Unlock()
	platforms := []string{
		"Windows NT 10.0; Win64; x64",
		"Windows NT 10.0; WOW64",
		"Macintosh; Intel Mac OS X 10_15_7",
		"Macintosh; Intel Mac OS X 13_6_1",
		"X11; Linux x86_64",
	}
	for attempt := 0; attempt < 12; attempt++ {
		ua := fmt.Sprintf("Mozilla/5.0 (%s) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%d.0.0.0 Safari/537.36",
			platforms[uaRand.Intn(len(platforms))], 100+uaRand.Intn(59))
		if !uaUsed[ua] {
			uaUsed[ua] = true
			return ua
		}
	}
	// Пул исчерпан (много сессий за запуск) — допускаем повтор.
	ua := fmt.Sprintf("Mozilla/5.0 (%s) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%d.0.0.0 Safari/537.36",
		platforms[uaRand.Intn(len(platforms))], 100+uaRand.Intn(59))
	uaUsed[ua] = true
	return ua
}

// borthHash — первая часть подписи Borth: постоянна для этого плеера.
const borthHash = "aea58f8fc8605903cb44ae60c3516b45476461fb29790468104b026822a7dd53"

var (
	refTokenRe = regexp.MustCompile(`refToken:\s*'([^']+)'`)
	lidRe      = regexp.MustCompile(`loadId:\s*'([^']+)'`)
	tokenRe    = regexp.MustCompile(`token:\s*'([0-9a-f]+)'`)
	movieType  = regexp.MustCompile(`const\s+movie\s*=\s*\{[^}]*type:\s*'([^']+)'`)
)

// ErrNoEpisode возвращается, когда в плеере нет нужной серии.
var ErrNoEpisode = errors.New("alloha: серия не найдена")

// Stream — ссылка на поток и заголовки, которые обновляет WebSocket.
type Stream struct {
	URL string

	mu      sync.Mutex
	headers map[string]string
	stop    func()
}

// Headers отдаёт текущие заголовки запросов к CDN.
func (s *Stream) Headers() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.headers))
	for k, v := range s.headers {
		out[k] = v
	}
	return out
}

func (s *Stream) setEdge(edge string) {
	s.mu.Lock()
	s.headers["Accepts-Controls"] = edge
	s.mu.Unlock()
}

// Close останавливает обновление токена.
func (s *Stream) Close() {
	if s.stop != nil {
		s.stop()
	}
}

// Client разбирает страницу плеера, подписывает запросы и держит WebSocket.
type Client struct {
	HTTP *http.Client
}

// New создаёт клиент.
func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 30 * time.Second}}
}

type page struct {
	html  string
	host  string
	token string
	ref   string
	load  string
	seed  string
	files map[int]map[int]int
}

// Resolve открывает страницу плеера, получает подписанный список файлов,
// запрашивает поток и берёт с WebSocket токен CDN (edge_hash). Сокет остаётся
// открытым и обновляет Accepts-Controls до Stream.Close.
func (c *Client) Resolve(ctx context.Context, playerURL, referer string, season, episode, maxHeight int) (*Stream, error) {
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		stream, err := c.resolveOnce(ctx, playerURL, referer, season, episode, maxHeight)
		if err == nil {
			return stream, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func (c *Client) resolveOnce(ctx context.Context, playerURL, referer string, season, episode, maxHeight int) (*Stream, error) {
	ua := RandomUserAgent()
	p, err := c.page(ctx, ua, playerURL, referer)
	if err != nil {
		return nil, err
	}
	fileID, ok := p.fileID(season, episode)
	if !ok {
		return nil, ErrNoEpisode
	}

	doc, err := c.video(ctx, ua, p, playerURL, fileID)
	if err != nil {
		return nil, err
	}
	candidates := doc.candidates(maxHeight)
	if len(candidates) == 0 {
		return nil, errors.New("alloha: нет источников видео")
	}

	origin := "https://" + p.host
	stream := &Stream{headers: map[string]string{
		"User-Agent":       ua,
		"Referer":          playerURL,
		"Origin":           origin,
		"Accepts-Controls": borthHash,
	}}
	if doc.PNK == "" || doc.PNR == "" {
		return nil, errors.New("alloha: API не вернул токен CDN")
	}
	stream.headers["Authorizations"] = "Bearer " + doc.PNK
	edge, err := c.edgeHash(ctx, ua, doc.PNR, doc.PNK, origin, strconv.Itoa(pickHeight(doc.HLSSource[0].Quality, maxHeight)), doc.HLSSource[0].AudioID, stream)
	if err != nil || edge == "" {
		stream.Close()
		return nil, errors.New("alloha: websocket без токена")
	}
	stream.setEdge(edge)
	// Берём первое зеркало: каждая лишняя проверка тратит квоту сессии.
	stream.URL = candidates[0]
	return stream, nil
}

// pickHeight выбирает качество не выше maxHeight; плеер объявляет его в сокете,
// и CDN принимает edge_hash только для объявленного профиля.
func pickHeight(quality map[string]string, maxHeight int) int {
	best := 0
	for q := range quality {
		h, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(q), "p"))
		if err != nil {
			continue
		}
		if maxHeight > 0 && h > maxHeight {
			continue
		}
		if h > best {
			best = h
		}
	}
	if best == 0 {
		best = 480
	}
	return best
}

// bundleAuth достаёт Bearer-токен из бандла плеера: он одинаков для всех серий
// и нужен, когда API не вернул pnk.
func (c *Client) bundleAuth(ctx context.Context, p *page) string {
	src := find(regexp.MustCompile(`<script[^>]+src=["']([^"']*app\.[^"']+)["']`), p.html)
	if src == "" {
		return ""
	}
	if strings.HasPrefix(src, "/") {
		src = "https://" + p.host + src
	} else if !strings.HasPrefix(src, "http") {
		src = "https://" + p.host + "/" + src
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Referer", "https://"+p.host+"/")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return ""
	}
	m := regexp.MustCompile(`['"]([a-zA-Z0-9]{340,420})['"]`).FindSubmatch(body)
	if len(m) > 1 {
		return string(m[1])
	}
	return ""
}

// available проверяет, что CDN отдаёт плейлист с этими заголовками.
func (c *Client) page(ctx context.Context, ua, playerURL, referer string) (*page, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, playerURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", referer)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("alloha: страница плеера: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("alloha: страница плеера: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("alloha: страница плеера: HTTP %d", resp.StatusCode)
	}

	u, err := url.Parse(playerURL)
	if err != nil || u.Host == "" {
		return nil, errors.New("alloha: некорректная ссылка плеера")
	}
	p := &page{html: string(body), host: u.Host, token: u.Query().Get("token")}
	p.seed = Seed(p.html)
	p.ref = find(refTokenRe, p.html)
	p.load = find(lidRe, p.html)
	if tok := find(tokenRe, p.html); tok != "" {
		p.token = tok
	}
	if p.seed == "" || p.token == "" {
		return nil, errors.New("alloha: страница плеера без ключа")
	}
	p.files = parseFiles(p.html)
	return p, nil
}

func (p *page) fileID(season, episode int) (int, bool) {
	episodes, ok := p.files[season]
	if !ok {
		return 0, false
	}
	id, ok := episodes[episode]
	return id, ok && id > 0
}

type videoDoc struct {
	HLSSource []struct {
		AudioID string            `json:"audioId"`
		Label   string            `json:"label"`
		Quality map[string]string `json:"quality"`
	} `json:"hlsSource"`
	PNR string `json:"pnr"`
	PNK string `json:"pnk"`
}

// candidates возвращает ссылки в порядке предпочтения: лучшее качество не выше
// maxHeight и все зеркала из " or " для каждой.
func (d *videoDoc) candidates(maxHeight int) []string {
	type entry struct {
		height int
		urls   []string
	}
	entries := make([]entry, 0, len(d.HLSSource))
	for _, source := range d.HLSSource {
		for q, value := range source.Quality {
			height, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(q), "p"))
			if err != nil || value == "" {
				continue
			}
			urls := make([]string, 0, 2)
			for _, part := range strings.Split(value, " or ") {
				if part = strings.TrimSpace(part); part != "" {
					urls = append(urls, part)
				}
			}
			if len(urls) > 0 {
				entries = append(entries, entry{height: height, urls: urls})
			}
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].height > entries[j].height })

	out := make([]string, 0, len(entries)*2)
	for _, e := range entries {
		if maxHeight <= 0 || e.height <= maxHeight {
			out = append(out, e.urls...)
		}
	}
	if len(out) == 0 {
		for _, e := range entries {
			out = append(out, e.urls...)
		}
	}
	return out
}

func (c *Client) video(ctx context.Context, ua string, p *page, referer string, fileID int) (*videoDoc, error) {
	c.stat(ctx, ua, p, referer, fileID)

	// Порядок полей важен: сервер сверяет тело с подписью Borth.
	form := "token=" + p.token + "&av1=true&autoplay=0&_ref=" + url.QueryEscape(p.ref) +
		"&lid=" + p.load + "&audio=&subtitle="

	origin := "https://" + p.host
	endpoint := origin + "/bnsi/movies/" + strconv.Itoa(fileID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form))
	if err != nil {
		return nil, err
	}
	setPlayerHeaders(req, ua, referer, origin)
	req.Header.Set("Borth", borthHash+"|"+DecodeSeed(p.seed))

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("alloha: API плеера: %w", err)
	}
	defer resp.Body.Close()
	reader, rerr := gunzip(resp)
	if rerr != nil {
		return nil, rerr
	}
	body, err := io.ReadAll(io.LimitReader(reader, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("alloha: API плеера: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("alloha: API плеера: HTTP %d", resp.StatusCode)
	}
	var doc videoDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("alloha: ответ API: %w", err)
	}
	return &doc, nil
}

// stat повторяет служебный запрос плеера перед выдачей ссылок.
func (c *Client) stat(ctx context.Context, ua string, p *page, referer string, fileID int) {
	kind := "m"
	if m := movieType.FindStringSubmatch(p.html); len(m) > 1 && m[1] != "" {
		kind = m[1][:1]
	}
	form := url.Values{}
	form.Set("id", strconv.Itoa(fileID))
	form.Set("token_movie", tokenMovieOf(referer))
	form.Set("token", p.token)
	form.Set("domain", url.QueryEscape(referer))
	form.Set("type", kind)
	form.Set("ab", "true")
	form.Set("load", "links")
	form.Set("lid", p.load)
	form.Set("ms", strconv.Itoa(4100+time.Now().Nanosecond()%900))

	origin := "https://" + p.host
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/stat", strings.NewReader(form.Encode()))
	if err != nil {
		return
	}
	setPlayerHeaders(req, ua, referer, origin)
	if resp, err := c.HTTP.Do(req); err == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
	}
}

// edgeHash открывает WebSocket, ждёт первый edge_hash и оставляет сокет
// открытым: дальше он обновляет Accepts-Controls в stream.
func (c *Client) edgeHash(ctx context.Context, ua, pnr, pnk, origin, resolution, track string, stream *Stream) (string, error) {
	conn, err := dialWS(ctx, ua, pnr, pnk, origin, resolution, track)
	if err != nil {
		return "", err
	}
	edge := make(chan string, 1)
	watchCtx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	stream.stop = func() { once.Do(cancel) }

	go func() {
		defer conn.Close()
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var event struct {
				Type     string `json:"type"`
				EdgeHash string `json:"edge_hash"`
			}
			if json.Unmarshal(msg, &event) != nil || event.EdgeHash == "" {
				continue
			}
			if event.Type == "config_update" {
				stream.setEdge(event.EdgeHash)
				select {
				case edge <- event.EdgeHash:
				default:
				}
			}
		}
	}()

	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				if err := sendPlayerEvent(conn, "playing", resolution, track); err != nil {
					return
				}
			}
		}
	}()

	select {
	case value := <-edge:
		return value, nil
	case <-time.After(20 * time.Second):
		stream.Close()
		return "", errors.New("alloha: websocket не прислал токен")
	case <-ctx.Done():
		stream.Close()
		return "", ctx.Err()
	}
}

func dialWS(ctx context.Context, ua, pnr, pnk, origin, resolution, track string) (*websocket.Conn, error) {
	dialURL := pnr + "?sid=" + url.QueryEscape(pnk) + "&v=2.1&t=" + strconv.FormatInt(time.Now().UnixMilli(), 10)
	dialer := websocket.Dialer{HandshakeTimeout: 15 * time.Second}
	header := http.Header{}
	header.Set("User-Agent", ua)
	header.Set("Origin", origin)
	conn, _, err := dialer.DialContext(ctx, dialURL, header)
	if err != nil {
		return nil, fmt.Errorf("alloha: websocket: %w", err)
	}
	for _, kind := range []string{"playback_start", "init", "resumed"} {
		if err := sendPlayerEvent(conn, kind, resolution, track); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("alloha: websocket: %w", err)
		}
	}
	return conn, nil
}

func sendPlayerEvent(conn *websocket.Conn, kind, resolution, track string) error {
	msg := fmt.Sprintf(`{"type":%q,"current_time":0,"resolution":%q,"track_id":%q,"speed":1,"subtitle":-1,"ts":%d}`,
		kind, resolution, track, time.Now().UnixMilli())
	return conn.WriteMessage(websocket.TextMessage, []byte(msg))
}

// setPlayerHeaders добавляет заголовки, без которых API плеера отвечает 404.
func setPlayerHeaders(req *http.Request, ua, referer, origin string) {
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", referer)
	req.Header.Set("Origin", origin)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("sec-ch-ua", `"Chromium";v="158", "Not.A/Brand";v="24", "Google Chrome";v="158"`)
	req.Header.Set("sec-ch-ua-mobile", "?0")
	req.Header.Set("sec-ch-ua-platform", `"Windows"`)
	req.Header.Set("Sec-Fetch-Dest", "empty")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
}

// Marker упаковывает задачу резолва в непрозрачную ссылку для менеджера загрузок.
func Marker(playerURL, referer string, season, episode int) string {
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	return "alloha://" + enc(playerURL) + "|" + enc(referer) + "|" + strconv.Itoa(season) + "|" + strconv.Itoa(episode)
}

// ParseMarker разбирает ссылку, созданную Marker.
func ParseMarker(raw string) (playerURL, referer string, season, episode int, ok bool) {
	const prefix = "alloha://"
	if !strings.HasPrefix(raw, prefix) {
		return "", "", 0, 0, false
	}
	parts := strings.Split(strings.TrimPrefix(raw, prefix), "|")
	if len(parts) != 4 {
		return "", "", 0, 0, false
	}
	dec := func(s string) string {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			return ""
		}
		return string(b)
	}
	playerURL, referer = dec(parts[0]), dec(parts[1])
	season, _ = strconv.Atoi(parts[2])
	episode, _ = strconv.Atoi(parts[3])
	if playerURL == "" || referer == "" || season <= 0 || episode <= 0 {
		return "", "", 0, 0, false
	}
	return playerURL, referer, season, episode, true
}

// gunzip разжимает ответ, если клиент сам запросил сжатие.
func gunzip(resp *http.Response) (io.Reader, error) {
	switch strings.ToLower(resp.Header.Get("Content-Encoding")) {
	case "gzip":
		zr, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("alloha: gzip: %w", err)
		}
		return zr, nil
	default:
		return resp.Body, nil
	}
}

func parseFiles(html string) map[int]map[int]int {
	out := map[int]map[int]int{}
	const marker = "fileList = JSON.parse('"
	start := strings.Index(html, marker)
	if start < 0 {
		return out
	}
	start += len(marker)
	end := strings.Index(html[start:], "')")
	if end < 0 {
		return out
	}
	raw := html[start : start+end]
	raw = strings.ReplaceAll(raw, `\'`, `'`)
	raw = strings.ReplaceAll(raw, `\\`, `\`)

	var doc struct {
		All map[string]map[string]map[string]struct {
			ID int `json:"id"`
		} `json:"all"`
	}
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return out
	}
	for seasonKey, episodes := range doc.All {
		season, err := strconv.Atoi(seasonKey)
		if err != nil {
			continue
		}
		out[season] = map[int]int{}
		for episodeKey, files := range episodes {
			episode, err := strconv.Atoi(episodeKey)
			if err != nil {
				continue
			}
			for _, file := range files {
				if file.ID > 0 {
					out[season][episode] = file.ID
					break
				}
			}
		}
	}
	return out
}

func tokenMovieOf(referer string) string {
	u, err := url.Parse(referer)
	if err != nil {
		return ""
	}
	return u.Query().Get("token_movie")
}

func find(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); len(m) > 1 {
		return m[1]
	}
	return ""
}
