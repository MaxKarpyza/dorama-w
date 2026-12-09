package adrama

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

func (c *Client) Home(ctx context.Context) ([]HomeSection, error) {
	var out []HomeSection
	err := c.Get(ctx, "home", nil, &out)
	return out, err
}

// ListParams are the catalog filters accepted by /releases. The server expects
// comma-separated ids for genres/tags and single values for country/kind/status.
type ListParams struct {
	Genres    []string
	Countries []string
	YearFrom  int
	YearTo    int
	Kind      *int
	Status    *int
	Sort      string
	Query     string
	Page      int
	PerPage   int
	Tags      []string
}

func (p ListParams) values() url.Values {
	q := url.Values{}
	if len(p.Genres) > 0 {
		q.Set("genres_id", strings.Join(p.Genres, ","))
	}
	// The server accepts a single country/kind/status value. Multi-country
	// selection is handled by discoverMerged issuing one request per country.
	if len(p.Countries) > 0 {
		q.Set("country_id", p.Countries[0])
	}
	if p.Kind != nil {
		q.Set("kind", strconv.Itoa(*p.Kind))
	}
	if p.Status != nil {
		q.Set("status", strconv.Itoa(*p.Status))
	}
	if len(p.Tags) > 0 {
		q.Set("tags_id", strings.Join(p.Tags, ","))
	}
	if p.YearFrom > 0 {
		q.Set("year_from", strconv.Itoa(p.YearFrom))
	}
	if p.YearTo > 0 {
		q.Set("year_to", strconv.Itoa(p.YearTo))
	}
	if p.Sort != "" {
		q.Set("sort", p.Sort)
	}
	if p.Query != "" {
		q.Set("key", p.Query)
	}
	if p.Page > 0 {
		q.Set("page", strconv.Itoa(p.Page))
	}
	q.Set("limit", strconv.Itoa(p.PerPage))
	return q
}

func (c *Client) Releases(ctx context.Context, p ListParams) (PageData, error) {
	var out PageData
	err := c.Get(ctx, "releases", p.values(), &out)
	return out, err
}

func (c *Client) Search(ctx context.Context, query string, page int) (PageData, error) {
	var out PageData
	q := url.Values{}
	q.Set("key", query)
	q.Set("page", strconv.Itoa(page))
	if err := c.Get(ctx, "releases/search", q, &out); err != nil {
		return PageData{}, err
	}
	return out, nil
}

func (c *Client) Release(ctx context.Context, id int) (*ReleaseDetails, error) {
	var out ReleaseDetails
	if err := c.Get(ctx, "releases/"+strconv.Itoa(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ReleaseEpisodes(ctx context.Context, id int) (*EpisodesData, error) {
	var out EpisodesData
	if err := c.Get(ctx, "releases/"+strconv.Itoa(id)+"/episodes", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ReleaseTranslations(ctx context.Context, id int) ([]Translation, error) {
	var out TranslationsData
	if err := c.Get(ctx, "releases/"+strconv.Itoa(id)+"/translations", nil, &out); err != nil {
		return nil, err
	}
	return out.Translations, nil
}

func (c *Client) EpisodeTranslations(ctx context.Context, episodeID int) ([]Translation, error) {
	q := url.Values{}
	q.Set("include_ranges", "1")
	var out TranslationsData
	if err := c.Get(ctx, "episodes/"+strconv.Itoa(episodeID)+"/translations", q, &out); err != nil {
		return nil, err
	}
	return out.Translations, nil
}

func (c *Client) Person(ctx context.Context, id int) (*PersonData, error) {
	var out PersonData
	if err := c.Get(ctx, "people/"+strconv.Itoa(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Tags returns tags of one group (romance, plot, trait, ...).
func (c *Client) Tags(ctx context.Context, group string) ([]Tag, error) {
	q := url.Values{}
	if group != "" {
		q.Set("group", group)
	}
	var out struct {
		Tags []Tag `json:"tags"`
	}
	if err := c.Get(ctx, "tags", q, &out); err != nil {
		return nil, err
	}
	return out.Tags, nil
}
