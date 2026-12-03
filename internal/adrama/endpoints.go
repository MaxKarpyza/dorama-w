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

func (c *Client) HomeSection(ctx context.Context, id string, page int) (PageData, error) {
	var out PageData
	err := c.Get(ctx, "home/section/"+url.PathEscape(id), pageQuery(page), &out)
	return out, err
}

type ExploreData struct {
	Trending struct {
		Items []struct {
			Release ReleaseBrief `json:"release"`
			Adds    int          `json:"adds"`
		} `json:"items"`
	} `json:"trending"`
	NewEpisodes struct {
		Items []NewEpisodeGroup `json:"items"`
	} `json:"new_episodes"`
	EndingSoon struct {
		Items []struct {
			Release           ReleaseBrief `json:"release"`
			RemainingEpisodes int          `json:"remaining_episodes"`
			FinalDate         string       `json:"final_date"`
		} `json:"items"`
	} `json:"ending_soon"`
	HiddenGems struct {
		Items []ReleaseBrief `json:"items"`
	} `json:"hidden_gems"`
	ScheduleToday struct {
		Items []ScheduleItem `json:"items"`
		Total int            `json:"total"`
	} `json:"schedule_today"`
	Actors struct {
		Items []struct {
			ID      int          `json:"id"`
			Name    string       `json:"name"`
			EName   string       `json:"ename"`
			Photo   string       `json:"photo"`
			Release ReleaseBrief `json:"release"`
		} `json:"items"`
	} `json:"actors"`
}

func (c *Client) Explore(ctx context.Context) (*ExploreData, error) {
	var out ExploreData
	if err := c.Get(ctx, "explore", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type NewEpisodeGroup struct {
	ID           int          `json:"id"`
	Release      ReleaseBrief `json:"release"`
	SeasonNumber int          `json:"season_number"`
	SeasonTitle  *string      `json:"season_title"`
	Episodes     []struct {
		ID     int    `json:"id"`
		Number int    `json:"number"`
		Title  string `json:"title"`
	} `json:"episodes"`
	Translation struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
		Type  string `json:"type"`
	} `json:"translation"`
	CreatedAt  string `json:"created_at"`
	NextCursor int    `json:"next_cursor"`
}

func (c *Client) NewEpisodes(ctx context.Context, cursor int) ([]NewEpisodeGroup, error) {
	q := url.Values{}
	if cursor > 0 {
		q.Set("cursor", strconv.Itoa(cursor))
	}
	var out struct {
		Items []NewEpisodeGroup `json:"items"`
	}
	if err := c.Get(ctx, "new-episodes", q, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

type ScheduleItem struct {
	Release ReleaseBrief `json:"release"`
	Episode int          `json:"episode"`
	Aired   bool         `json:"aired"`
}

type ScheduleData struct {
	Days []struct {
		Date  string         `json:"date"`
		Items []ScheduleItem `json:"items"`
	} `json:"days"`
}

func (c *Client) Schedule(ctx context.Context) (*ScheduleData, error) {
	var out ScheduleData
	if err := c.Get(ctx, "schedule/week", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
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

func pageQuery(page int) url.Values {
	q := url.Values{}
	if page > 0 {
		q.Set("page", strconv.Itoa(page))
	}
	return q
}

func (p ListParams) values() url.Values {
	q := url.Values{}
	if len(p.Genres) > 0 {
		q.Set("genres_id", strings.Join(p.Genres, ","))
	}
	// The server accepts a single country/kind/status value. Multi-country
	// selection is handled by discoverMulti issuing one request per country.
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

func (c *Client) ByIDs(ctx context.Context, ids []int) ([]ReleaseBrief, error) {
	q := url.Values{}
	for _, id := range ids {
		q.Add("ids[]", strconv.Itoa(id))
	}
	var out []ReleaseBrief
	if err := c.Get(ctx, "releases/by-ids", q, &out); err != nil {
		return nil, err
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
