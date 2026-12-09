package resolve

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	kodikParamsRe = regexp.MustCompile(`var urlParams = '([^']+)'`)
	kodikFieldRe  = regexp.MustCompile(`vInfo\.(type|hash|id) = '([^']*)'`)
)

// IsKodik reports whether the source page belongs to Kodik.
func IsKodik(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "kodikplayer.com" || host == "kodik.biz" ||
		strings.HasSuffix(host, ".kodikplayer.com") || strings.HasSuffix(host, ".kodik.biz")
}

func kodikOrigin(u *url.URL) string { return u.Scheme + "://" + u.Host }

// decodeKodik reverses Kodik's link obfuscation: every letter is shifted by 18
// inside its own case range, then the result is base64.
func decodeKodik(s string) (string, error) {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			v := r + 18
			if v > 'Z' {
				v -= 26
			}
			b.WriteRune(v)
		case r >= 'a' && r <= 'z':
			v := r + 18
			if v > 'z' {
				v -= 26
			}
			b.WriteRune(v)
		default:
			b.WriteRune(r)
		}
	}
	enc := b.String()
	if pad := len(enc) % 4; pad != 0 {
		enc += strings.Repeat("=", 4-pad)
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (r *Resolver) resolveKodik(ctx context.Context, pageURL, referer, proxy string) ([]Media, error) {
	u, err := url.Parse(pageURL)
	if err != nil {
		return nil, err
	}
	if err := r.checkTarget(pageURL); err != nil {
		return nil, err
	}
	// Kodik sits behind ddos-guard: the page response sets cookies that the
	// ftor XHR requires, so both calls share one cookie jar.
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Transport: r.transportFor(proxy), Jar: jar, Timeout: r.http.Timeout}
	ua := r.ua
	if ua == "" {
		ua = defaultUA
	}

	fetch := func(req *http.Request) ([]byte, int, error) {
		req.Header.Set("User-Agent", ua)
		resp, err := client.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			return nil, resp.StatusCode, err
		}
		return body, resp.StatusCode, nil
	}

	if referer == "" {
		referer = "https://adrama.tv/"
	}
	pageReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	pageReq.Header.Set("Referer", referer)
	html, status, err := fetch(pageReq)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("resolver: kodik HTTP %d", status)
	}

	pm := kodikParamsRe.FindStringSubmatch(string(html))
	if pm == nil {
		return nil, errors.New("resolver: kodik не отдал конфиг страницы")
	}
	params := make([][2]string, 0, 10)
	set := func(k, v string) {
		for i := range params {
			if params[i][0] == k {
				params[i][1] = v
				return
			}
		}
		params = append(params, [2]string{k, v})
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(pm[1]), &raw); err != nil {
		return nil, err
	}
	for k, v := range raw {
		switch x := v.(type) {
		case string:
			set(k, x)
		case bool:
			set(k, strconv.FormatBool(x))
		case float64:
			set(k, strconv.FormatFloat(x, 'f', -1, 64))
		}
	}
	for _, m := range kodikFieldRe.FindAllStringSubmatch(string(html), -1) {
		set(m[1], m[2])
	}
	get := func(key string) string {
		for _, p := range params {
			if p[0] == key {
				return p[1]
			}
		}
		return ""
	}
	if get("hash") == "" || get("id") == "" {
		return nil, errors.New("resolver: kodik не отдал идентификатор видео")
	}
	set("bad_user", "false")
	set("cdn_is_working", "true")

	// The signature covers the raw values, so the body is joined without
	// percent-encoding.
	pairs := make([]string, 0, len(params))
	for _, p := range params {
		pairs = append(pairs, p[0]+"="+p[1])
	}
	bodyRaw := strings.Join(pairs, "&")

	postReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, kodikOrigin(u)+"/ftor",
		strings.NewReader(bodyRaw))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	postReq.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	postReq.Header.Set("Origin", kodikOrigin(u))
	postReq.Header.Set("Referer", pageURL)

	body, status, err := fetch(postReq)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("resolver: kodik ftor HTTP %d", status)
	}
	var data struct {
		Links map[string][]struct {
			Src string `json:"src"`
		} `json:"links"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}
	if len(data.Links) == 0 {
		return nil, ErrNoSources
	}

	headers := map[string]string{
		"Referer":    kodikOrigin(u) + "/",
		"User-Agent": ua,
		"Origin":     kodikOrigin(u),
	}
	out := make([]Media, 0, len(data.Links))
	for q, list := range data.Links {
		if len(list) == 0 {
			continue
		}
		decoded, err := decodeKodik(list[0].Src)
		if err != nil || decoded == "" {
			continue
		}
		if strings.HasPrefix(decoded, "//") {
			decoded = "https:" + decoded
		}
		quality, _ := strconv.Atoi(q)
		out = append(out, Media{URL: decoded, Quality: quality, Kind: kindOf(decoded), Headers: headers, Proxy: proxy})
	}
	if len(out) == 0 {
		return nil, ErrNoSources
	}
	return out, nil
}
