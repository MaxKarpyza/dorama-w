package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"doramaw/internal/models"
)

const (
	defaultBaseURL   = "https://api.themoviedb.org/3"
	fallbackLanguage = "ru-RU"
	userAgent        = "DoramaW/0.1"
	maxSectionItems  = 18
	pageSize         = 20
)

var (
	defaultCountries = []string{"KR", "CN", "JP", "TW", "TH", "PH", "VN", "ID", "IN", "TR"}
	excludedGenres   = []int{16, 10762, 10763, 10764, 10767, 99}
)

var allowedSorts = map[string]bool{
	"popularity.desc":     true,
	"first_air_date.desc": true,
	"vote_average.desc":   true,
	"vote_count.desc":     true,
}

// Client is a TMDB v3 API client implementing the catalog.Provider contract.
type Client struct {
	token    string
	settings func() models.Settings
	http     *http.Client
	baseURL  string

	genresMu sync.Mutex
	genres   []models.Genre
}

func New(token string, settings func() models.Settings, httpClient *http.Client) *Client {
	return NewWithBaseURL(token, settings, httpClient, defaultBaseURL)
}

func NewWithBaseURL(token string, settings func() models.Settings, httpClient *http.Client, baseURL string) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultBaseURL
	}
	return &Client{
		token:    token,
		settings: settings,
		http:     httpClient,
		baseURL:  strings.TrimRight(baseURL, "/"),
	}
}

func (c *Client) ID() string { return "tmdb" }

func (c *Client) Name() string { return "TMDB" }

// Home builds the start page. Every section is loaded independently: a failing
// section is dropped, the rest are still returned.
func (c *Client) Home(ctx context.Context) ([]models.HomeSection, error) {
	today := time.Now()
	specs := []homeSpec{
		{
			id:       "trending",
			title:    "Сейчас популярно",
			subtitle: "Самые обсуждаемые дорамы",
			kind:     "wide",
			load: func(ctx context.Context) ([]models.Title, error) {
				return c.discoverTitles(ctx, discoverOpts{countries: defaultCountries, sortBy: "popularity.desc"})
			},
		},
		{
			id:       "on-air",
			title:    "Онгоинги",
			subtitle: "Выходят прямо сейчас",
			kind:     "poster",
			load:     c.onTheAir,
		},
		{
			id:       "new",
			title:    "Новинки",
			subtitle: "Свежие премьеры",
			kind:     "poster",
			load: func(ctx context.Context) ([]models.Title, error) {
				return c.discoverTitles(ctx, discoverOpts{
					sortBy:      "first_air_date.desc",
					firstAirGte: today.AddDate(0, 0, -90).Format("2006-01-02"),
				})
			},
		},
		{
			id:       "soon",
			title:    "Скоро",
			subtitle: "Премьеры ближайших месяцев",
			kind:     "poster",
			load: func(ctx context.Context) ([]models.Title, error) {
				return c.discoverTitles(ctx, discoverOpts{
					sortBy:      "popularity.desc",
					firstAirGte: today.Format("2006-01-02"),
					firstAirLte: today.AddDate(0, 0, 120).Format("2006-01-02"),
				})
			},
		},
		{
			id:       "kr",
			title:    "Корея",
			subtitle: "К-дорамы",
			kind:     "poster",
			load: func(ctx context.Context) ([]models.Title, error) {
				return c.discoverTitles(ctx, discoverOpts{countries: []string{"KR"}, sortBy: "popularity.desc"})
			},
		},
		{
			id:       "cn",
			title:    "Китай",
			subtitle: "Китайские сериалы",
			kind:     "poster",
			load: func(ctx context.Context) ([]models.Title, error) {
				return c.discoverTitles(ctx, discoverOpts{countries: []string{"CN"}, sortBy: "popularity.desc"})
			},
		},
		{
			id:       "jp",
			title:    "Япония",
			subtitle: "Японские сериалы",
			kind:     "poster",
			load: func(ctx context.Context) ([]models.Title, error) {
				return c.discoverTitles(ctx, discoverOpts{countries: []string{"JP"}, sortBy: "popularity.desc"})
			},
		},
		{
			id:       "th",
			title:    "Таиланд",
			subtitle: "Тайские сериалы",
			kind:     "poster",
			load: func(ctx context.Context) ([]models.Title, error) {
				return c.discoverTitles(ctx, discoverOpts{countries: []string{"TH"}, sortBy: "popularity.desc"})
			},
		},
		{
			id:       "bl",
			title:    "BL",
			subtitle: "Boys love",
			kind:     "poster",
			load: func(ctx context.Context) ([]models.Title, error) {
				id, err := c.keywordID(ctx, "boys love")
				if err != nil {
					return nil, err
				}
				if id == 0 {
					return nil, nil
				}
				return c.discoverTitles(ctx, discoverOpts{
					countries: defaultCountries,
					keywords:  strconv.Itoa(id),
					sortBy:    "popularity.desc",
				})
			},
		},
	}

	sections := make([]models.HomeSection, len(specs))
	found := make([]bool, len(specs))
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	for i := range specs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			items, err := specs[i].load(ctx)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			items = trimTitles(items, maxSectionItems)
			if len(items) == 0 {
				return
			}
			mu.Lock()
			sections[i] = models.HomeSection{
				ID:       specs[i].id,
				Title:    specs[i].title,
				Subtitle: specs[i].subtitle,
				Kind:     specs[i].kind,
				Items:    items,
			}
			found[i] = true
			mu.Unlock()
		}(i)
	}
	wg.Wait()

	out := make([]models.HomeSection, 0, len(specs))
	for i := range sections {
		if found[i] {
			out = append(out, sections[i])
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func (c *Client) Search(ctx context.Context, query string, page int) (models.Page, error) {
	if page < 1 {
		page = 1
	}
	v := url.Values{}
	v.Set("query", query)
	v.Set("language", c.language())
	v.Set("include_adult", strconv.FormatBool(c.includeAdult()))
	v.Set("page", strconv.Itoa(page))

	var raw pagedTV
	if err := c.get(ctx, "/search/tv", v, &raw); err != nil {
		return models.Page{}, err
	}
	return pageFrom(raw), nil
}

func (c *Client) Discover(ctx context.Context, q models.DiscoverQuery) (models.Page, error) {
	countries := q.Countries
	if len(countries) == 0 {
		countries = defaultCountries
	}
	opts := discoverOpts{
		countries: countries,
		genres:    q.Genres,
		sortBy:    q.Sort,
		page:      q.Page,
	}
	if q.YearFrom > 0 {
		opts.firstAirGte = fmt.Sprintf("%04d-01-01", q.YearFrom)
	}
	if q.YearTo > 0 {
		opts.firstAirLte = fmt.Sprintf("%04d-12-31", q.YearTo)
	}
	if q.IncludeAdult {
		opts.includeAdult = true
	}
	return c.discover(ctx, opts)
}

func (c *Client) Title(ctx context.Context, providerID string) (*models.TitleDetails, error) {
	id, err := numericID(providerID)
	if err != nil {
		return nil, fmt.Errorf("tmdb: title %q: %w", providerID, err)
	}
	path := "/tv/" + id

	v := url.Values{}
	v.Set("language", c.language())
	v.Set("append_to_response", "alternative_titles,content_ratings,credits,external_ids,images,recommendations,similar,videos,watch/providers")

	var raw tvDetails
	if err := c.get(ctx, path, v, &raw); err != nil {
		return nil, err
	}
	if (raw.Overview == "" || raw.Name == "") && !strings.HasPrefix(strings.ToLower(c.language()), "en") {
		v.Set("language", "en-US")
		var fallback tvDetails
		if err := c.get(ctx, path, v, &fallback); err == nil {
			if raw.Overview == "" {
				raw.Overview = fallback.Overview
			}
			if raw.Name == "" {
				raw.Name = fallback.Name
			}
		}
	}
	return c.detailsFrom(raw), nil
}

func (c *Client) detailsFrom(raw tvDetails) *models.TitleDetails {
	d := &models.TitleDetails{Title: toTitle(raw.tvItem)}
	d.Tagline = raw.Tagline
	if len(raw.EpisodeRunTime) > 0 {
		d.Runtime = raw.EpisodeRunTime[0]
	}
	d.Networks = make([]string, 0, len(raw.Networks))
	for _, n := range raw.Networks {
		if n.Name != "" {
			d.Networks = append(d.Networks, n.Name)
		}
	}
	d.Homepage = raw.Homepage
	d.ExternalIDs = map[string]string{}
	if raw.ExternalIDs.ImdbID != "" {
		d.ExternalIDs["imdb_id"] = raw.ExternalIDs.ImdbID
	}
	if raw.ExternalIDs.TvdbID != 0 {
		d.ExternalIDs["tvdb_id"] = strconv.Itoa(raw.ExternalIDs.TvdbID)
	}
	if raw.ExternalIDs.FacebookID != "" {
		d.ExternalIDs["facebook_id"] = raw.ExternalIDs.FacebookID
	}
	if raw.ExternalIDs.InstagramID != "" {
		d.ExternalIDs["instagram_id"] = raw.ExternalIDs.InstagramID
	}
	if raw.ExternalIDs.TwitterID != "" {
		d.ExternalIDs["twitter_id"] = raw.ExternalIDs.TwitterID
	}

	d.SeasonList = make([]models.SeasonSummary, 0, len(raw.Seasons))
	for _, s := range raw.Seasons {
		d.SeasonList = append(d.SeasonList, models.SeasonSummary{
			Season:       s.SeasonNumber,
			Name:         s.Name,
			EpisodeCount: s.EpisodeCount,
			AirDate:      s.AirDate,
			PosterPath:   s.PosterPath,
			Overview:     s.Overview,
		})
	}

	cast := raw.Credits.Cast
	if len(cast) > 20 {
		cast = cast[:20]
	}
	d.Cast = make([]models.CastMember, 0, len(cast))
	for i, m := range cast {
		d.Cast = append(d.Cast, models.CastMember{
			ID:          strconv.Itoa(m.ID),
			Name:        m.Name,
			Character:   m.Character,
			ProfilePath: m.ProfilePath,
			Order:       i,
		})
	}

	d.Similar = titlesFrom(raw.Similar.Results, 12)
	d.Recommendations = titlesFrom(raw.Recommendations.Results, 12)

	for _, vid := range raw.Videos.Results {
		if vid.Type == "Trailer" && vid.Site == "YouTube" && vid.Key != "" {
			d.TrailerURL = "https://www.youtube.com/watch?v=" + vid.Key
			break
		}
	}

	region := regionFor(c.language())
	providers := raw.WatchProviders.Results[region]
	if providers.Link == "" && len(providers.Flatrate) == 0 && len(providers.Free) == 0 &&
		len(providers.Ads) == 0 && len(providers.Rent) == 0 && len(providers.Buy) == 0 {
		providers = raw.WatchProviders.Results["US"]
	}
	d.WatchProviders = watchProviders(providers)

	d.ContentRating = contentRating(raw.ContentRatings.Results, "RU", "US")
	return d
}

func (c *Client) Season(ctx context.Context, providerID string, season int) (*models.Season, error) {
	id, err := numericID(providerID)
	if err != nil {
		return nil, fmt.Errorf("tmdb: season %q: %w", providerID, err)
	}
	if season < 0 {
		return nil, fmt.Errorf("tmdb: season %q: invalid season number %d", providerID, season)
	}
	path := fmt.Sprintf("/tv/%s/season/%d", id, season)

	v := url.Values{}
	v.Set("language", c.language())

	var raw struct {
		Name       string `json:"name"`
		Overview   string `json:"overview"`
		AirDate    string `json:"air_date"`
		PosterPath string `json:"poster_path"`
		Season     int    `json:"season_number"`
		Episodes   []struct {
			SeasonNumber  int    `json:"season_number"`
			EpisodeNumber int    `json:"episode_number"`
			Name          string `json:"name"`
			Overview      string `json:"overview"`
			AirDate       string `json:"air_date"`
			Runtime       int    `json:"runtime"`
			StillPath     string `json:"still_path"`
		} `json:"episodes"`
	}
	if err := c.get(ctx, path, v, &raw); err != nil {
		return nil, err
	}

	out := &models.Season{
		Season:     raw.Season,
		Name:       raw.Name,
		Overview:   raw.Overview,
		AirDate:    raw.AirDate,
		PosterPath: raw.PosterPath,
		Episodes:   make([]models.Episode, 0, len(raw.Episodes)),
	}
	if out.Season == 0 {
		out.Season = season
	}
	for _, e := range raw.Episodes {
		out.Episodes = append(out.Episodes, models.Episode{
			Season:    e.SeasonNumber,
			Number:    e.EpisodeNumber,
			Name:      e.Name,
			Overview:  e.Overview,
			AirDate:   e.AirDate,
			Runtime:   e.Runtime,
			StillPath: e.StillPath,
		})
	}
	return out, nil
}

func (c *Client) Person(ctx context.Context, providerID string) (*models.Person, error) {
	id, err := numericID(providerID)
	if err != nil {
		return nil, fmt.Errorf("tmdb: person %q: %w", providerID, err)
	}
	path := "/person/" + id

	v := url.Values{}
	v.Set("language", c.language())
	v.Set("append_to_response", "combined_credits")

	var raw personRaw
	if err := c.get(ctx, path, v, &raw); err != nil {
		return nil, err
	}

	p := &models.Person{
		ID:           strconv.Itoa(raw.ID),
		Name:         raw.Name,
		Biography:    raw.Biography,
		Birthday:     raw.Birthday,
		Deathday:     raw.Deathday,
		PlaceOfBirth: raw.PlaceOfBirth,
		ProfilePath:  raw.ProfilePath,
	}
	seen := map[int]bool{}
	for _, credit := range raw.CombinedCredits.Cast {
		if credit.MediaType != "tv" || credit.ID == 0 || seen[credit.ID] {
			continue
		}
		seen[credit.ID] = true
		p.KnownFor = append(p.KnownFor, toTitle(credit.tvItem))
		if len(p.KnownFor) >= 12 {
			break
		}
	}
	return p, nil
}

func (c *Client) Genres(ctx context.Context) ([]models.Genre, error) {
	c.genresMu.Lock()
	defer c.genresMu.Unlock()
	if c.genres != nil {
		return append([]models.Genre(nil), c.genres...), nil
	}

	v := url.Values{}
	v.Set("language", c.language())

	var raw struct {
		Genres []models.Genre `json:"genres"`
	}
	if err := c.get(ctx, "/genre/tv/list", v, &raw); err != nil {
		return nil, err
	}
	c.genres = raw.Genres
	return append([]models.Genre(nil), c.genres...), nil
}

type homeSpec struct {
	id       string
	title    string
	subtitle string
	kind     string
	load     func(ctx context.Context) ([]models.Title, error)
}

type discoverOpts struct {
	countries     []string
	genres        []int
	withoutGenres []int
	keywords      string
	firstAirGte   string
	firstAirLte   string
	sortBy        string
	page          int
	includeAdult  bool
}

func (c *Client) discoverTitles(ctx context.Context, o discoverOpts) ([]models.Title, error) {
	o.page = 1
	p, err := c.discover(ctx, o)
	if err != nil {
		return nil, err
	}
	return p.Items, nil
}

func (c *Client) discover(ctx context.Context, o discoverOpts) (models.Page, error) {
	if o.page < 1 {
		o.page = 1
	}
	if len(o.countries) > 1 {
		v := c.discoverValues(o)
		v.Set("with_origin_country", strings.Join(o.countries, "|"))
		raw, err := c.discoverRaw(ctx, v)
		if err != nil {
			return models.Page{}, err
		}
		if raw.TotalResults > 0 {
			return pageFrom(raw), nil
		}
		return c.discoverMerged(ctx, o)
	}

	v := c.discoverValues(o)
	if len(o.countries) == 1 {
		v.Set("with_origin_country", o.countries[0])
	}
	raw, err := c.discoverRaw(ctx, v)
	if err != nil {
		return models.Page{}, err
	}
	return pageFrom(raw), nil
}

func (c *Client) discoverRaw(ctx context.Context, v url.Values) (pagedTV, error) {
	var raw pagedTV
	if err := c.get(ctx, "/discover/tv", v, &raw); err != nil {
		return pagedTV{}, err
	}
	return raw, nil
}

// discoverMerged queries every country separately and merges the first page of
// each into one list sorted by popularity. TMDB does not rank the OR query
// reliably, so this is the fallback when it returns nothing.
func (c *Client) discoverMerged(ctx context.Context, o discoverOpts) (models.Page, error) {
	type result struct {
		raw pagedTV
		err error
	}
	results := make([]result, len(o.countries))
	var wg sync.WaitGroup
	for i, country := range o.countries {
		wg.Add(1)
		go func(i int, country string) {
			defer wg.Done()
			perCountry := o
			perCountry.countries = []string{country}
			perCountry.page = 1
			v := c.discoverValues(perCountry)
			v.Set("with_origin_country", country)
			raw, err := c.discoverRaw(ctx, v)
			results[i] = result{raw: raw, err: err}
		}(i, country)
	}
	wg.Wait()

	var (
		items []tvItem
		total int
		errs  []string
	)
	seen := map[int]bool{}
	for _, r := range results {
		if r.err != nil {
			errs = append(errs, r.err.Error())
			continue
		}
		total += r.raw.TotalResults
		for _, it := range r.raw.Results {
			if seen[it.ID] {
				continue
			}
			seen[it.ID] = true
			items = append(items, it)
		}
	}
	if len(items) == 0 && len(errs) > 0 {
		return models.Page{}, fmt.Errorf("tmdb: /discover/tv: %s", strings.Join(errs, "; "))
	}

	sort.SliceStable(items, func(a, b int) bool {
		return items[a].Popularity > items[b].Popularity
	})
	titles := make([]models.Title, 0, len(items))
	for _, it := range items {
		titles = append(titles, toTitle(it))
	}
	return paginate(titles, total, o.page), nil
}

func (c *Client) discoverValues(o discoverOpts) url.Values {
	v := url.Values{}
	v.Set("sort_by", normalizeSort(o.sortBy))
	if len(o.genres) > 0 {
		v.Set("with_genres", joinInts(o.genres))
	}
	without := o.withoutGenres
	if len(without) == 0 {
		without = excludedGenres
	}
	v.Set("without_genres", joinInts(without))
	if o.firstAirGte != "" {
		v.Set("first_air_date.gte", o.firstAirGte)
	}
	if o.firstAirLte != "" {
		v.Set("first_air_date.lte", o.firstAirLte)
	}
	if o.keywords != "" {
		v.Set("with_keywords", o.keywords)
	}
	v.Set("language", c.language())
	v.Set("include_adult", strconv.FormatBool(c.includeAdult() || o.includeAdult))
	v.Set("include_null_first_air_dates", "false")
	v.Set("page", strconv.Itoa(o.page))
	return v
}

func (c *Client) onTheAir(ctx context.Context) ([]models.Title, error) {
	v := url.Values{}
	v.Set("language", c.language())
	v.Set("page", "1")

	var raw pagedTV
	if err := c.get(ctx, "/tv/on_the_air", v, &raw); err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(defaultCountries))
	for _, cc := range defaultCountries {
		allowed[cc] = true
	}
	out := make([]models.Title, 0, len(raw.Results))
	for _, it := range raw.Results {
		for _, cc := range it.OriginCountry {
			if allowed[cc] {
				out = append(out, toTitle(it))
				break
			}
		}
	}
	return out, nil
}

func (c *Client) keywordID(ctx context.Context, query string) (int, error) {
	v := url.Values{}
	v.Set("query", query)

	var raw struct {
		Results []struct {
			ID int `json:"id"`
		} `json:"results"`
	}
	if err := c.get(ctx, "/search/keyword", v, &raw); err != nil {
		return 0, err
	}
	if len(raw.Results) == 0 {
		return 0, nil
	}
	return raw.Results[0].ID, nil
}

func (c *Client) language() string {
	if c.settings == nil {
		return fallbackLanguage
	}
	lang := strings.TrimSpace(c.settings().Language)
	if lang == "" {
		return fallbackLanguage
	}
	return lang
}

func (c *Client) includeAdult() bool {
	if c.settings == nil {
		return models.DefaultSettings().IncludeAdult
	}
	return c.settings().IncludeAdult
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("tmdb: %s: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("tmdb: %s: %w", path, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("tmdb: %s: %w", path, err)
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		retry := resp.Header.Get("Retry-After")
		if retry == "" {
			retry = "unknown"
		}
		return fmt.Errorf("tmdb: %s: %w", path, fmt.Errorf("rate limited (429), retry after %s", retry))
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var apiErr struct {
			StatusCode    int    `json:"status_code"`
			StatusMessage string `json:"status_message"`
		}
		_ = json.Unmarshal(body, &apiErr)
		msg := strings.TrimSpace(apiErr.StatusMessage)
		if msg == "" {
			msg = strings.TrimSpace(string(body))
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return fmt.Errorf("tmdb: %s: %w", path, fmt.Errorf("http %d: %s", resp.StatusCode, msg))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("tmdb: %s: %w", path, err)
	}
	return nil
}

func numericID(providerID string) (string, error) {
	id := strings.TrimSpace(providerID)
	if _, err := strconv.Atoi(id); err != nil {
		return "", fmt.Errorf("invalid id: %w", err)
	}
	return id, nil
}

func normalizeSort(s string) string {
	s = strings.TrimSpace(s)
	if allowedSorts[s] {
		return s
	}
	return "popularity.desc"
}

func joinInts(v []int) string {
	out := make([]string, len(v))
	for i, n := range v {
		out[i] = strconv.Itoa(n)
	}
	return strings.Join(out, ",")
}

func trimTitles(items []models.Title, n int) []models.Title {
	if len(items) > n {
		return items[:n]
	}
	return items
}

func titlesFrom(items []tvItem, n int) []models.Title {
	if len(items) > n {
		items = items[:n]
	}
	out := make([]models.Title, 0, len(items))
	for _, it := range items {
		out = append(out, toTitle(it))
	}
	return out
}

func pageFrom(raw pagedTV) models.Page {
	items := make([]models.Title, 0, len(raw.Results))
	for _, it := range raw.Results {
		items = append(items, toTitle(it))
	}
	return models.Page{
		Page:         raw.Page,
		TotalPages:   raw.TotalPages,
		TotalResults: raw.TotalResults,
		Items:        items,
	}
}

// paginate slices an already merged list into a single page of pageSize items.
func paginate(items []models.Title, total, page int) models.Page {
	if page < 1 {
		page = 1
	}
	if total < 0 {
		total = 0
	}
	start := (page - 1) * pageSize
	if start > len(items) {
		start = len(items)
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	out := make([]models.Title, end-start)
	copy(out, items[start:end])

	pages := (total + pageSize - 1) / pageSize
	if pages < 1 && len(items) > 0 {
		pages = 1
	}
	return models.Page{
		Page:         page,
		TotalPages:   pages,
		TotalResults: total,
		Items:        out,
	}
}

func regionFor(language string) string {
	lang := strings.TrimSpace(language)
	if i := strings.IndexAny(lang, "-_"); i >= 0 {
		if region := strings.ToUpper(lang[i+1:]); len(region) >= 2 {
			return region[:2]
		}
	}
	return "US"
}

func contentRating(results []contentRatingRaw, preferred ...string) string {
	for _, cc := range preferred {
		for _, r := range results {
			if strings.EqualFold(r.Iso31661, cc) && r.Rating != "" {
				return r.Rating
			}
		}
	}
	for _, r := range results {
		if r.Rating != "" {
			return r.Rating
		}
	}
	return ""
}

func watchProviders(region providerRegion) []models.WatchProvider {
	var out []models.WatchProvider
	add := func(kind string, list []providerRaw) {
		for _, p := range list {
			out = append(out, models.WatchProvider{
				Name:     p.ProviderName,
				LogoPath: p.LogoPath,
				Type:     kind,
				URL:      region.Link,
			})
		}
	}
	add("flatrate", region.Flatrate)
	add("free", region.Free)
	add("ads", region.Ads)
	add("rent", region.Rent)
	add("buy", region.Buy)
	return out
}

func toTitle(it tvItem) models.Title {
	return models.Title{
		ID:           strconv.Itoa(it.ID),
		Provider:     "tmdb",
		Name:         it.Name,
		OriginalName: it.OriginalName,
		Overview:     it.Overview,
		PosterPath:   it.PosterPath,
		BackdropPath: it.BackdropPath,
		FirstAirDate: it.FirstAirDate,
		LastAirDate:  it.LastAirDate,
		Status:       it.Status,
		Countries:    it.OriginCountry,
		Genres:       it.Genres,
		Adult:        it.Adult,
		VoteAverage:  it.VoteAverage,
		VoteCount:    it.VoteCount,
		Seasons:      it.NumberOfSeasons,
		Episodes:     it.NumberOfEpisodes,
	}
}

type network struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	LogoPath string `json:"logo_path"`
}

type tvItem struct {
	ID               int            `json:"id"`
	Name             string         `json:"name"`
	OriginalName     string         `json:"original_name"`
	Overview         string         `json:"overview"`
	PosterPath       string         `json:"poster_path"`
	BackdropPath     string         `json:"backdrop_path"`
	FirstAirDate     string         `json:"first_air_date"`
	LastAirDate      string         `json:"last_air_date"`
	Status           string         `json:"status"`
	OriginCountry    []string       `json:"origin_country"`
	Genres           []models.Genre `json:"genres"`
	Adult            bool           `json:"adult"`
	VoteAverage      float64        `json:"vote_average"`
	VoteCount        int            `json:"vote_count"`
	NumberOfSeasons  int            `json:"number_of_seasons"`
	NumberOfEpisodes int            `json:"number_of_episodes"`
	Popularity       float64        `json:"popularity"`
	EpisodeRunTime   []int          `json:"episode_run_time"`
}

type pagedTV struct {
	Page         int      `json:"page"`
	TotalPages   int      `json:"total_pages"`
	TotalResults int      `json:"total_results"`
	Results      []tvItem `json:"results"`
}

type tvDetails struct {
	tvItem
	Tagline         string            `json:"tagline"`
	Networks        []network         `json:"networks"`
	Homepage        string            `json:"homepage"`
	ExternalIDs     externalIDsRaw    `json:"external_ids"`
	Seasons         []seasonRaw       `json:"seasons"`
	Credits         creditsRaw        `json:"credits"`
	Similar         resultList        `json:"similar"`
	Recommendations resultList        `json:"recommendations"`
	Videos          videoList         `json:"videos"`
	WatchProviders  watchProvidersRaw `json:"watch/providers"`
	ContentRatings  contentRatingsRaw `json:"content_ratings"`
}

type seasonRaw struct {
	SeasonNumber int    `json:"season_number"`
	Name         string `json:"name"`
	EpisodeCount int    `json:"episode_count"`
	AirDate      string `json:"air_date"`
	PosterPath   string `json:"poster_path"`
	Overview     string `json:"overview"`
}

type castRaw struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	ProfilePath string `json:"profile_path"`
	Order       int    `json:"order"`
}

type creditsRaw struct {
	Cast []castRaw `json:"cast"`
}

type resultList struct {
	Results []tvItem `json:"results"`
}

type videoRaw struct {
	Key  string `json:"key"`
	Site string `json:"site"`
	Type string `json:"type"`
	Name string `json:"name"`
}

type videoList struct {
	Results []videoRaw `json:"results"`
}

type providerRaw struct {
	ProviderID   int    `json:"provider_id"`
	ProviderName string `json:"provider_name"`
	LogoPath     string `json:"logo_path"`
}

type providerRegion struct {
	Link     string        `json:"link"`
	Flatrate []providerRaw `json:"flatrate"`
	Free     []providerRaw `json:"free"`
	Ads      []providerRaw `json:"ads"`
	Rent     []providerRaw `json:"rent"`
	Buy      []providerRaw `json:"buy"`
}

type watchProvidersRaw struct {
	Results map[string]providerRegion `json:"results"`
}

type contentRatingRaw struct {
	Iso31661 string `json:"iso_3166_1"`
	Rating   string `json:"rating"`
}

type contentRatingsRaw struct {
	Results []contentRatingRaw `json:"results"`
}

type externalIDsRaw struct {
	ImdbID      string `json:"imdb_id"`
	TvdbID      int    `json:"tvdb_id"`
	FacebookID  string `json:"facebook_id"`
	InstagramID string `json:"instagram_id"`
	TwitterID   string `json:"twitter_id"`
}

type creditRaw struct {
	tvItem
	Character string `json:"character"`
	MediaType string `json:"media_type"`
}

type personRaw struct {
	ID              int    `json:"id"`
	Name            string `json:"name"`
	Biography       string `json:"biography"`
	Birthday        string `json:"birthday"`
	Deathday        string `json:"deathday"`
	PlaceOfBirth    string `json:"place_of_birth"`
	ProfilePath     string `json:"profile_path"`
	CombinedCredits struct {
		Cast []creditRaw `json:"cast"`
	} `json:"combined_credits"`
}
