package serialy

import (
	"html"
	"net/url"
	"regexp"
	"strings"
)

// Player — видеоплеер со страницы сериала.
type Player struct {
	Kind    string // "cvh" | "alloha" | "obrut"
	URL     string // iframe-адрес (для alloha/obrut)
	Pub     string // только cvh: data-publisher-id
	Aggr    string // только cvh: data-aggregator
	TitleID string // только cvh: data-title-id
}

// TitlePage — данные страницы сериала serialy-novinki.vip.
type TitlePage struct {
	ID           string
	Name         string
	OriginalName string
	Country      string
	Description  string
	Poster       string
	Year         int
	Genres       []string
	Actors       []string
	Age          string
	Quality      string
	Rating       float64
	Votes        int
	IMDb         float64
	KP           float64
	RuntimeMin   int
	Translators  []string
	Players      []Player
}

var (
	linkTagRe        = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	canonicalRelRe   = regexp.MustCompile(`(?i)rel="canonical"`)
	hrefAttrRe       = regexp.MustCompile(`(?is)\bhref="([^"]*)"`)
	h1Re             = regexp.MustCompile(`(?is)<h1\b[^>]*>(.*?)</h1>`)
	originalTitleRe  = regexp.MustCompile(`(?is)<div\b[^>]*class="[^"]*pmovie__original-title[^"]*"[^>]*>(.*?)</div>`)
	posterMarkerRe   = regexp.MustCompile(`pmovie__poster`)
	yearBlockRe      = regexp.MustCompile(`(?is)<div\b[^>]*class="[^"]*pmovie__year[^"]*"[^>]*>(.*?)</div>`)
	runtimeMinRe     = regexp.MustCompile(`(\d+)\s*мин`)
	genreDivRe       = regexp.MustCompile(`(?is)<div[^>]*>\s*жанр:\s*</div>`)
	actorsDivRe      = regexp.MustCompile(`(?is)<div[^>]*>\s*актеры:\s*</div>`)
	translatorsDivRe = regexp.MustCompile(`(?is)<div[^>]*>\s*все переводы:\s*</div>`)
	imdbRatingRe     = regexp.MustCompile(`(?is)class="[^"]*card__rating-ext\s+imdb[^"]*"[^>]*>\s*([0-9][0-9.,]*)`)
	kpRatingRe       = regexp.MustCompile(`(?is)class="[^"]*card__rating-ext\s+kp[^"]*"[^>]*>\s*([0-9][0-9.,]*)`)
	descriptionRe    = regexp.MustCompile(`(?is)class="[^"]*page__text[^"]*"[^>]*>(.*?)</div>`)
	playerTagRe      = regexp.MustCompile(`(?is)<((?:video-player|iframe)\b[^>]*)>`)
	attrPairRe       = regexp.MustCompile(`([a-zA-Z0-9_-]+)\s*=\s*"([^"]*)"`)
)

// ParseTitlePage разбирает страницу сериала serialy-novinki.vip.
func ParseTitlePage(page []byte) TitlePage {
	src := string(page)
	var tp TitlePage

	if href := canonicalHref(src); href != "" {
		if m := cardIDRe.FindStringSubmatch(href); m != nil {
			tp.ID = m[1]
		}
	}
	if m := h1Re.FindStringSubmatch(src); m != nil {
		tp.Name = strings.TrimSpace(stripTags(m[1]))
	}
	if m := yearInNameRe.FindStringSubmatch(tp.Name); m != nil {
		tp.Year = parseInt(m[1])
	}
	if m := originalTitleRe.FindStringSubmatch(src); m != nil {
		tp.OriginalName = strings.TrimSpace(stripTags(m[1]))
	}
	tp.Poster = posterFromPage(src)

	if m := yearBlockRe.FindStringSubmatch(src); m != nil {
		text := strings.TrimSpace(stripTags(m[1]))
		if idx := strings.Index(text, ","); idx >= 0 {
			tp.Country = strings.TrimSpace(text[:idx])
		} else {
			tp.Country = text
		}
		if rm := runtimeMinRe.FindStringSubmatch(text); rm != nil {
			tp.RuntimeMin = parseInt(rm[1])
		}
	}

	var genres []string
	for _, li := range listItemRe.FindAllStringSubmatch(src, -1) {
		item := li[1]
		if m := genreDivRe.FindStringSubmatchIndex(item); m != nil {
			genres = append(genres, genresFrom(item[m[1]:])...)
		}
		if m := actorsDivRe.FindStringIndex(item); m != nil {
			tp.Actors = splitList(item[m[1]:])
		}
		if m := translatorsDivRe.FindStringIndex(item); m != nil {
			tp.Translators = splitList(item[m[1]:])
		}
	}
	tp.Genres = dedupeStrings(genres)

	tp.Age = spanValueAfterLabel(src, "Возраст:")
	tp.Quality = spanValueAfterLabel(src, "Качество:")

	if m := siteRatingRe.FindStringSubmatch(src); m != nil {
		tp.Rating = parseFloat(m[1])
	}
	if m := votesRe.FindStringSubmatch(src); m != nil {
		tp.Votes = parseInt(m[1])
	}
	if m := imdbRatingRe.FindStringSubmatch(src); m != nil {
		tp.IMDb = parseFloat(m[1])
	}
	if m := kpRatingRe.FindStringSubmatch(src); m != nil {
		tp.KP = parseFloat(m[1])
	}
	if m := descriptionRe.FindStringSubmatch(src); m != nil {
		tp.Description = strings.TrimSpace(stripTags(m[1]))
	}
	tp.Players = parsePlayers(src)
	return tp
}

// canonicalHref возвращает href из тега <link rel="canonical">.
func canonicalHref(src string) string {
	for _, tag := range linkTagRe.FindAllString(src, -1) {
		if !canonicalRelRe.MatchString(tag) {
			continue
		}
		if m := hrefAttrRe.FindStringSubmatch(tag); m != nil {
			return m[1]
		}
	}
	return ""
}

// posterFromPage возвращает абсолютный URL первой картинки в блоке pmovie__poster.
func posterFromPage(src string) string {
	loc := posterMarkerRe.FindStringIndex(src)
	if loc == nil {
		return ""
	}
	block := src[loc[0]:]
	if end := strings.Index(block, "</div>"); end >= 0 {
		block = block[:end]
	}
	if m := posterRe.FindStringSubmatch(block); m != nil {
		return absoluteURL(strings.TrimSpace(m[1]))
	}
	return ""
}

// spanValueAfterLabel возвращает текст второго span в li, где первый span — метка.
func spanValueAfterLabel(src, label string) string {
	for _, li := range listItemRe.FindAllStringSubmatch(src, -1) {
		spans := spanRe.FindAllStringSubmatch(li[1], -1)
		if len(spans) < 2 {
			continue
		}
		if strings.TrimSpace(stripTags(spans[0][1])) == label {
			return strings.TrimSpace(stripTags(spans[1][1]))
		}
	}
	return ""
}

// splitList режет текст по запятым и убирает пустые фрагменты.
func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(stripTags(s), ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// parsePlayers собирает плееры в порядке появления на странице.
func parsePlayers(src string) []Player {
	var players []Player
	seen := make(map[string]bool)
	for _, m := range playerTagRe.FindAllStringSubmatch(src, -1) {
		tag := m[1]
		lower := strings.ToLower(tag)
		var p Player
		switch {
		case strings.HasPrefix(lower, "video-player"):
			attrs := tagAttrs(tag)
			p = Player{
				Kind:    "cvh",
				Pub:     attrs["data-publisher-id"],
				Aggr:    attrs["data-aggregator"],
				TitleID: attrs["data-title-id"],
			}
		case strings.HasPrefix(lower, "iframe"):
			attrs := tagAttrs(tag)
			raw := attrs["src"]
			if raw == "" {
				raw = attrs["data-src"]
			}
			u := html.UnescapeString(strings.TrimSpace(raw))
			kind := iframeKind(u)
			if kind == "" {
				continue
			}
			p = Player{Kind: kind, URL: u}
		default:
			continue
		}
		key := p.Kind + "\x00" + p.URL
		if seen[key] {
			continue
		}
		seen[key] = true
		players = append(players, p)
	}
	return players
}

// tagAttrs разбирает атрибуты тега в произвольном порядке их следования.
func tagAttrs(tag string) map[string]string {
	attrs := make(map[string]string)
	for _, m := range attrPairRe.FindAllStringSubmatch(tag, -1) {
		attrs[strings.ToLower(m[1])] = m[2]
	}
	return attrs
}

// iframeKind определяет плеер по URL: alloha по token_movie, obrut по хосту и пути.
func iframeKind(rawURL string) string {
	if strings.Contains(rawURL, "token_movie=") {
		return "alloha"
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(parsed.Hostname()), "obrut.show") && strings.Contains(parsed.Path, "/embed/") {
		return "obrut"
	}
	return ""
}
