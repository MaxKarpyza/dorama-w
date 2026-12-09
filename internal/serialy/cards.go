package serialy

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

// Card — карточка сериала со страницы листинга serialy-novinki.vip.
type Card struct {
	ID       string   // число из URL вида /4540-dar-2026.html
	Name     string   // заголовок card__title
	Overview string   // описание без HTML-тегов
	Poster   string   // абсолютный URL постера
	Country  string   // страна
	Genres   []string // очищенные жанры
	Quality  string   // качество
	Premiere string   // премьера, как на сайте
	Rating   float64  // рейтинг сайта (0 если пусто/ошибка)
	Votes    int      // число голосов
	Seasons  int      // количество сезонов
	Episodes int      // количество серий ("все" -> 0)
	Year     int      // год из названия: "(2026)" или "(2014-2026)" -> 2014
}

var (
	articleSplitRe     = regexp.MustCompile(`(?i)<article\s+class="card`)
	cardIDRe           = regexp.MustCompile(`/(\d+)-[^"/]*\.html`)
	titleRe            = regexp.MustCompile(`(?is)<h2[^>]*class="[^"]*card__title[^"]*"[^>]*>\s*<a\b[^>]*>(.*?)</a>`)
	cardTextRe         = regexp.MustCompile(`(?is)class="[^"]*card__text[^"]*"[^>]*>(.*?)</p>`)
	posterRe           = regexp.MustCompile(`(?is)<img\b[^>]*\ssrc="([^"]*)"`)
	listItemRe         = regexp.MustCompile(`(?is)<li\b[^>]*>(.*?)</li>`)
	anchorRe           = regexp.MustCompile(`(?is)<a\b[^>]*>(.*?)</a>`)
	spanRe             = regexp.MustCompile(`(?is)<span\b[^>]*>(.*?)</span>`)
	siteRatingRe       = regexp.MustCompile(`(?is)card__rating-ext-count[^>]*>([^<]*)<`)
	votesRe            = regexp.MustCompile(`(?is)data-vote-num-id="\d+"[^>]*>([^<]*)<`)
	yearInNameRe       = regexp.MustCompile(`\(((?:19|20)\d{2})`)
	trailingYearRe     = regexp.MustCompile(`\s+(?:19|20)\d{2}$`)
	paginationMarkerRe = regexp.MustCompile(`(?i)class="pagination`)
	divTagRe           = regexp.MustCompile(`(?i)<(/?)div\b`)
	pageLinkRe         = regexp.MustCompile(`/page/(\d+)/`)
)

// genreWords — первые слова жанровых ссылок, которые остаются в Card.Genres.
var genreWords = map[string]bool{
	"боевики":         true,
	"драмы":           true,
	"комедии":         true,
	"детективы":       true,
	"мелодрамы":       true,
	"фэнтези":         true,
	"фантастика":      true,
	"фантастические":  true,
	"триллер":         true,
	"триллеры":        true,
	"ужасы":           true,
	"криминальные":    true,
	"исторические":    true,
	"биографические":  true,
	"приключения":     true,
	"приключенческие": true,
	"документальные":  true,
	"медицинские":     true,
	"мистические":     true,
	"психологические": true,
	"семейные":        true,
	"спортивные":      true,
	"военные":         true,
	"музыкальные":     true,
	"мультсериалы":    true,
}

// ParseCards разбирает страницу листинга на карточки сериалов.
func ParseCards(page []byte) []Card {
	blocks := articleSplitRe.Split(string(page), -1)
	var cards []Card
	for _, block := range blocks[1:] {
		if card, ok := parseCard(block); ok {
			cards = append(cards, card)
		}
	}
	return cards
}

// ParseTotalPages возвращает число страниц листинга; 1 если пагинации нет.
func ParseTotalPages(page []byte) int {
	block := paginationBlock(string(page))
	if block == "" {
		return 1
	}
	top := 1
	for _, m := range pageLinkRe.FindAllStringSubmatch(block, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n > top {
			top = n
		}
	}
	return top
}

func parseCard(block string) (Card, bool) {
	var c Card
	idMatch := cardIDRe.FindStringSubmatch(block)
	if idMatch == nil {
		return c, false
	}
	c.ID = idMatch[1]
	if m := titleRe.FindStringSubmatch(block); m != nil {
		c.Name = strings.TrimSpace(stripTags(m[1]))
	}
	if m := cardTextRe.FindStringSubmatch(block); m != nil {
		c.Overview = strings.TrimSpace(stripTags(m[1]))
	}
	if m := posterRe.FindStringSubmatch(block); m != nil {
		c.Poster = absoluteURL(strings.TrimSpace(m[1]))
	}
	if m := siteRatingRe.FindStringSubmatch(block); m != nil {
		c.Rating = parseFloat(m[1])
	}
	if m := votesRe.FindStringSubmatch(block); m != nil {
		c.Votes = parseInt(m[1])
	}
	if m := yearInNameRe.FindStringSubmatch(c.Name); m != nil {
		c.Year = parseInt(m[1])
	}
	var genres []string
	for _, li := range listItemRe.FindAllStringSubmatch(block, -1) {
		label, rest, ok := cutLabel(li[1])
		if !ok {
			continue
		}
		switch label {
		case "Страна:":
			c.Country = strings.TrimSpace(stripTags(rest))
		case "Сезоны:":
			c.Seasons = parseInt(stripTags(rest))
		case "Серии:":
			c.Episodes = parseInt(stripTags(rest))
		case "Качество:":
			c.Quality = strings.TrimSpace(stripTags(rest))
		case "Премьера сериала:":
			c.Premiere = strings.TrimSpace(stripTags(rest))
		case "Жанр:":
			genres = append(genres, genresFrom(rest)...)
		}
	}
	c.Genres = dedupeStrings(genres)
	return c, true
}

// paginationBlock возвращает HTML-блок с class="pagination..." вместе с вложенными div.
func paginationBlock(page string) string {
	loc := paginationMarkerRe.FindStringIndex(page)
	if loc == nil {
		return ""
	}
	body := page[loc[1]:]
	depth := 1
	end := len(body)
	searchFrom := 0
	for {
		tag := divTagRe.FindStringSubmatchIndex(body[searchFrom:])
		if tag == nil {
			break
		}
		if tag[2] >= 0 && tag[3] > tag[2] { // закрывающий </div>
			depth--
			if depth == 0 {
				end = searchFrom + tag[0]
				break
			}
		} else {
			depth++
		}
		searchFrom += tag[1]
	}
	return body[:end]
}

// cutLabel отделяет первый <span>...</span> от остального содержимого <li>.
func cutLabel(li string) (label, rest string, ok bool) {
	loc := spanRe.FindStringSubmatchIndex(li)
	if loc == nil {
		return "", "", false
	}
	label = strings.TrimSpace(stripTags(li[loc[2]:loc[3]]))
	rest = li[loc[1]:]
	return label, rest, true
}

// genresFrom достаёт жанровые ссылки и оставляет только известные жанры.
func genresFrom(rest string) []string {
	var out []string
	for _, m := range anchorRe.FindAllStringSubmatch(rest, -1) {
		text := trailingYearRe.ReplaceAllString(strings.TrimSpace(stripTags(m[1])), "")
		if text == "" {
			continue
		}
		word := strings.ToLower(strings.Fields(text)[0])
		if genreWords[word] {
			out = append(out, text)
		}
	}
	return out
}

// absoluteURL приводит URL постера к абсолютному виду.
func absoluteURL(raw string) string {
	switch {
	case strings.HasPrefix(raw, "//"):
		return "https:" + raw
	case strings.HasPrefix(raw, "/"):
		return baseURL + raw
	}
	return raw
}

// stripTags убирает HTML-теги и декодирует сущности.
func stripTags(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch {
		case r == '<':
			depth++
		case r == '>':
			if depth > 0 {
				depth--
			}
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return html.UnescapeString(b.String())
}

func parseFloat(s string) float64 {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}

// parseInt возвращает первое встреченное число; если чисел нет — 0.
func parseInt(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			continue
		}
		j := i
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		n, _ := strconv.Atoi(s[i:j])
		return n
	}
	return 0
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
