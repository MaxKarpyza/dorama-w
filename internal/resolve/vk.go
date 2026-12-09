package resolve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	vkTokenRe     = regexp.MustCompile(`"access_token"\s*:\s*"([^"]+)"`)
	vkQualityRe   = regexp.MustCompile(`(?i)^(?:mp4|url|cache)_?(\d{3,4})$`)
	vkChallengeRe = regexp.MustCompile(`У вас большие запросы|You’re requesting a lot|requesting a lot`)
)

// vkHosts are the VK video frontends that serve the embed page.
var vkHosts = map[string]bool{
	"vk.com": true, "vk.ru": true, "vkvideo.ru": true,
	"m.vk.com": true, "m.vk.ru": true, "m.vkvideo.ru": true,
	"new.vk.com": true, "new.vk.ru": true,
}

// IsVK reports whether the source page belongs to VK video.
func IsVK(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	return vkHosts[host]
}

type vkVideo struct {
	OwnerID           int64                      `json:"owner_id"`
	ID                int64                      `json:"id"`
	Title             string                     `json:"title"`
	Files             map[string]json.RawMessage `json:"files"`
	ContentRestricted int                        `json:"content_restricted"`
}

type vkGetResponse struct {
	Response struct {
		Items []vkVideo `json:"items"`
	} `json:"response"`
	Error *struct {
		Code int    `json:"error_code"`
		Msg  string `json:"error_msg"`
	} `json:"error"`
}

// UnavailableError reports that the source answered but the video itself
// cannot be played: removed, private, age-gated or login-only. Switching the
// route (VPN/proxy) does not help in that case.
type UnavailableError struct{ Msg string }

func (e *UnavailableError) Error() string { return e.Msg }

// IsUnavailable reports whether the error is a content-level failure.
func IsUnavailable(err error) bool {
	var target *UnavailableError
	return errors.As(err, &target)
}

// resolveVK extracts playable streams from a VK embed page. VK replaced the
// old `playerParams` markup with a prefetched `video.get` payload, and the
// `video.getEmbed` method used by the server pipeline now answers with
// "Access denied", so the page is parsed locally and the API is called with
// the anonymous web token from the page.
func (r *Resolver) resolveVK(ctx context.Context, pageURL, referer, proxy string) ([]Media, error) {
	if err := r.checkTarget(pageURL); err != nil {
		return nil, err
	}
	oid, vid, hash := vkVideoID(pageURL)
	if vid == 0 {
		return nil, errors.New("resolver: не удалось разобрать ссылку VK")
	}
	ua := r.ua
	if ua == "" {
		ua = defaultUA
	}
	client := r.clientFor(proxy)

	// VK serves an anti-bot page ("У вас большие запросы!") when too many
	// requests arrive from one IP. It is rate limiting, not a hard block, so
	// retry a few times before giving up.
	var (
		body []byte
		err  error
	)
	for attempt := 0; attempt < 3; attempt++ {
		body, err = r.vkFetch(ctx, client, pageURL, referer, ua)
		if err == nil && !vkChallengeRe.Match(body) {
			break
		}
		if attempt < 2 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 1500 * time.Millisecond):
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if vkChallengeRe.Match(body) {
		return nil, errors.New("ВК ограничил доступ для вашего IP.\n\nОтключите VPN или прокси и повторите попытку.")
	}

	files := vkFilesFromPage(body)
	if len(files) == 0 {
		if token := vkToken(body); token != "" {
			items, apiErr := r.vkAPIGet(ctx, client, token, oid, vid, hash, ua)
			if apiErr != nil {
				return nil, apiErr
			}
			if len(items) > 0 {
				files = vkFiles(items[0].Files)
				if len(files) == 0 && items[0].ContentRestricted != 0 {
					return nil, &UnavailableError{Msg: "ВК: видео доступно только после входа в аккаунт"}
				}
			}
		}
	}
	media := vkMedia(files)
	if len(media) == 0 {
		return nil, &UnavailableError{Msg: "ВК не отдал ссылки на видео"}
	}
	return media, nil
}

func (r *Resolver) vkFetch(ctx context.Context, client *http.Client, pageURL, referer, ua string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, err
	}
	if referer == "" {
		referer = "https://vk.com/"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	req.Header.Set("Referer", referer)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("resolver: vk HTTP %d", resp.StatusCode)
	}
	return body, nil
}

// vkAPIGet calls video.get with the anonymous token from the embed page.
func (r *Resolver) vkAPIGet(ctx context.Context, client *http.Client, token string, oid, vid int64, hash, ua string) ([]vkVideo, error) {
	video := strconv.FormatInt(oid, 10) + "_" + strconv.FormatInt(vid, 10)
	if hash != "" {
		video += "_" + hash
	}
	apiURL := "https://api.vk.com/method/video.get?videos=" + url.QueryEscape(video) + "&v=5.291&lang=ru"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", "https://vk.com/")
	req.Header.Set("Origin", "https://vk.com")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var out vkGetResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("resolver: vk api: %w", err)
	}
	if out.Error != nil {
		if out.Error.Code == 15 || out.Error.Code == 5 {
			return nil, errors.New("ВК ограничил доступ для вашего IP.\n\nОтключите VPN или прокси и повторите попытку.")
		}
		return nil, fmt.Errorf("resolver: vk api: %s", out.Error.Msg)
	}
	return out.Response.Items, nil
}

// vkVideoID reads oid/id/hash out of an embed URL.
func vkVideoID(rawURL string) (oid, vid int64, hash string) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return 0, 0, ""
	}
	q := u.Query()
	oid, _ = strconv.ParseInt(q.Get("oid"), 10, 64)
	vid, _ = strconv.ParseInt(q.Get("id"), 10, 64)
	hash = q.Get("hash")
	if vid == 0 {
		// Page form: /video-123_456 or /video123_456.
		name := strings.TrimPrefix(u.Path, "/")
		name = strings.TrimPrefix(name, "video")
		parts := strings.SplitN(strings.SplitN(name, "/", 2)[0], "_", 2)
		if len(parts) == 2 {
			oid, _ = strconv.ParseInt(parts[0], 10, 64)
			vid, _ = strconv.ParseInt(parts[1], 10, 64)
		}
	}
	return oid, vid, hash
}

func vkToken(body []byte) string {
	if m := vkTokenRe.FindSubmatch(body); m != nil {
		return string(m[1])
	}
	return ""
}

// vkFilesFromPage prefers the prefetched video.get payload and falls back to
// the legacy playerParams markup.
func vkFilesFromPage(body []byte) map[string]any {
	if raw := vkJSONAfter(body, "apiPrefetchCache", '['); raw != nil {
		var cache []struct {
			Method   string `json:"method"`
			Response struct {
				Items []struct {
					Files map[string]any `json:"files"`
				} `json:"items"`
			} `json:"response"`
		}
		if err := json.Unmarshal(raw, &cache); err == nil {
			for _, item := range cache {
				if item.Method != "video.get" || len(item.Response.Items) == 0 {
					continue
				}
				if files := item.Response.Items[0].Files; len(files) > 0 {
					return files
				}
			}
		}
	}
	if raw := vkJSONAfter(body, "playerParams", '{'); raw != nil {
		var legacy struct {
			Params []map[string]any `json:"params"`
		}
		if err := json.Unmarshal(raw, &legacy); err == nil && len(legacy.Params) > 0 {
			return legacy.Params[0]
		}
	}
	return nil
}

// vkJSONAfter decodes the first JSON value of the given kind after marker.
func vkJSONAfter(body []byte, marker string, open byte) json.RawMessage {
	idx := bytes.Index(body, []byte(marker))
	if idx < 0 {
		return nil
	}
	rel := bytes.IndexByte(body[idx:], open)
	if rel < 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(body[idx+rel:]))
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return nil
	}
	return raw
}

// vkFiles converts the API's files map (values are strings or arrays of
// objects) into a plain map.
func vkFiles(raw map[string]json.RawMessage) map[string]any {
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		var any1 any
		if err := json.Unmarshal(v, &any1); err == nil {
			out[k] = any1
		}
	}
	return out
}

func vkMedia(files map[string]any) []Media {
	if len(files) == 0 {
		return nil
	}
	var media []Media
	best := 0
	for key, value := range files {
		if !vkQualityRe.MatchString(key) {
			continue
		}
		u := vkFileURL(value)
		q, _ := strconv.Atoi(vkQualityRe.FindStringSubmatch(key)[1])
		if u == "" || strings.HasPrefix(u, "http") && q >= 144 && q <= 4320 && q > best {
			best = q
		}
	}
	// HLS-манифест содержит все качества: без Quality он проигрывал MP4
	// только из-за нуля, поэтому получает максимум MP4-вариантов (или 1080).
	hlsQuality := best
	if best == 0 {
		hlsQuality = 1080
	}
	for key, value := range files {
		u := vkFileURL(value)
		if u == "" || !strings.HasPrefix(u, "http") {
			continue
		}
		switch {
		case vkQualityRe.MatchString(key):
			q, _ := strconv.Atoi(vkQualityRe.FindStringSubmatch(key)[1])
			if q < 144 || q > 4320 {
				continue
			}
			media = append(media, Media{URL: u, Quality: q, Kind: "file"})
		case key == "hls" || key == "hls_fmp4":
			media = append(media, Media{URL: u, Quality: hlsQuality, Kind: "hls"})
		case key == "dash_uni" || key == "dash_sep":
			media = append(media, Media{URL: u, Quality: hlsQuality, Kind: "dash"})
		}
	}
	// По возрастанию качества; при равенстве файлы идут раньше манифестов (hls,
	// dash): bestMedia берёт первый из равных, так что готовый MP4 выигрывает,
	// а манифест достаётся только когда он строго лучше по качеству.
	sort.SliceStable(media, func(i, j int) bool {
		if media[i].Quality != media[j].Quality {
			return media[i].Quality < media[j].Quality
		}
		return mediaRank(media[i].Kind) < mediaRank(media[j].Kind)
	})
	return media
}

// mediaRank orders stream kinds at equal quality: files first.
func mediaRank(kind string) int {
	switch kind {
	case "file":
		return 0
	case "hls":
		return 1
	case "dash":
		return 2
	}
	return 3
}

// vkFileURL normalises the two shapes VK uses: a plain string or a list of
// {"url": ...} objects.
func vkFileURL(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case []any:
		for _, item := range x {
			if obj, ok := item.(map[string]any); ok {
				if u, ok := obj["url"].(string); ok && u != "" {
					return u
				}
			}
		}
	case map[string]any:
		if u, ok := x["url"].(string); ok {
			return u
		}
	}
	return ""
}
