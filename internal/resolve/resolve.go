package resolve

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"doramaw/internal/adrama"
)

// Request identifies one video source to resolve.
type Request struct {
	SourceID      int    `json:"sourceId"`
	URL           string `json:"url"`
	LinkID        int    `json:"linkId"`
	EpisodeID     int    `json:"episodeId"`
	ReleaseID     int    `json:"releaseId"`
	TranslationID int    `json:"translationId"`
	Action        string `json:"action"` // download | play
	Proxy         string `json:"proxy,omitempty"`
	MaxQuality    int    `json:"maxQuality,omitempty"`
	MaxQualitySet bool   `json:"maxQualitySet,omitempty"`
	Referer       string `json:"referer,omitempty"`
	Season        int    `json:"season,omitempty"`
	Episode       int    `json:"episode,omitempty"`
}

// Media is one resolved stream.
type Media struct {
	URL      string            `json:"url"`
	Quality  int               `json:"quality"`
	Kind     string            `json:"kind"` // hls | dash | file
	Headers  map[string]string `json:"headers"`
	Subtitle string            `json:"subtitle,omitempty"`
	SubLang  string            `json:"subLang,omitempty"`
	Proxy    string            `json:"proxy,omitempty"`
}

// BrowserResolver получает прямую HLS-ссылку, выполняя JS-плеер в браузере.
type BrowserResolver interface {
	StreamURL(ctx context.Context, pageURL string, season, episode int) (string, error)
}

// ErrNoSources reports that the source cannot be resolved outside a WebView.
var ErrNoSources = errors.New("resolver: источник требует веб-плеер")

type Resolver struct {
	api     *adrama.Client
	http    *http.Client
	ua      string
	browser BrowserResolver
	// allowPrivate отключает запрет запросов на локальные адреса: он включён
	// только в тестах, где httptest-сервер живёт на 127.0.0.1.
	allowPrivate bool

	mu           sync.Mutex
	clients      map[string]*http.Client
	directClient *http.Client
}

func New(api *adrama.Client, hc *http.Client) *Resolver {
	return &Resolver{api: api, http: hc, ua: defaultUA, clients: map[string]*http.Client{}}
}

// SetBrowser задаёт резолвер, который умеет доставать поток из JS-плеера.
func (r *Resolver) SetBrowser(b BrowserResolver) { r.browser = b }

const browserScheme = "browser://"

// BrowserMarker — непрозрачная ссылка, которую менеджер загрузок раскрывает
// браузерным резолвом непосредственно перед стартом задачи.
func BrowserMarker(pageURL, playerURL string, season, episode int) string {
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	return browserScheme + enc(pageURL) + "|" + enc(playerURL) + "|" + strconv.Itoa(season) + "|" + strconv.Itoa(episode)
}

// ParseBrowserMarker разбирает BrowserMarker; ok=false для обычных ссылок.
func ParseBrowserMarker(raw string) (pageURL, playerURL string, season, episode int, ok bool) {
	if !strings.HasPrefix(raw, browserScheme) {
		return "", "", 0, 0, false
	}
	parts := strings.Split(strings.TrimPrefix(raw, browserScheme), "|")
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
	pageURL, playerURL = dec(parts[0]), dec(parts[1])
	season, _ = strconv.Atoi(parts[2])
	episode, _ = strconv.Atoi(parts[3])
	if pageURL == "" || playerURL == "" || season <= 0 || episode <= 0 {
		return "", "", 0, 0, false
	}
	return pageURL, playerURL, season, episode, true
}

// clientFor returns an HTTP client that goes through the given proxy URL.
func (r *Resolver) clientFor(proxy string) *http.Client {
	if proxy == "" {
		return r.direct()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.clients[proxy]; ok {
		return c
	}
	c := &http.Client{Transport: r.transportFor(proxy), Timeout: r.http.Timeout}
	r.clients[proxy] = c
	return c
}

// direct returns the client for requests without a proxy. Its transport checks
// the IP actually connected to, so a page URL from a source cannot reach the
// machine's own network even when its name resolves to a local address.
func (r *Resolver) direct() *http.Client {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.directClient != nil {
		return r.directClient
	}
	c := &http.Client{Transport: r.transportFor(""), Timeout: r.http.Timeout}
	r.directClient = c
	return c
}

// transportFor builds a transport for the proxy URL, or the default one. A
// direct transport refuses local addresses at dial time; a proxied one leaves
// the resolving to the proxy (the proxy itself may live on 127.0.0.1).
func (r *Resolver) transportFor(proxy string) *http.Transport {
	base, ok := r.http.Transport.(*http.Transport)
	if proxy != "" {
		if pu, err := url.Parse(proxy); err == nil && pu.Host != "" {
			if ok {
				t := base.Clone()
				t.Proxy = http.ProxyURL(pu)
				return t
			}
			return &http.Transport{
				Proxy:                 http.ProxyURL(pu),
				MaxIdleConns:          32,
				MaxIdleConnsPerHost:   8,
				IdleConnTimeout:       90 * time.Second,
				TLSHandshakeTimeout:   20 * time.Second,
				ResponseHeaderTimeout: 60 * time.Second,
				ForceAttemptHTTP2:     true,
			}
		}
	}
	var t *http.Transport
	if ok {
		// Клон: запрет локальной сети не должен попасть в общий транспорт.
		t = base.Clone()
	} else {
		t = &http.Transport{MaxIdleConns: 32, MaxIdleConnsPerHost: 8, IdleConnTimeout: 90 * time.Second}
	}
	if !r.allowPrivate {
		dial := t.DialContext
		if dial == nil {
			d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
			dial = d.DialContext
		}
		t.DialContext = adrama.GuardDial(dial)
	}
	return t
}

// checkTarget refuses a URL that comes from source data and points into the
// user's own network. The same rule is enforced again at dial time.
func (r *Resolver) checkTarget(raw string) error {
	if r.allowPrivate || adrama.HostAllowed(raw) {
		return nil
	}
	return fmt.Errorf("resolver: запрос на локальный адрес отклонён: %s", raw)
}

const defaultUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/155.0.0.0 Safari/537.36"

// DefaultUA is the user agent the app uses for video requests.
const DefaultUA = defaultUA

type instruction struct {
	ID       int            `json:"id"`
	Action   string         `json:"action"`
	Executor string         `json:"executor"`
	URL      string         `json:"url"`
	Headers  map[string]any `json:"headers"`
	SaveAs   string         `json:"save_as"`
	From     string         `json:"from"`
	Checks   []struct {
		Contains    string   `json:"contains"`
		ContainsIC  string   `json:"contains_ic"`
		ContainsAny []string `json:"contains_any"`
		Msg         string   `json:"msg"`
		MsgD        string   `json:"msgd"`
		Retryable   bool     `json:"retryable"`
	} `json:"checks"`
	Mode        string            `json:"mode"`
	Pattern     string            `json:"pattern"`
	Patterns    map[string]string `json:"patterns"`
	Required    bool              `json:"required"`
	UseContext  bool              `json:"use_context"`
	Type        string            `json:"type"`
	Input       string            `json:"input"`
	Output      string            `json:"output"`
	Map         map[string]any    `json:"map"`
	Merge       bool              `json:"merge"`
	IncludeAuto bool              `json:"include_auto"`
	MaxQuality  int               `json:"max_quality"`
}

type initResponse struct {
	Session      string        `json:"session"`
	Instructions []instruction `json:"instructions"`
}

type executeResponse struct {
	Executed bool            `json:"executed"`
	Delta    json.RawMessage `json:"delta"`
	Error    string          `json:"error"`
}

// Resolve runs the server-provided extraction scenario and returns playable
// streams. The last request URL is used as the base for relative links.
func (r *Resolver) Resolve(ctx context.Context, req Request) ([]Media, error) {
	if req.Action == "" {
		req.Action = "download"
	}
	if IsKodik(req.URL) {
		media, err := r.resolveKodik(ctx, req.URL, req.Referer, req.Proxy)
		if err == nil && len(media) > 0 {
			return media, nil
		}
		if err == nil {
			err = ErrNoSources
		}
		if !isKodikHardFail(err) {
			if alt, altErr := r.resolvePipeline(ctx, req); altErr == nil && len(alt) > 0 {
				return alt, nil
			}
		}
		return nil, err
	}
	if IsNextEmbed(req.URL) {
		if media, err := r.resolveNextEmbed(ctx, req.URL, req.Proxy); err == nil && len(media) > 0 {
			return media, nil
		}
	}
	if IsRezka(req.URL) {
		if media, err := r.resolveRezka(ctx, req.URL, req.Proxy); err == nil && len(media) > 0 {
			return media, nil
		}
	}
	if IsVK(req.URL) {
		media, err := r.resolveVK(ctx, req.URL, req.Referer, req.Proxy)
		if err == nil && len(media) > 0 {
			return media, nil
		}
		// The server pipeline may still resolve VK from its own egress.
		if alt, altErr := r.resolvePipeline(ctx, req); altErr == nil && len(alt) > 0 {
			return alt, nil
		}
		if err != nil {
			return nil, err
		}
		return nil, ErrNoSources
	}
	if IsCdnVideoHub(req.URL) {
		if media, err := r.resolveCdnVideoHub(ctx, req, req.Proxy); err == nil && len(media) > 0 {
			return media, nil
		}
	}
	if IsAlloha(req.URL) {
		media, allohaErr := r.resolveAlloha(ctx, req, req.Proxy)
		if allohaErr == nil && len(media) > 0 {
			return media, nil
		}
		// API Alloha отвечает 404 из-за подписи Borth: отдаём маркер, менеджер
		// загрузок резолвит его браузером прямо перед стартом задачи.
		if r.browser != nil && req.Referer != "" && req.Season > 0 && req.Episode > 0 {
			ua := r.ua
			if ua == "" {
				ua = defaultUA
			}
			return []Media{{
				URL:  BrowserMarker(req.Referer, req.URL, req.Season, req.Episode),
				Kind: "browser",
				Headers: map[string]string{
					"User-Agent": ua,
					"Origin":     allohaOrigin(req.URL),
					"Referer":    req.URL,
				},
				Proxy: req.Proxy,
			}}, nil
		}
		if allohaErr != nil {
			return nil, allohaErr
		}
		return nil, ErrNoSources
	}
	if IsDirectMedia(req.URL) {
		if media, err := r.resolveDirect(ctx, req, req.Proxy); err == nil && len(media) > 0 {
			return media, nil
		}
	}
	return r.resolvePipeline(ctx, req)
}

func isKodikHardFail(err error) bool {
	return err != nil && strings.Contains(err.Error(), "kodik")
}

func (r *Resolver) resolvePipeline(ctx context.Context, req Request) ([]Media, error) {
	body := map[string]any{
		"source_id": req.SourceID, "iframe": req.URL, "link_id": req.LinkID,
		"episode_id": req.EpisodeID, "release_id": req.ReleaseID,
		"translation_id": req.TranslationID, "action": req.Action, "downloader": 1,
	}
	if req.Action == "play" {
		body["downloader"] = 0
	}
	var init initResponse
	if err := r.api.Post(ctx, "video/pipeline/init", body, &init); err != nil {
		return nil, err
	}
	if len(init.Instructions) == 0 {
		return nil, ErrNoSources
	}
	media, err := r.Execute(ctx, req, init.Session, init.Instructions)
	if err == nil && len(media) > 0 {
		return media, nil
	}
	// Some scenarios use regex features Go lacks (lookahead) or need the
	// server's egress. Retry the whole scenario server-side when no proxy is
	// involved.
	if req.Proxy == "" {
		if alt, altErr := r.executeServer(ctx, req, init.Session, init.Instructions); altErr == nil && len(alt) > 0 {
			return alt, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return nil, ErrNoSources
}

// executeServer runs every instruction on the API side instead of locally.
func (r *Resolver) executeServer(ctx context.Context, req Request, session string, instructions []instruction) ([]Media, error) {
	e := &executor{r: r, ctx: ctx, session: session, proxy: req.Proxy, forceServer: true,
		maxQuality: req.MaxQuality, maxQualitySet: req.MaxQualitySet,
		vars: map[string]any{"iframe": req.URL}}
	for _, ins := range instructions {
		if err := e.run(ins); err != nil {
			return nil, err
		}
		if ins.Action == "return" {
			break
		}
	}
	return e.media()
}

// Execute runs a scenario without asking the API for it (used in tests).
func (r *Resolver) Execute(ctx context.Context, req Request, session string, instructions []instruction) ([]Media, error) {
	e := &executor{r: r, ctx: ctx, session: session, proxy: req.Proxy,
		maxQuality: req.MaxQuality, maxQualitySet: req.MaxQualitySet,
		vars: map[string]any{"iframe": req.URL}}
	for _, ins := range instructions {
		if os.Getenv("ADRAMA_DEBUG") != "" {
			fmt.Printf("INSN %d %s/%s saveto=%s\n", ins.ID, ins.Executor, ins.Action, ins.SaveAs)
		}
		if err := e.run(ins); err != nil {
			return nil, err
		}
		if ins.Action == "return" {
			break
		}
	}
	return e.media()
}

type executor struct {
	r             *Resolver
	ctx           context.Context
	session       string
	proxy         string
	forceServer   bool
	maxQuality    int
	maxQualitySet bool
	vars          map[string]any
	headers       map[string]string
	base          string
	out           []Media
}

func (e *executor) extend(s string) string {
	if !strings.Contains(s, "${") && !strings.Contains(s, "$") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '$' {
			if i+1 < len(s) && s[i+1] == '{' {
				if j := strings.IndexByte(s[i+2:], '}'); j >= 0 {
					key := s[i+2 : i+2+j]
					b.WriteString(e.str(e.vars[key]))
					i += 2 + j + 1
					continue
				}
			}
			// $var up to a delimiter
			j := i + 1
			for j < len(s) && (s[j] == '_' || s[j] == '-' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] >= '0' && s[j] <= '9') {
				j++
			}
			if j > i+1 {
				b.WriteString(e.str(e.vars[s[i+1:j]]))
				i = j
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func (e *executor) str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.Itoa(int(x))
	case int:
		return strconv.Itoa(x)
	case bool:
		return strconv.FormatBool(x)
	case []any:
		if len(x) > 0 {
			return e.str(x[0])
		}
		return ""
	case []string:
		if len(x) > 0 {
			return x[0]
		}
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func (e *executor) run(ins instruction) error {
	switch ins.Action {
	case "request", "regex", "json", "decode":
		ok, err := e.serverStep(ins)
		if err == nil && ok {
			return nil
		}
		if err != nil {
			return err
		}
	}
	switch ins.Action {
	case "request":
		return e.request(ins)
	case "check":
		return e.check(ins)
	case "regex":
		return e.regex(ins)
	case "json":
		return e.jsonPath(ins)
	case "decode":
		return e.decode(ins)
	case "transform":
		return e.transform(ins)
	case "headers":
		e.headers = map[string]string{}
		for k, v := range ins.Headers {
			e.headers[k] = e.extend(e.str(v))
		}
		return nil
	case "return":
		return nil
	default:
		return nil
	}
}

func (e *executor) request(ins instruction) error {
	target := ins.URL
	if ins.UseContext || strings.Contains(target, "$") {
		target = e.extend(target)
	}
	target = unescapeJSONString(target)
	base := e.base
	if base == "" {
		base = e.str(e.vars["iframe"])
	}
	if os.Getenv("ADRAMA_DEBUG") != "" {
		fmt.Printf("REQ target=%q base=%q vars=%v\n", target, base, e.vars["hls_url"])
	}
	if u, err := url.Parse(base); err == nil {
		if ref, err := url.Parse(target); err == nil {
			target = u.ResolveReference(ref).String()
		}
	}
	// Адрес собран из страницы плеера — недоверенных данных: локальная сеть
	// машины не должна быть доступна через такой запрос.
	if err := e.r.checkTarget(target); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(e.ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	for k, v := range ins.Headers {
		if strings.EqualFold(k, "RemoveDefaultUserAgent") {
			continue
		}
		if v == nil {
			continue
		}
		req.Header.Set(k, e.extend(e.str(v)))
	}
	if v, ok := ins.Headers["RemoveDefaultUserAgent"]; ok {
		if b, ok := v.(bool); !ok || b {
			req.Header.Set("User-Agent", e.r.ua)
		}
	}
	resp, err := e.r.clientFor(e.proxy).Do(req)
	if err != nil {
		return fmt.Errorf("resolver: %s: %w", target, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	e.base = target
	if os.Getenv("ADRAMA_DEBUG") != "" {
		fmt.Printf("GET %s -> %d, %d bytes\n%.400s\n", target, resp.StatusCode, len(raw), string(raw))
	}
	e.vars[ins.SaveAs] = string(raw)
	return nil
}

func (e *executor) check(ins instruction) error {
	text := e.str(e.vars[ins.From])
	for _, c := range ins.Checks {
		hit := false
		switch {
		case c.Contains != "":
			hit = strings.Contains(text, c.Contains)
		case c.ContainsIC != "":
			hit = strings.Contains(strings.ToLower(text), strings.ToLower(c.ContainsIC))
		case len(c.ContainsAny) > 0:
			for _, v := range c.ContainsAny {
				if strings.Contains(text, v) {
					hit = true
					break
				}
			}
		}
		if hit {
			msg := c.MsgD
			if msg == "" {
				msg = c.Msg
			}
			if msg == "" {
				msg = "источник недоступен"
			}
			return fmt.Errorf("resolver: %s", msg)
		}
	}
	return nil
}

func (e *executor) regex(ins instruction) error {
	src := e.str(e.vars[ins.From])
	if ins.Mode == "map" {
		out := map[string]any{}
		for key, pat := range ins.Patterns {
			if ins.UseContext {
				pat = e.extend(pat)
			}
			re, err := regexp.Compile(pat)
			if err != nil {
				return fmt.Errorf("resolver: шаблон %s: %w", key, err)
			}
			m := re.FindStringSubmatch(src)
			if m == nil {
				out[key] = ""
			} else if len(m) > 1 {
				out[key] = m[1]
			} else {
				out[key] = m[0]
			}
		}
		e.vars[ins.SaveAs] = out
		return nil
	}
	pattern := ins.Pattern
	if ins.UseContext {
		pattern = e.extend(pattern)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return fmt.Errorf("resolver: шаблон: %w", err)
	}
	matches := re.FindAllStringSubmatch(src, -1)
	if ins.Mode == "first" {
		if len(matches) == 0 {
			if ins.Required {
				return errors.New("resolver: источник не отдал ссылку")
			}
			e.vars[ins.SaveAs] = []any{}
			return nil
		}
		if len(matches[0]) > 1 {
			e.vars[ins.SaveAs] = matches[0][1:]
		} else {
			e.vars[ins.SaveAs] = []any{matches[0][0]}
		}
		return nil
	}
	out := make([]any, 0, len(matches))
	for _, m := range matches {
		row := make([]any, 0, len(m))
		for _, g := range m {
			row = append(row, g)
		}
		out = append(out, row)
	}
	if len(out) == 0 && ins.Required {
		return errors.New("resolver: источник не отдал ссылку")
	}
	e.vars[ins.SaveAs] = out
	return nil
}

func (e *executor) jsonPath(ins instruction) error {
	// json action reuses the regex machinery over a compact JSON string.
	return e.regex(ins)
}

func (e *executor) decode(ins instruction) error {
	src := e.str(e.vars[ins.From])
	src = strings.TrimSpace(src)
	if strings.HasPrefix(src, "data:") {
		if i := strings.IndexByte(src, ','); i >= 0 {
			src = src[i+1:]
		}
	}
	dec, err := base64.StdEncoding.DecodeString(src)
	if err != nil {
		dec, err = base64.RawStdEncoding.DecodeString(src)
	}
	if err != nil {
		return err
	}
	e.vars[ins.SaveAs] = string(dec)
	return nil
}

func asRows(v any) [][]any {
	rows, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([][]any, 0, len(rows))
	for _, row := range rows {
		if r, ok := row.([]any); ok {
			out = append(out, r)
		}
	}
	return out
}

func cell(row []any, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	switch v := row[idx].(type) {
	case string:
		return v
	case float64:
		return strconv.Itoa(int(v))
	default:
		return fmt.Sprint(v)
	}
}

func numFromMap(m map[string]any, key string) int {
	v, ok := m[key]
	if !ok {
		return -1
	}
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return -1
}

func (e *executor) transform(ins instruction) error {
	rows := asRows(e.vars[ins.Input])
	switch ins.Type {
	case "videos":
		qMap := map[string]string{}
		if qm, ok := ins.Map["qualityMap"].(map[string]any); ok {
			for k, v := range qm {
				qMap[k] = fmt.Sprint(v)
			}
		}
		qIdx := numFromMap(ins.Map, "quality")
		uIdx := numFromMap(ins.Map, "url")
		kIdx := numFromMap(ins.Map, "key")
		items := make([]Media, 0, len(rows))
		for _, row := range rows {
			u := unescapeJSONString(cell(row, uIdx))
			if u == "" {
				continue
			}
			if u, err := url.Parse(u); err == nil {
				if base, err := url.Parse(e.base); err == nil {
					u = base.ResolveReference(u)
				}
				items = append(items, Media{URL: u.String(), Quality: quality(cell(row, qIdx), qMap, cell(row, kIdx))})
			}
		}
		if ins.Merge && ins.Output == ins.Input {
			prev, _ := e.vars[ins.Output].([]Media)
			e.vars[ins.Output] = append(prev, items...)
		} else if ins.Merge {
			prev, _ := e.vars[ins.Output].([]Media)
			e.vars[ins.Output] = append(prev, items...)
		} else {
			e.vars[ins.Output] = items
		}
	case "subtitles":
		lIdx := numFromMap(ins.Map, "lang")
		uIdx := numFromMap(ins.Map, "url")
		var subs []sub
		for _, row := range rows {
			u := unescapeJSONString(cell(row, uIdx))
			if u == "" {
				continue
			}
			if pu, err := url.Parse(u); err == nil {
				if base, err := url.Parse(e.base); err == nil {
					u = base.ResolveReference(pu).String()
				}
			}
			subs = append(subs, sub{cell(row, lIdx), u})
		}
		e.vars[ins.Output] = subs
	case "flat_media":
		items, _ := e.vars[ins.Input].([]Media)
		subs, _ := e.vars["subtitles"].([]sub)
		out := make([]Media, 0, len(items))
		for _, it := range items {
			it.Kind = kindOf(it.URL)
			out = append(out, it)
			if len(subs) > 0 {
				out[len(out)-1].Subtitle = subs[0].url
				out[len(out)-1].SubLang = subs[0].lang
			}
		}
		e.vars[ins.Output] = out
	case "quality_cap":
		items, _ := e.vars[ins.Input].([]Media)
		limit := ins.MaxQuality
		if e.maxQualitySet {
			limit = e.maxQuality
		}
		if limit > 0 && len(items) > 0 {
			filtered := make([]Media, 0, len(items))
			for _, it := range items {
				if it.Quality == 0 || it.Quality <= limit {
					filtered = append(filtered, it)
				}
			}
			if len(filtered) == 0 {
				low := items[0]
				for _, it := range items {
					if it.Quality > 0 && (low.Quality == 0 || it.Quality < low.Quality) {
						low = it
					}
				}
				filtered = append(filtered, low)
			}
			items = filtered
		}
		e.vars[ins.Output] = items
	case "turbo_decode":
		items, _ := e.vars[ins.Input].([]Media)
		for i := range items {
			items[i].URL = turboDecode(items[i].URL)
		}
		e.vars[ins.Output] = items
	}
	return nil
}

type sub struct{ lang, url string }

func quality(value string, qMap map[string]string, key string) int {
	if key != "" && qMap[key] != "" {
		value = qMap[key]
	}
	if value == "" {
		return 0
	}
	value = strings.TrimSuffix(strings.TrimSpace(value), "p")
	n, _ := strconv.Atoi(value)
	return n
}

func kindOf(u string) string {
	switch {
	case strings.Contains(u, ".m3u8"):
		return "hls"
	case strings.Contains(u, ".mpd"):
		return "dash"
	default:
		return "file"
	}
}

// allohaOrigin возвращает схему и хост страницы плеера.
func allohaOrigin(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (e *executor) serverStep(ins instruction) (bool, error) {
	if e.r.api == nil || e.session == "" || (strings.EqualFold(ins.Executor, "client") && !e.forceServer) {
		return false, nil
	}
	payload := map[string]any{"session": e.session, "instruction_id": ins.ID, "vars": e.stepVars(ins)}
	var out executeResponse
	xor := ""
	if err := e.r.api.PostRaw(e.ctx, "video/pipeline/execute", payload, &out, func(h http.Header) {
		xor = h.Get("X-Pipeline-Playlist-Xor")
	}); err != nil {
		var apiErr *adrama.APIError
		if errors.As(err, &apiErr) {
			return false, fmt.Errorf("resolver: %s", apiErr.Message)
		}
		return false, err
	}
	if !out.Executed {
		if os.Getenv("ADRAMA_DEBUG") != "" {
			fmt.Printf("  server refused: %s\n", out.Error)
		}
		return false, nil
	}
	delta := decodeDelta(out.Delta)
	for k, v := range delta {
		e.vars[k] = unescapeJSON(v)
	}
	if xor != "" {
		if raw, ok := e.vars[ins.SaveAs].(string); ok {
			e.vars[ins.SaveAs] = xorPlaylist(raw, xor)
		}
	}
	if os.Getenv("ADRAMA_DEBUG") != "" {
		for k, v := range delta {
			fmt.Printf("  delta %s: %.120s\n", k, fmt.Sprint(v))
		}
	}
	return true, nil
}

// serverVarLimit is the size above which a variable is only sent to the API
// when the instruction reads it. Page bodies reach 8 MiB and every server call
// started with the whole set of variables.
const serverVarLimit = 64 << 10

var varRefRe = regexp.MustCompile(`\$\{([^}]+)\}|\$([A-Za-z0-9_-]+)`)

// stepVars builds the variable set for one API call. Small variables go as is:
// the server executes the instruction against them. A large value (a page
// body) is sent only when the instruction references it by name.
func (e *executor) stepVars(ins instruction) map[string]any {
	used := map[string]bool{"iframe": true}
	// from/input hold bare variable names, not $references.
	if ins.From != "" {
		used[ins.From] = true
	}
	if ins.Input != "" {
		used[ins.Input] = true
	}
	addRefs := func(s string) {
		for _, m := range varRefRe.FindAllStringSubmatch(s, -1) {
			if m[1] != "" {
				used[m[1]] = true
			} else {
				used[m[2]] = true
			}
		}
	}
	for _, s := range []string{ins.From, ins.URL, ins.Pattern, ins.Input, ins.Output} {
		addRefs(s)
	}
	for _, s := range ins.Patterns {
		addRefs(s)
	}
	for _, v := range ins.Map {
		if s, ok := v.(string); ok {
			addRefs(s)
		}
	}
	for k, v := range ins.Headers {
		addRefs(k)
		addRefs(e.str(v))
	}
	out := make(map[string]any, len(e.vars))
	for k, v := range e.vars {
		if used[k] || !isLargeVar(v) {
			out[k] = v
		}
	}
	return out
}

// isLargeVar reports whether a variable holds a big page body.
func isLargeVar(v any) bool {
	s, ok := v.(string)
	return ok && len(s) > serverVarLimit
}

// decodeDelta accepts both an object of variables and an empty array.
func decodeDelta(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err == nil {
		return m
	}
	return nil
}

// unescapeJSON decodes JSON string escapes that source pages embed inside
// their own JSON (\/, & and friends), so URLs stay usable.
func unescapeJSON(v any) any {
	switch x := v.(type) {
	case string:
		return unescapeJSONString(x)
	case []any:
		for i := range x {
			x[i] = unescapeJSON(x[i])
		}
	}
	return v
}

func unescapeJSONString(s string) string {
	if !strings.ContainsRune(s, 92) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != 92 || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		switch s[i+1] {
		case 47: // slash
			b.WriteByte(47)
			i++
		case 92: // backslash
			b.WriteByte(92)
			i++
		case 110: // n
			b.WriteByte(10)
			i++
		case 114: // r
			b.WriteByte(13)
			i++
		case 116: // t
			b.WriteByte(9)
			i++
		case 117: // uXXXX
			if v, ok := hex4(s[i+2:]); ok {
				// Суррогатная пара uXXXXuYYYY — один символ за пределами BMP.
				if v >= 0xd800 && v <= 0xdbff && i+11 < len(s) && s[i+6] == 92 && s[i+7] == 117 {
					if lo, ok := hex4(s[i+8:]); ok && lo >= 0xdc00 && lo <= 0xdfff {
						b.WriteRune(rune(0x10000 + (v-0xd800)<<10 + (lo - 0xdc00)))
						i += 11
						continue
					}
				}
				b.WriteRune(rune(v))
				i += 5
				continue
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// hex4 parses the four hex digits of a \u escape at the start of s.
func hex4(s string) (uint32, bool) {
	if len(s) < 4 {
		return 0, false
	}
	v, err := strconv.ParseUint(s[:4], 16, 32)
	return uint32(v), err == nil
}

func xorPlaylist(data, key string) string {
	if key == "" {
		return data
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return data
	}
	k := []byte(key)
	out := make([]byte, len(raw))
	for i := range raw {
		out[i] = raw[i] ^ k[i%len(k)]
	}
	return string(out)
}

func (e *executor) media() ([]Media, error) {
	for _, name := range []string{"result", "videos"} {
		if items, ok := e.vars[name].([]Media); ok && len(items) > 0 {
			for i := range items {
				items[i].Kind = kindOf(items[i].URL)
				items[i].Proxy = e.proxy
				items[i].Headers = map[string]string{}
				for k, v := range e.headers {
					items[i].Headers[k] = v
				}
			}
			return items, nil
		}
	}
	// Single-link scenarios keep the URL in a variable instead of building a
	// media list.
	for _, name := range []string{"hls_url", "file_url", "stream_url", "video_url"} {
		if link := e.str(e.vars[name]); strings.HasPrefix(link, "http") {
			kind := kindOf(link)
			if kind == "file" {
				kind = "hls"
			}
			headers := map[string]string{}
			for k, v := range e.headers {
				headers[k] = v
			}
			return []Media{{URL: link, Kind: kind, Headers: headers, Proxy: e.proxy}}, nil
		}
	}
	return nil, ErrNoSources
}

// turboDecode decodes the Turbo source's reversed/base64 links.
func turboDecode(u string) string {
	if strings.HasPrefix(u, "http") {
		return u
	}
	dec, err := base64.StdEncoding.DecodeString(u)
	if err != nil {
		return u
	}
	return string(dec)
}
