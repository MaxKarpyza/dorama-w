package adrama

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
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
}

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

func NewProvider(c *Client) *Provider { return &Provider{c: c} }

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

func (p *Provider) Search(ctx context.Context, query string, page int) (models.Page, error) {
	data, err := p.c.Search(ctx, query, page)
	if err != nil {
		return models.Page{}, err
	}
	return toPage(data), nil
}

func (p *Provider) Discover(ctx context.Context, q models.DiscoverQuery) (models.Page, error) {
	f, err := p.filtersCached(ctx)
	if err != nil {
		return models.Page{}, err
	}
	lp := ListParams{Page: q.Page, PerPage: 30, Sort: q.Sort, Query: q.Query,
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
	if len(lp.Countries) > 1 {
		return p.discoverMulti(ctx, lp)
	}
	data, err := p.c.Releases(ctx, lp)
	if err != nil {
		return models.Page{}, err
	}
	return toPage(data), nil
}

// discoverMulti merges one request per country: /releases accepts only a
// single country_id. For sorts the server ranking is reproduced locally, so a
// merged page N keeps the same global order; for the rest the page is built
// from each country's own page block.
func (p *Provider) discoverMulti(ctx context.Context, lp ListParams) (models.Page, error) {
	perPage := max(lp.PerPage, 1)
	page := max(lp.Page, 1)
	rank, asc := sortRanking(lp.Sort)
	var items []ReleaseBrief
	total := 0
	pages := 1
	if rank == nil {
		// No comparable ranking: keep each country's page block in order.
		for _, cn := range lp.Countries {
			one := lp
			one.Countries = []string{cn}
			data, err := p.c.Releases(ctx, one)
			if err != nil {
				return models.Page{}, err
			}
			items = append(items, data.Items...)
			total += data.Total
			if n := (data.Total + perPage - 1) / perPage; n > pages {
				pages = n
			}
		}
	} else {
		// A merged page needs the same global rank window from every country.
		for pg := 1; pg <= page; pg++ {
			for _, cn := range lp.Countries {
				one := lp
				one.Countries = []string{cn}
				one.Page = pg
				data, err := p.c.Releases(ctx, one)
				if err != nil {
					return models.Page{}, err
				}
				items = append(items, data.Items...)
				if pg == 1 {
					total += data.Total
				}
			}
		}
		pages = (total + perPage - 1) / perPage
		sort.SliceStable(items, func(i, j int) bool {
			if asc {
				return rank(items[i]) < rank(items[j])
			}
			return rank(items[i]) > rank(items[j])
		})
	}
	items = dedupeReleases(items)
	start := (page - 1) * perPage
	if start > len(items) {
		start = len(items)
	}
	end := min(start+perPage, len(items))
	out := models.Page{
		Page: page, TotalPages: max(pages, 1), TotalResults: total,
		Items: make([]models.Title, 0, end-start),
	}
	for _, it := range items[start:end] {
		out.Items = append(out.Items, it.Title())
	}
	return out, nil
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

func (p *Provider) EpisodeTranslations(ctx context.Context, episodeID int) ([]models.Translation, error) {	tr, err := p.c.EpisodeTranslations(ctx, episodeID)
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

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

var _ = url.Values{}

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
