package serialy

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"doramaw/internal/models"
)

const (
	providerID      = "serialy"
	providerName    = "Serialy-Novinki"
	defaultSlug     = "main-hd"
	listingTTL      = 15 * time.Minute
	listingCacheMax = 200
	searchPerPage   = 10
)

var (
	searchTotalRe  = regexp.MustCompile(`(?i)найдено\s+(\d+)\s+ответ`)
	nameYearTailRe = regexp.MustCompile(`\s*\((?:19|20)\d{2}(?:-(?:19|20)\d{2})?\)\s*$`)
)

// country — страна из справочника сайта: имя и slug страницы листинга.
type country struct {
	name string
	slug string
}

// countries — страны в порядке справочника сайта; ID = индекс+1.
var countries = []country{
	{"США", "amerikanskie-serialy"},
	{"Великобритания", "britanskie-serialy"},
	{"Канада", "kanadskie-serialy-hd"},
	{"Корея Южная", "korejskie-serialy"},
	{"Китай", "kitajskie-serialy"},
	{"Индия", "indijskie-serialy"},
	{"Бразилия", "brazilskie-serialy"},
	{"Мексика", "meksikanskie-serialy"},
	{"Аргентина", "argentinskie-serialy"},
	{"Колумбия", "kolumbijskie-serialy"},
	{"Латинская Америка", "latinoamerikanskie-serialy"},
	{"Турция", "tureckie-serialy-onlajn"},
	{"Россия", "russkie-serialy-hd"},
}

// genreNames — жанры в порядке справочника сайта; ID = индекс+1.
var genreNames = []string{
	"Боевики", "Драмы", "Комедии", "Детективы", "Мелодрамы", "Фэнтези",
	"Фантастика", "Триллеры", "Ужасы", "Криминальные", "Исторические",
	"Биографические", "Приключения", "Документальные", "Медицинские",
	"Мистические", "Психологические", "Семейные", "Спортивные", "Военные",
	"Музыкальные", "Мультсериалы",
}

// listingEntry — одна страница листинга в кэше провайдера.
type listingEntry struct {
	cards      []Card
	totalPages int
	fetched    time.Time
}

// Provider — провайдер каталога serialy-novinki.vip: листинг, поиск,
// справочники, карточка сериала, сезоны и переводы серий из плееров.
type Provider struct {
	c *Client

	mu     sync.RWMutex
	cache  map[string]listingEntry
	titles map[string]titleEntry
}

// NewProvider создаёт провайдер поверх клиента сайта.
func NewProvider(c *Client) *Provider {
	return &Provider{c: c, cache: map[string]listingEntry{}}
}

func (p *Provider) ID() string   { return providerID }
func (p *Provider) Name() string { return providerName }

// Home возвращает пустой набор секций: главная сайта не разбирается.
func (p *Provider) Home(ctx context.Context) ([]models.HomeSection, error) {
	return nil, nil
}

// Search ищет по сайту: страница результатов — 10 карточек. Параметр
// search_start у сайта — номер страницы, а не смещение: страница 2 — это
// search_start=2 (результаты 11–20), смещение (page-1)*10 сайт трактует как
// номер страницы и уходит в пустоту после второй.
func (p *Provider) Search(ctx context.Context, query string, page int, includeAdult bool) (models.Page, error) {
	if page <= 0 {
		page = 1
	}
	if strings.TrimSpace(query) == "" {
		return models.Page{Page: page, Items: []models.Title{}}, nil
	}
	u := fmt.Sprintf("/index.php?do=search&subaction=search&story=%s&search_start=%d&full_search=0",
		url.QueryEscape(query), page)
	body, err := p.c.Get(ctx, u)
	if err != nil {
		return models.Page{}, err
	}
	cards := ParseCards(body)
	total := 0
	if m := searchTotalRe.FindSubmatch(body); m != nil {
		total, _ = strconv.Atoi(string(m[1]))
	}
	totalPages := (total + searchPerPage - 1) / searchPerPage
	if len(cards) > 0 && totalPages < page {
		totalPages = page
	}
	items := make([]models.Title, 0, len(cards))
	for _, c := range cards {
		items = append(items, cardToTitle(c))
	}
	return models.Page{Page: page, TotalPages: totalPages, TotalResults: total, Items: items}, nil
}

// Discover собирает страницу из листинга сайта: карточки фильтруются по
// годам, жанрам и стране, окно страницы вырезается из отфильтрованного списка.
// При непустом запросе отдаёт результат поиска по сайту (Search).
func (p *Provider) Discover(ctx context.Context, q models.DiscoverQuery) (models.Page, error) {
	page := q.Page
	if page <= 0 {
		page = 1
	}
	if strings.TrimSpace(q.Query) != "" {
		return p.Search(ctx, q.Query, q.Page, q.IncludeAdult)
	}
	slug := defaultSlug
	if s := countrySlug(q.Countries); s != "" {
		slug = s
	}
	cards, sitePages, err := p.fetchListing(ctx, slug, 1)
	if err != nil {
		return models.Page{}, err
	}
	if len(cards) == 0 {
		return models.Page{Page: page, Items: []models.Title{}}, nil
	}
	perPage := len(cards)

	// Единственная страна уже учтена в slug — повторно фильтровать не нужно;
	// при нескольких странах (или неизвестной одной) карточки сравниваются
	// со списком стран запроса.
	var countryFilter []string
	if len(q.Countries) > 0 && slug == defaultSlug {
		countryFilter = q.Countries
	}

	filtered := keepCards(cards, q, countryFilter)
	need := page * perPage
	limit := min(sitePages, page+5)
	for n := 2; n <= limit && len(filtered) < need; n++ {
		more, _, err := p.fetchListing(ctx, slug, n)
		if err != nil {
			return models.Page{}, err
		}
		if len(more) == 0 {
			break
		}
		filtered = append(filtered, keepCards(more, q, countryFilter)...)
	}

	start := (page - 1) * perPage
	end := start + perPage
	if start > len(filtered) {
		start = len(filtered)
	}
	if end > len(filtered) {
		end = len(filtered)
	}
	items := make([]models.Title, 0, end-start)
	for _, c := range filtered[start:end] {
		items = append(items, cardToTitle(c))
	}

	// Пагинация продолжается, пока после окна остались карточки или на сайте
	// есть следующие страницы листинга.
	totalPages := page
	if start+perPage < len(filtered) || page < sitePages {
		totalPages = page + 1
	}
	if page == 1 && len(items) == 0 {
		totalPages = 0
	}
	return models.Page{Page: page, TotalPages: totalPages, TotalResults: len(filtered), Items: items}, nil
}

// Genres возвращает жанры справочника сайта.
func (p *Provider) Genres(ctx context.Context) ([]models.Genre, error) {
	out := make([]models.Genre, 0, len(genreNames))
	for i, name := range genreNames {
		out = append(out, models.Genre{ID: i + 1, Name: name})
	}
	return out, nil
}

// Countries возвращает страны справочника сайта.
func (p *Provider) Countries(ctx context.Context) ([]models.Genre, error) {
	out := make([]models.Genre, 0, len(countries))
	for i, c := range countries {
		out = append(out, models.Genre{ID: i + 1, Name: c.name})
	}
	return out, nil
}

// Sorts возвращает единственную сортировку сайта — по дате обновления.
func (p *Provider) Sorts(ctx context.Context) ([]models.SortOption, error) {
	return []models.SortOption{{ID: "", Name: "По дате обновления", Default: true}}, nil
}

// YearRange возвращает годы от следующего вниз до 2018 включительно.
func (p *Provider) YearRange(ctx context.Context) ([]int, error) {
	const firstYear = 2018
	now := time.Now().Year()
	out := make([]int, 0, now+1-firstYear)
	for y := now + 1; y >= firstYear; y-- {
		out = append(out, y)
	}
	return out, nil
}

// Person пока не реализован: персоны на сайте не разбираются.
func (p *Provider) Person(ctx context.Context, id string) (*models.Person, error) {
	return &models.Person{}, nil
}

// fetchListing возвращает карточки и число страниц листинга с кэшем на 15 минут.
func (p *Provider) fetchListing(ctx context.Context, slug string, page int) ([]Card, int, error) {
	key := slug + "|" + strconv.Itoa(page)
	p.mu.RLock()
	e, ok := p.cache[key]
	p.mu.RUnlock()
	if ok && time.Since(e.fetched) < listingTTL {
		return e.cards, e.totalPages, nil
	}
	body, err := p.c.Get(ctx, listingURL(slug, page))
	if err != nil {
		return nil, 0, err
	}
	e = listingEntry{cards: ParseCards(body), totalPages: ParseTotalPages(body), fetched: time.Now()}
	p.cachePut(key, e)
	return e.cards, e.totalPages, nil
}

func listingURL(slug string, page int) string {
	if page <= 1 {
		return "/" + slug + "/"
	}
	return fmt.Sprintf("/%s/page/%d/", slug, page)
}

// cachePut кладёт страницу в кэш; при переполнении удаляется самая старая.
func (p *Provider) cachePut(key string, e listingEntry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cache == nil {
		p.cache = map[string]listingEntry{}
	}
	p.cache[key] = e
	for len(p.cache) > listingCacheMax {
		oldest := ""
		var oldestAt time.Time
		first := true
		for k, v := range p.cache {
			if first || v.fetched.Before(oldestAt) {
				oldest, oldestAt, first = k, v.fetched, false
			}
		}
		delete(p.cache, oldest)
	}
}

// countrySlug возвращает slug страницы листинга, если в запросе ровно одна
// известная страна; иначе пустую строку.
func countrySlug(names []string) string {
	if len(names) != 1 {
		return ""
	}
	for _, c := range countries {
		if strings.EqualFold(c.name, names[0]) {
			return c.slug
		}
	}
	return ""
}

// keepCards оставляет карточки, проходящие фильтр запроса.
func keepCards(cards []Card, q models.DiscoverQuery, countryFilter []string) []Card {
	var out []Card
	for _, c := range cards {
		if keepCard(c, q, countryFilter) {
			out = append(out, c)
		}
	}
	return out
}

func keepCard(c Card, q models.DiscoverQuery, countryFilter []string) bool {
	if q.Kind == "movie" {
		return false // сайт только сериалы
	}
	if q.YearFrom > 0 && c.Year < q.YearFrom {
		return false
	}
	if q.YearTo > 0 && c.Year > q.YearTo {
		return false
	}
	if len(q.Genres) > 0 && !cardHasGenre(c, q.Genres) {
		return false
	}
	if countryFilter != nil && !cardInCountries(c, countryFilter) {
		return false
	}
	return true
}

func cardHasGenre(c Card, ids []int) bool {
	for _, id := range ids {
		if id < 1 || id > len(genreNames) {
			continue
		}
		name := genreNames[id-1]
		for _, g := range c.Genres {
			if strings.EqualFold(g, name) {
				return true
			}
		}
	}
	return false
}

func cardInCountries(c Card, names []string) bool {
	for _, want := range names {
		if strings.EqualFold(strings.TrimSpace(c.Country), want) {
			return true
		}
	}
	return false
}

// genreID возвращает ID жанра справочника по имени или 0, если жанр неизвестен.
func genreID(name string) int {
	for i, g := range genreNames {
		if strings.EqualFold(g, name) {
			return i + 1
		}
	}
	return 0
}

var ruMonths = map[string]string{
	"января": "01", "февраля": "02", "марта": "03", "апреля": "04",
	"мая": "05", "июня": "06", "июля": "07", "августа": "08",
	"сентября": "09", "октября": "10", "ноября": "11", "декабря": "12",
}

// parseSiteDate переводит «5 декабря 2026» в «2026-12-05»; иначе пустую строку.
func parseSiteDate(raw string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(raw)))
	if len(fields) != 3 {
		return ""
	}
	day, err := strconv.Atoi(fields[0])
	if err != nil || day < 1 || day > 31 {
		return ""
	}
	month, ok := ruMonths[fields[1]]
	if !ok {
		return ""
	}
	year, err := strconv.Atoi(fields[2])
	if err != nil || year < 1900 || year > 2100 {
		return ""
	}
	return fmt.Sprintf("%04d-%s-%02d", year, month, day)
}

// cardToTitle превращает карточку листинга в модель Title.
func cardToTitle(c Card) models.Title {
	t := models.Title{
		ID:           c.ID,
		Provider:     providerID,
		Name:         strings.TrimSpace(nameYearTailRe.ReplaceAllString(c.Name, "")),
		Overview:     c.Overview,
		PosterPath:   c.Poster,
		BackdropPath: c.Poster,
		FirstAirDate: parseSiteDate(c.Premiere),
		Year:         c.Year,
		VoteAverage:  c.Rating,
		VoteCount:    c.Votes,
		Kind:         "series",
	}
	if c.Country != "" {
		t.Countries = []string{c.Country}
	}
	for _, g := range c.Genres {
		if id := genreID(g); id > 0 {
			t.Genres = append(t.Genres, models.Genre{ID: id, Name: g})
		}
	}
	return t
}
