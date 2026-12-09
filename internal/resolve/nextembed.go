package resolve

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// NextEmbed (Collaps) serves the player page with the whole season embedded as
// JSON: direct HLS and DASH manifests per episode. No challenge, no signing.

var nextEmbedSeasonsRe = regexp.MustCompile(`seasons:\s*(\[)`)

// IsNextEmbed reports whether the source page belongs to NextEmbed/Collaps.
func IsNextEmbed(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.HasSuffix(host, "nextembed.ws")
}

type nextEmbedEpisode struct {
	Season   string `json:"season"`
	Episode  string `json:"episode"`
	HLS      string `json:"hls"`
	Dash     string `json:"dash"`
	Duration int    `json:"duration"`
	Title    string `json:"title"`
}

func (r *Resolver) resolveNextEmbed(ctx context.Context, pageURL, proxy string) ([]Media, error) {
	u, err := url.Parse(pageURL)
	if err != nil {
		return nil, err
	}
	if err := r.checkTarget(pageURL); err != nil {
		return nil, err
	}
	ua := r.ua
	if ua == "" {
		ua = defaultUA
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", kodikOrigin(u)+"/")
	resp, err := r.clientFor(proxy).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("resolver: nextembed HTTP %d", resp.StatusCode)
	}
	html := string(body)

	episodes, err := nextEmbedEpisodes(html)
	if err != nil {
		return nil, err
	}
	if len(episodes) == 0 {
		return nil, ErrNoSources
	}

	chosen := nextEmbedChoose(episodes, queryInt(u, "season"), queryInt(u, "episode"))
	// Запрошенной серии нет у источника — подсовывать первую нельзя.
	if len(chosen) == 0 && queryInt(u, "episode") > 0 {
		return nil, ErrNoSources
	}

	headers := map[string]string{"Referer": kodikOrigin(u) + "/", "User-Agent": ua}
	out := make([]Media, 0, len(chosen))
	for _, ep := range chosen {
		if ep.HLS != "" {
			out = append(out, Media{URL: ep.HLS, Kind: "hls", Headers: headers, Proxy: proxy})
		}
		if ep.Dash != "" && ep.HLS == "" {
			out = append(out, Media{URL: ep.Dash, Kind: "dash", Headers: headers, Proxy: proxy})
		}
	}
	if len(out) == 0 {
		return nil, ErrNoSources
	}
	return out, nil
}

// nextEmbedChoose returns the episodes with a stream that match the requested
// season and episode exactly. An unspecified episode (0) means every episode;
// an unspecified season means every season.
func nextEmbedChoose(episodes []nextEmbedEpisode, wantSeason, wantEpisode int) []nextEmbedEpisode {
	var chosen []nextEmbedEpisode
	for _, ep := range episodes {
		if wantEpisode > 0 && num(ep.Episode) != wantEpisode {
			continue
		}
		if wantSeason > 0 && num(ep.Season) != wantSeason {
			continue
		}
		if ep.HLS == "" && ep.Dash == "" {
			continue
		}
		chosen = append(chosen, ep)
	}
	return chosen
}

// nextEmbedEpisodes extracts per-episode manifests from the page JSON.
func nextEmbedEpisodes(html string) ([]nextEmbedEpisode, error) {
	m := nextEmbedSeasonsRe.FindStringSubmatchIndex(html)
	if m == nil {
		return nil, ErrNoSources
	}
	raw := bracketSlice(html[m[2]:])
	if raw == "" {
		return nil, ErrNoSources
	}
	var seasons []struct {
		Season   any                `json:"season"` // строка или число
		Episodes []nextEmbedEpisode `json:"episodes"`
	}
	if err := json.Unmarshal([]byte(raw), &seasons); err != nil {
		return nil, err
	}
	var out []nextEmbedEpisode
	// Номер сезона стоит на объекте сезона, а не на серии: без него выбор по
	// сезону не совпадал никогда.
	for _, s := range seasons {
		for _, ep := range s.Episodes {
			if ep.Season == "" {
				switch v := s.Season.(type) {
				case string:
					ep.Season = v
				case float64:
					ep.Season = strconv.Itoa(int(v))
				}
			}
			out = append(out, ep)
		}
	}
	return out, nil
}

// bracketSlice returns s up to the bracket that closes its first "[".
func bracketSlice(s string) string {
	depth := 0
	inString := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case escaped:
			escaped = false
		case c == '\\':
			escaped = true
		case c == '"':
			inString = !inString
		case inString:
		case c == '[':
			depth++
		case c == ']':
			depth--
			if depth == 0 {
				return s[:i+1]
			}
		}
	}
	return ""
}

func queryInt(u *url.URL, key string) int {
	n, _ := strconv.Atoi(u.Query().Get(key))
	return n
}

func num(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}
