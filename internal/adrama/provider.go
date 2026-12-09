package adrama

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"doramaw/internal/models"
)

// Provider implements catalog.Provider on top of the ADrama API.
type Provider struct {
	c *Client

	mu      sync.Mutex
	filters *filters
	at      time.Time

	// releases и searchPage читают по одной странице выдач; тесты подменяют
	// их фикстурами.
	releases   func(ctx context.Context, p ListParams) (PageData, error)
	searchPage func(ctx context.Context, query string, page int) (PageData, error)

	// pages — сырые страницы плотных выдач (см. discoverMerged): каждая
	// следующая страница перечитывает все предыдущие, поэтому они держатся
	// в памяти четверть часа (pageMemoTTL).
	pagesMu sync.Mutex
	pages   map[string]pageMemo
}

type pageMemo struct {
	at   time.Time
	data PageData
}

const (
	// pageMemoTTL держит сырые страницы плотных выдач четверть часа: каждая
	// следующая страница листинга перечитывает все предыдущие, и при коротком
	// TTL пользователь, листающий медленнее минуты, каждый раз тянул бы всю
	// выдачу с первой страницы по сети — подгрузка у конца списка растягивалась
	// до десятков секунд. Настройка «Обновить» в каталоге вычищает листинги
	// принудительно, поэтому долгий TTL не мешает свежести.
	pageMemoTTL   = 15 * time.Minute
	pageMemoLimit = 600
	// fetchWorkers caps how many listing requests are in flight at once.
	fetchWorkers = 4
)

type filterEntry struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// sortEntry has a string id ("date_updated"), unlike the numeric filter ids.
type sortEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

type filters struct {
	Genres    []filterEntry `json:"genres"`
	Countries []filterEntry `json:"countries"`
	Years     []int         `json:"years"`
	Statuses  []filterEntry `json:"statuses"`
	Sorts     []sortEntry   `json:"sort_options"`
}

func NewProvider(c *Client) *Provider {
	return &Provider{c: c, releases: c.Releases, searchPage: c.Search}
}

func (p *Provider) ID() string   { return "adrama" }
func (p *Provider) Name() string { return "ADrama" }

func (p *Provider) filtersCached(ctx context.Context) (*filters, error) {
	p.mu.Lock()
	if p.filters != nil && time.Since(p.at) < time.Hour {
		f := p.filters
		p.mu.Unlock()
		return f, nil
	}
	p.mu.Unlock()

	raw, err := p.c.PublicConfig(ctx)
	if err != nil {
		return nil, err
	}
	var wrapper struct {
		Config struct {
			Filters *filters `json:"filters"`
		} `json:"config"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil, err
	}
	f := wrapper.Config.Filters
	if f == nil {
		f = &filters{}
	}
	p.mu.Lock()
	p.filters, p.at = f, time.Now()
	p.mu.Unlock()
	return f, nil
}

func (p *Provider) Home(ctx context.Context) ([]models.HomeSection, error) {
	sections, err := p.c.Home(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]models.HomeSection, 0, len(sections))
	for _, s := range sections {
		if s.Type != "releases" || len(s.Items) == 0 {
			continue
		}
		kind := "poster"
		if s.Orientation == "h" {
			kind = "wide"
		}
		items := make([]models.Title, 0, len(s.Items))
		for _, it := range s.Items {
			items = append(items, it.Title())
		}
		out = append(out, models.HomeSection{ID: s.ID, Title: s.Title, Kind: kind, Items: items})
	}
	return out, nil
}

// Search returns one page of the catalog search. With includeAdult off the
// stream is cut into dense pages after the 18+ titles are dropped, the same
// way discoverMerged does for listings.
func (p *Provider) Search(ctx context.Context, query string, page int, includeAdult bool) (models.Page, error) {
	page = max(page, 1)
	if includeAdult {
		data, err := p.searchPage(ctx, query, page)
		if err != nil {
			return models.Page{}, err
		}
		return toPage(data), nil
	}
	return p.searchStream(ctx, query, page, func(it ReleaseBrief) bool { return it.Restrict < 18 })
}

// searchStream builds one page of search results: raw pages are read starting
// from the first until the stream passing keep() is long enough for the
// requested page or the results run out; the page window is cut out of the
// filtered stream (dense pages — no duplicates and no gaps). The page size is
// set by the server and is known only from the first page.
func (p *Provider) searchStream(ctx context.Context, query string, page int, keep func(ReleaseBrief) bool) (models.Page, error) {
	page = max(page, 1)
	fetch := func(ctx context.Context, pg int) (PageData, error) {
		return p.memoPage(ctx, "s|"+query+"|"+strconv.Itoa(pg), func() (PageData, error) { return p.searchPage(ctx, query, pg) })
	}
	first, err := fetch(ctx, 1)
	if err != nil {
		return models.Page{}, err
	}
	// Размер страницы поиска задаёт сервер: он известен только из первой.
	perPage := max(len(first.Items), 1)
	rawPages := 0
	if first.Total > 0 {
		rawPages = (first.Total + perPage - 1) / perPage
	}
	items := append([]ReleaseBrief(nil), first.Items...)
	kept := 0
	for _, it := range first.Items {
		if keep(it) {
			kept++
		}
	}
	// Сырые страницы читаются, пока отфильтрованного потока не хватит на
	// запрошенную страницу или не кончится выдача.
	for next := 2; kept < page*perPage && len(first.Items) > 0; {
		batch := min(max((page*perPage-kept-1)/perPage+2, 1), fetchWorkers)
		if rawPages > 0 {
			batch = min(batch, rawPages-next+1)
		}
		if batch <= 0 {
			break
		}
		rest, err := fetchMany(ctx, batch, func(ctx context.Context, i int) (PageData, error) { return fetch(ctx, next+i) })
		if err != nil {
			return models.Page{}, err
		}
		for _, data := range rest {
			items = append(items, data.Items...)
			for _, it := range data.Items {
				if keep(it) {
					kept++
				}
			}
		}
		next += batch
		if allEmpty(rest) {
			break
		}
	}
	rawRead := len(items)
	keptItems := items[:0]
	for _, it := range items {
		if keep(it) {
			keptItems = append(keptItems, it)
		}
	}
	start := min((page-1)*perPage, len(keptItems))
	end := min(start+perPage, len(keptItems))
	pages := page
	if first.Total > 0 {
		pages = filteredPages(first.Total, rawRead, len(keptItems), perPage, page)
	} else if end < len(keptItems) {
		pages = page + 1
	}
	return cutPage(keptItems, start, end, models.Page{Page: page, TotalPages: pages, TotalResults: first.Total}), nil
}

func (p *Provider) Discover(ctx context.Context, q models.DiscoverQuery) (models.Page, error) {
	if query := strings.TrimSpace(q.Query); query != "" {
		return p.discoverSearch(ctx, q, query)
	}
	f, err := p.filtersCached(ctx)
	if err != nil {
		return models.Page{}, err
	}
	// Запрос с названием обработан выше: здесь q.Query пустой или пробельный,
	// поэтому key в ListParams не уходит.
	lp := ListParams{Page: q.Page, PerPage: 30, Sort: q.Sort,
		YearFrom: q.YearFrom, YearTo: q.YearTo}
	if lp.Sort == "" {
		lp.Sort = "date_updated"
	}
	for _, gid := range q.Genres {
		lp.Genres = append(lp.Genres, strconv.Itoa(gid))
	}
	for _, name := range q.Countries {
		for _, c := range f.Countries {
			if c.Name == name {
				lp.Countries = append(lp.Countries, strconv.Itoa(c.ID))
				break
			}
		}
	}
	switch q.Kind {
	case "movie":
		k := 0
		lp.Kind = &k
	case "series":
		k := 1
		lp.Kind = &k
	case "miniseries":
		k := 2
		lp.Kind = &k
	}
	for _, id := range q.Tags {
		lp.Tags = append(lp.Tags, strconv.Itoa(id))
	}
	if len(lp.Countries) > 1 || !q.IncludeAdult {
		return p.discoverMerged(ctx, lp, !q.IncludeAdult)
	}
	data, err := p.releases(ctx, lp)
	if err != nil {
		return models.Page{}, err
	}
	return toPage(data), nil
}

// discoverSearch builds a catalog listing with a name query. The server's
// /releases ignores the key parameter — search lives on /releases/search,
// which accepts only key and page — so the rest of the filters (country,
// genre, year, kind, 18+) are applied locally to the raw stream and the page
// is cut out of the filtered stream. Sort does not apply to search: results
// come in the server's relevance order. Tags (BL) are not present in the
// listing, so that filter does not apply to search either.
func (p *Provider) discoverSearch(ctx context.Context, q models.DiscoverQuery, query string) (models.Page, error) {
	f, err := p.filtersCached(ctx)
	if err != nil {
		return models.Page{}, err
	}
	return p.searchStream(ctx, query, q.Page, searchKeep(q, f))
}

// searchKeep builds the predicate of the filters a search answer can check:
// country and genre by name (genre names in the listing are lowercase, the
// config's are not, so the comparison folds the case), kind and year by
// value, 18+ by the restriction. A title with an unknown year is dropped
// when a year range is set — the range cannot be checked for it.
func searchKeep(q models.DiscoverQuery, f *filters) func(ReleaseBrief) bool {
	countries := make(map[string]struct{}, len(q.Countries))
	for _, c := range q.Countries {
		countries[strings.ToLower(c)] = struct{}{}
	}
	genres := make(map[string]struct{}, len(q.Genres))
	for _, gid := range q.Genres {
		for _, g := range f.Genres {
			if g.ID == gid {
				genres[strings.ToLower(g.Name)] = struct{}{}
				break
			}
		}
	}
	var kind int
	hasKind := false
	switch q.Kind {
	case "movie":
		kind, hasKind = 0, true
	case "series":
		kind, hasKind = 1, true
	case "miniseries":
		kind, hasKind = 2, true
	}
	hideAdult := !q.IncludeAdult
	return func(it ReleaseBrief) bool {
		if hideAdult && it.Restrict >= 18 {
			return false
		}
		if hasKind && it.Kind != kind {
			return false
		}
		if len(countries) > 0 && !intersectFold(it.Countries, countries) {
			return false
		}
		if len(genres) > 0 && !intersectFold(it.Genres, genres) {
			return false
		}
		year := it.Year
		if year == 0 && len(it.ReleaseDate) >= 4 {
			year = atoi4(it.ReleaseDate)
		}
		if q.YearFrom > 0 && (year == 0 || year < q.YearFrom) {
			return false
		}
		if q.YearTo > 0 && (year == 0 || year > q.YearTo) {
			return false
		}
		return true
	}
}

// intersectFold reports whether any of the names is in a set built from
// lowercased names.
func intersectFold(names []string, set map[string]struct{}) bool {
	for _, n := range names {
		if _, ok := set[strings.ToLower(n)]; ok {
			return true
		}
	}
	return false
}

// discoverMerged builds one page out of a /releases request per country: the
// server accepts a single country_id. The requests run in parallel and are
// merged in the order the countries were selected.
//
// For comparable sorts (sortRanking) the server ranking is reproduced locally
// over pages 1..N, so merged page N keeps the global order. With hideAdult raw
// pages are read on until the filtered stream is long enough for any sort:
// 18+ titles are dropped before the page is cut, so pages stay dense — no
// duplicates and no gaps — at the price of rereading the earlier raw pages
// (they sit in a one-minute memo). Without either, every country contributes
// its own page block.
//
// The cut is made after duplicates (and, with the filter, hidden releases) are
// gone, so raw pages are read on until the requested window is actually full:
// otherwise a title listed under several selected countries would leave the
// tail pages short.
func (p *Provider) discoverMerged(ctx context.Context, lp ListParams, hideAdult bool) (models.Page, error) {
	perPage := max(lp.PerPage, 1)
	page := max(lp.Page, 1)
	countries := lp.Countries
	if len(countries) == 0 {
		countries = []string{""}
	}
	rank, asc := sortRanking(lp.Sort)
	// Размер merged-страницы — по perPage элементов на каждую страну.
	size := perPage * len(countries)

	// pages holds the raw pages in stream order: page by page, country by
	// country; pageNos keeps the page number of each entry.
	var pages []PageData
	var pageNos []int
	load := func(from, to int) error {
		var jobs []ListParams
		for pg := from; pg <= to; pg++ {
			for _, cn := range countries {
				one := lp
				one.Page = pg
				one.Countries = nil
				if cn != "" {
					one.Countries = []string{cn}
				}
				jobs = append(jobs, one)
			}
		}
		got, err := fetchMany(ctx, len(jobs), func(ctx context.Context, i int) (PageData, error) { return p.fetchPage(ctx, jobs[i], hideAdult) })
		if err != nil {
			return err
		}
		for i, data := range got {
			pages = append(pages, data)
			pageNos = append(pageNos, jobs[i].Page)
		}
		return nil
	}
	merge := func() []ReleaseBrief {
		var all []ReleaseBrief
		for _, data := range pages {
			all = append(all, data.Items...)
		}
		if rank != nil {
			sort.SliceStable(all, func(i, j int) bool {
				if asc {
					return rank(all[i]) < rank(all[j])
				}
				return rank(all[i]) > rank(all[j])
			})
		}
		all = dedupeReleases(all)
		if hideAdult {
			all = hideAdultReleases(all)
		}
		return all
	}

	ranked := rank != nil || hideAdult
	var items []ReleaseBrief
	if !ranked {
		// No comparable ranking: keep each country's page block in order.
		if err := load(page, page); err != nil {
			return models.Page{}, err
		}
		for _, data := range pages {
			items = append(items, data.Items...)
		}
		items = dedupeReleases(items)
	} else {
		need := page * size
		rawPages, next := 0, 1
		for {
			batch := min(max(page, 1), fetchWorkers)
			if hideAdult {
				// Оценка с запасом: доля 18+ и дублей заранее неизвестна.
				batch = min(max((page*size-1)/size+2, 1), fetchWorkers)
			}
			if rawPages > 0 {
				batch = min(batch, rawPages-next+1)
				if batch <= 0 {
					break
				}
			}
			if err := load(next, next+batch-1); err != nil {
				return models.Page{}, err
			}
			for _, data := range pages {
				if data.Page == 1 && data.Total > 0 {
					if n := (data.Total + perPage - 1) / perPage; n > rawPages {
						rawPages = n
					}
				}
			}
			next += batch
			items = merge()
			if len(items) >= need || rawPages > 0 && next > rawPages ||
				allEmpty(pages[len(pages)-batch*len(countries):]) {
				break
			}
		}
	}

	total, rawRead := 0, 0
	for i, data := range pages {
		rawRead += len(data.Items)
		if pageNos[i] == 1 {
			total += data.Total
		}
	}
	last := 1
	switch {
	case hideAdult:
		last = filteredPages(total, rawRead, len(items), size, page)
	case ranked:
		if total > 0 && rawRead >= total {
			// Прочитана вся выдача: количество уникальных тайтлов точное.
			last = (len(items) + size - 1) / size
		} else {
			last = (total + size - 1) / size
		}
	default:
		for _, data := range pages {
			if n := (data.Total + perPage - 1) / perPage; n > last {
				last = n
			}
		}
		last = max((total+size-1)/size, last)
	}
	start := min((page-1)*size, len(items))
	end := min(start+size, len(items))
	// В руках уже есть элементы за границей окна — следующая страница точно есть.
	if end < len(items) {
		last = max(last, page+1)
	}
	return cutPage(items, start, end, models.Page{Page: page, TotalPages: max(last, 1), TotalResults: total}), nil
}

// filteredPages estimates how many pages a stream keeps after titles are
// dropped locally (18+) or counted once (duplicates between countries). The
// server total counts every release, so the share kept in the loaded window
// scales it; a stream not read to the end may still have a next page.
func filteredPages(total, rawRead, kept, size, page int) int {
	if total <= 0 || rawRead <= 0 || size <= 0 {
		return max(page, 1)
	}
	pages := (total*kept + rawRead*size - 1) / (rawRead * size)
	if rawRead < total && pages <= page {
		pages = page + 1
	}
	return max(pages, page)
}

// cutPage converts items[start:end] into a page with a non-nil item list.
func cutPage(items []ReleaseBrief, start, end int, page models.Page) models.Page {
	page.Items = make([]models.Title, 0, end-start)
	for _, it := range items[start:end] {
		page.Items = append(page.Items, it.Title())
	}
	return page
}

// hideAdultReleases removes the 18+ releases in place.
func hideAdultReleases(items []ReleaseBrief) []ReleaseBrief {
	out := items[:0]
	for _, it := range items {
		if it.Restrict < 18 {
			out = append(out, it)
		}
	}
	return out
}

func allEmpty(pages []PageData) bool {
	for _, data := range pages {
		if len(data.Items) > 0 {
			return false
		}
	}
	return true
}

// fetchPage reads one listing page, through the memo when it is in use.
func (p *Provider) fetchPage(ctx context.Context, lp ListParams, memo bool) (PageData, error) {
	if !memo {
		return p.releases(ctx, lp)
	}
	key := "r|" + strings.Join(lp.Countries, ",") + "|" + lp.values().Encode()
	return p.memoPage(ctx, key, func() (PageData, error) { return p.releases(ctx, lp) })
}

// memoPage returns a page from the short in-memory memo or loads it with load.
func (p *Provider) memoPage(ctx context.Context, key string, load func() (PageData, error)) (PageData, error) {
	now := time.Now()
	p.pagesMu.Lock()
	if e, ok := p.pages[key]; ok && now.Sub(e.at) < pageMemoTTL {
		p.pagesMu.Unlock()
		return e.data, nil
	}
	p.pagesMu.Unlock()
	data, err := load()
	if err != nil {
		return PageData{}, err
	}
	p.pagesMu.Lock()
	if len(p.pages) >= pageMemoLimit {
		for k, e := range p.pages {
			if now.Sub(e.at) >= pageMemoTTL {
				delete(p.pages, k)
			}
		}
		if len(p.pages) >= pageMemoLimit {
			p.pages = nil
		}
	}
	if p.pages == nil {
		p.pages = map[string]pageMemo{}
	}
	p.pages[key] = pageMemo{at: now, data: data}
	p.pagesMu.Unlock()
	return data, nil
}

// fetchMany runs fetch for n jobs concurrently, at most fetchWorkers at a time,
// and returns the results in job order. The first error cancels the rest.
func fetchMany(ctx context.Context, n int, fetch func(ctx context.Context, i int) (PageData, error)) ([]PageData, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := make([]PageData, n)
	errs := make([]error, n)
	sem := make(chan struct{}, fetchWorkers)
	var wg sync.WaitGroup
	var fail sync.Once
	for i := 0; i < n; i++ {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			// Ошибка уже есть у другого запроса: остаток не запускается.
			errs[i] = ctx.Err()
			continue
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			out[i], errs[i] = fetch(ctx, i)
			if errs[i] != nil {
				fail.Do(cancel)
			}
		}(i)
	}
	wg.Wait()
	// Отмены — следствие первой ошибки: возвращается именно она.
	var first, cause error
	for _, err := range errs {
		if err == nil {
			continue
		}
		if first == nil {
			first = err
		}
		if cause == nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			cause = err
		}
	}
	if cause != nil {
		return nil, cause
	}
	return out, first
}

// sortRanking maps a sort id into a comparable rank. nil means the server
// ordering has no locally computable key (popular). asc marks ascending sorts.
func sortRanking(sort string) (rank func(ReleaseBrief) float64, asc bool) {
	switch sort {
	case "date_updated":
		return func(r ReleaseBrief) float64 { return timeRank(r.Updated.At) }, false
	case "release_date":
		return func(r ReleaseBrief) float64 { return timeRank(r.ReleaseDate) }, false
	case "year_new":
		return func(r ReleaseBrief) float64 { return float64(r.Year) }, false
	case "year_old":
		return func(r ReleaseBrief) float64 { return float64(r.Year) }, true
	case "rating":
		return func(r ReleaseBrief) float64 { return r.RatingScore }, false
	}
	return nil, false
}

func timeRank(s string) float64 {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return float64(t.Unix())
		}
	}
	return 0
}

func dedupeReleases(items []ReleaseBrief) []ReleaseBrief {
	seen := make(map[int]struct{}, len(items))
	out := items[:0]
	for _, it := range items {
		if _, ok := seen[it.ID]; ok {
			continue
		}
		seen[it.ID] = struct{}{}
		out = append(out, it)
	}
	return out
}

// appendRelated adds a related release to the "Похожие" list. The server
// repeats the same title in both "similar" and "connected", and "connected"
// sometimes points at the release itself — such entries are skipped.
func appendRelated(list []models.Title, brief ReleaseBrief, selfID int) []models.Title {
	if brief.ID <= 0 || brief.ID == selfID {
		return list
	}
	id := strconv.Itoa(brief.ID)
	for _, t := range list {
		if t.ID == id {
			return list
		}
	}
	return append(list, brief.Title())
}

func (p *Provider) Title(ctx context.Context, providerID string) (*models.TitleDetails, error) {
	id, err := strconv.Atoi(providerID)
	if err != nil {
		return nil, err
	}
	rel, err := p.c.Release(ctx, id)
	if err != nil {
		return nil, err
	}
	t := rel.Summary.Title()
	d := &models.TitleDetails{Title: t, ExternalIDs: map[string]string{}}
	// Полноразмерный постер: в списках приходит уменьшенный (360×640),
	// оригинал (900×1630) лежит в posters_originals.
	d.PosterLarge = t.PosterPath
	if len(rel.Details.Media.PostersOriginals) > 0 {
		d.PosterLarge = rel.Details.Media.PostersOriginals[0]
	} else if len(rel.Details.Media.Posters) > 0 {
		d.PosterLarge = rel.Details.Media.Posters[0]
	}
	if rel.Details.Description != nil {
		d.Overview = *rel.Details.Description
	}
	// Кадры релиза: сервер отдаёт галерею (backdrop + stills) отдельно от
	// постера. Первый backdrop годится для широкой шапки карточки.
	d.Gallery = rel.Details.Media.Gallery
	d.GalleryLarge = rel.Details.Media.GalleryOriginals
	for _, shot := range d.Gallery {
		if strings.Contains(shot, "/backdrop/") {
			d.BackdropPath = shot
			break
		}
	}
	if d.BackdropPath == "" && len(d.Gallery) > 0 {
		d.BackdropPath = d.Gallery[0]
	}
	d.ContentRating = ""
	d.Runtime = rel.Summary.Runtime
	d.Schedule = scheduleFrom(rel.Details.Schedule, rel.Details.Episodes)
	// В списочных ответах голосов нет (всегда 0); точная пара — в details.rating.
	if rel.Details.Rating.Votes > 0 || rel.Details.Rating.Score > 0 {
		d.VoteCount = rel.Details.Rating.Votes
		if rel.Details.Rating.Score > 0 {
			d.VoteAverage = rel.Details.Rating.Score
		}
	}
	for _, s := range rel.Details.Staff.Cast.Main {
		d.Cast = append(d.Cast, models.CastMember{
			ID: strconv.Itoa(s.ID), Name: s.Name, Character: deref(s.RoleName), ProfilePath: s.Photo,
		})
	}
	for _, s := range rel.Similar.Similar {
		d.Similar = appendRelated(d.Similar, s.Release, rel.Summary.ID)
	}
	for _, s := range rel.Similar.Connected {
		d.Similar = appendRelated(d.Similar, s.Release, rel.Summary.ID)
	}
	if len(rel.Trailers) > 0 {
		d.TrailerURL = rel.Trailers[0].URL
	}
	for _, s := range rel.Details.Episodes {
		d.SeasonList = append(d.SeasonList, models.SeasonSummary{
			Season: s.Number, Name: s.Title, EpisodeCount: len(s.Episodes),
		})
	}
	if len(d.SeasonList) == 0 {
		// The release endpoint often comes back with episodes:null; the
		// dedicated episodes endpoint still returns the season list.
		if data, err := p.c.ReleaseEpisodes(ctx, id); err == nil {
			for _, s := range data.Seasons {
				d.SeasonList = append(d.SeasonList, models.SeasonSummary{
					Season: s.Number, Name: s.Title, EpisodeCount: len(s.Episodes),
				})
			}
		}
	}
	if len(d.SeasonList) == 0 && rel.Summary.Kind == 0 {
		// Фильм: видео живёт в переводах релиза, синтезируем «серию».
		d.SeasonList = append(d.SeasonList, models.SeasonSummary{
			Season: 1, Name: "Фильм", EpisodeCount: 1,
		})
	}
	tr, err := p.c.ReleaseTranslations(ctx, id)
	if err == nil {
		for _, x := range tr {
			d.Translations = append(d.Translations, models.Translation{ID: x.ID, Title: x.Title, Type: x.Type})
		}
	}
	if d.Cast == nil {
		d.Cast = []models.CastMember{}
	}
	if d.Similar == nil {
		d.Similar = []models.Title{}
	}
	if d.Translations == nil {
		d.Translations = []models.Translation{}
	}
	return d, nil
}

// Tracks returns the release-level dubs and subtitle tracks. The list grows
// as the site adds translations, so it is never cached for long.
func (p *Provider) Tracks(ctx context.Context, providerID string) ([]models.Translation, error) {
	id, err := strconv.Atoi(providerID)
	if err != nil {
		return nil, err
	}
	tr, err := p.c.ReleaseTranslations(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]models.Translation, 0, len(tr))
	for _, t := range tr {
		out = append(out, models.Translation{ID: t.ID, Title: t.Title, Type: t.Type})
	}
	return out, nil
}

// Seasons returns the season list of a release with the episode count of
// every season. New episodes change those counts, so the list is fetched live.
func (p *Provider) Seasons(ctx context.Context, providerID string) ([]models.SeasonSummary, error) {
	id, err := strconv.Atoi(providerID)
	if err != nil {
		return nil, err
	}
	data, err := p.c.ReleaseEpisodes(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]models.SeasonSummary, 0, len(data.Seasons))
	for _, s := range data.Seasons {
		out = append(out, models.SeasonSummary{
			Season: s.Number, Name: s.Title, EpisodeCount: len(s.Episodes),
		})
	}
	return out, nil
}

func (p *Provider) Season(ctx context.Context, providerID string, season int) (*models.Season, error) {
	id, err := strconv.Atoi(providerID)
	if err != nil {
		return nil, err
	}
	data, err := p.c.ReleaseEpisodes(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &models.Season{Season: season}
	for _, s := range data.Seasons {
		if season > 0 && s.Number != season {
			continue
		}
		if out.Name == "" {
			out.Name = s.Title
			if out.Season <= 0 {
				out.Season = s.Number
			}
		}
		for _, e := range s.Episodes {
			out.Episodes = append(out.Episodes, models.Episode{
				ID: strconv.Itoa(e.ID), Season: s.Number, Number: e.Number,
				Name: e.Title, StillPath: e.Preview, Types: e.TranslationType,
			})
		}
		// Сезон <= 0 — запрос всех сезонов разом.
		if season > 0 {
			break
		}
	}
	if out.Episodes == nil {
		out.Episodes = []models.Episode{}
		// Фильмы приходят без списка серий: источник видео живёт прямо в
		// переводах релиза. Отдаём одну синтетическую «серию» (ID 0), чтобы
		// плеер и загрузки работали через обычный путь.
		if rel, err := p.c.Release(ctx, id); err == nil && rel.Summary.Kind == 0 {
			out.Season = 1
			if season <= 0 || season == 1 {
				out.Episodes = append(out.Episodes, models.Episode{
					ID: "0", Season: 1, Number: 1, Name: "Фильм",
				})
			}
		}
	}
	return out, nil
}

func (p *Provider) Person(ctx context.Context, providerID string) (*models.Person, error) {
	id, err := strconv.Atoi(providerID)
	if err != nil {
		return nil, err
	}
	person, err := p.c.Person(ctx, id)
	if err != nil {
		return nil, err
	}
	pd := person.Person
	out := &models.Person{ID: providerID, Name: pd.Name, Biography: pd.Biography,
		Birthday: pd.Birthday, Deathday: pd.Deathday, PlaceOfBirth: pd.BornPlace,
		ProfilePath: pd.Photo}
	for _, group := range person.Filmography {
		for _, entry := range group.Entries {
			out.KnownFor = append(out.KnownFor, entry.Release.Title())
		}
	}
	if out.KnownFor == nil {
		out.KnownFor = []models.Title{}
	}
	return out, nil
}

func (p *Provider) Genres(ctx context.Context) ([]models.Genre, error) {
	f, err := p.filtersCached(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]models.Genre, 0, len(f.Genres))
	for _, g := range f.Genres {
		out = append(out, models.Genre{ID: g.ID, Name: g.Name})
	}
	return out, nil
}

// Countries exposes the server filter list for the UI.
func (p *Provider) Countries(ctx context.Context) ([]models.Genre, error) {
	f, err := p.filtersCached(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]models.Genre, 0, len(f.Countries))
	for _, c := range f.Countries {
		out = append(out, models.Genre{ID: c.ID, Name: c.Name})
	}
	return out, nil
}

// Tags returns tags of one group (e.g. "romance").
func (p *Provider) Tags(ctx context.Context, group string) ([]models.Tag, error) {
	list, err := p.c.Tags(ctx, group)
	if err != nil {
		return nil, err
	}
	out := make([]models.Tag, 0, len(list))
	for _, t := range list {
		out = append(out, models.Tag{ID: t.ID, Name: t.Name, Group: t.Group})
	}
	return out, nil
}

// Sorts exposes the server's sort options in its own order.
func (p *Provider) Sorts(ctx context.Context) ([]models.SortOption, error) {
	f, err := p.filtersCached(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]models.SortOption, 0, len(f.Sorts))
	for _, s := range f.Sorts {
		out = append(out, models.SortOption{ID: s.ID, Name: s.Name, Default: s.Default})
	}
	return out, nil
}

// DefaultSort returns the server's default sort id.
func (p *Provider) DefaultSort(ctx context.Context) string {
	f, err := p.filtersCached(ctx)
	if err != nil {
		return "date_updated"
	}
	for _, s := range f.Sorts {
		if s.Default {
			return s.ID
		}
	}
	if len(f.Sorts) > 0 {
		return f.Sorts[0].ID
	}
	return "date_updated"
}

// YearRange returns the years the server knows about, descending.
func (p *Provider) YearRange(ctx context.Context) ([]int, error) {
	f, err := p.filtersCached(ctx)
	if err != nil {
		return nil, err
	}
	return f.Years, nil
}

// ReleaseSources returns release-level translations with usable sources —
// movies keep their video links there instead of per-episode ones.
func (p *Provider) ReleaseSources(ctx context.Context, providerID string) ([]models.Translation, error) {
	id, err := strconv.Atoi(providerID)
	if err != nil {
		return nil, err
	}
	tr, err := p.c.ReleaseTranslations(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]models.Translation, 0, len(tr))
	for _, t := range tr {
		m := models.Translation{ID: t.ID, Title: t.Title, Type: t.Type}
		for _, s := range t.Sources {
			if !s.Downloadable || s.URL == "" {
				continue
			}
			m.Sources = append(m.Sources, models.TranslationSource{
				SourceID: s.SourceID, SourceName: s.SourceTitle, URL: s.URL,
				LinkID: s.LinkID, EpisodeID: s.EpisodeID, Downloadable: s.Downloadable,
				Priority: s.AutoSelectPriority,
			})
		}
		if len(m.Sources) > 0 {
			out = append(out, m)
		}
	}
	return out, nil
}

func (p *Provider) EpisodeTranslations(ctx context.Context, episodeID int) ([]models.Translation, error) {
	tr, err := p.c.EpisodeTranslations(ctx, episodeID)
	if err != nil {
		return nil, err
	}
	out := make([]models.Translation, 0, len(tr))
	for _, t := range tr {
		m := models.Translation{ID: t.ID, Title: t.Title, Type: t.Type}
		for _, s := range t.Sources {
			if !s.Downloadable {
				continue
			}
			m.Sources = append(m.Sources, models.TranslationSource{
				SourceID: s.SourceID, SourceName: s.SourceTitle, URL: s.URL,
				LinkID: s.LinkID, EpisodeID: s.EpisodeID, Downloadable: s.Downloadable,
				Priority: s.AutoSelectPriority,
			})
		}
		out = append(out, m)
	}
	return out, nil
}

func toPage(d PageData) models.Page {
	p := models.Page{Page: d.Page, TotalResults: d.Total, Items: make([]models.Title, 0, len(d.Items))}
	if d.Total > 0 && d.Page > 0 {
		p.TotalPages = (d.Total + len(d.Items) - 1) / max(len(d.Items), 1)
	} else if d.Page > 0 {
		// The server reports totals only on page 1; keep pagination going
		// while the page comes back full.
		if len(d.Items) > 0 {
			p.TotalPages = d.Page + 1
		} else {
			p.TotalPages = d.Page
		}
	}
	for _, it := range d.Items {
		p.Items = append(p.Items, it.Title())
	}
	return p
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// scheduleFrom builds the flat episode air-date list. The dedicated
// details.schedule is preferred; per-episode release dates serve as fallback.
func scheduleFrom(sched []ScheduleSeason, episodes []SeasonEntry) []models.EpisodeAir {
	out := []models.EpisodeAir{}
	add := func(season, episode int, date *string) {
		if date == nil || *date == "" {
			return
		}
		out = append(out, models.EpisodeAir{Season: season, Episode: episode, Date: *date})
	}
	for _, s := range sched {
		for _, e := range s.Episodes {
			add(s.Number, e.Number, e.Release)
		}
	}
	if len(out) == 0 {
		for _, s := range episodes {
			for _, e := range s.Episodes {
				add(s.Number, e.Number, e.Release)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Season != out[j].Season {
			return out[i].Season < out[j].Season
		}
		return out[i].Episode < out[j].Episode
	})
	return out
}
