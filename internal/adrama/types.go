package adrama

import (
	"encoding/json"
	"fmt"
	"strings"

	"doramaw/internal/models"
)

// Response envelope used by every endpoint.
type envelope[T any] struct {
	Success bool `json:"success"`
	Status  int  `json:"status"`
	Data    T    `json:"data"`
	Error   any  `json:"error"`
	Detail  struct {
		Code   string `json:"code"`
		Reason string `json:"reason"`
	} `json:"detail"`
}

type Titles struct {
	Ru string `json:"ru"`
	En string `json:"en"`
}

type EpisodesInfo struct {
	Total       int `json:"total"`
	LastEpisode int `json:"last_episode"`
	LastSeason  int `json:"last_season"`
}

type Updated struct {
	At      string `json:"at"`
	Message string `json:"message"`
}

type ReleaseBrief struct {
	ID          int          `json:"id"`
	Kind        int          `json:"kind"`
	Titles      Titles       `json:"titles"`
	Countries   []string     `json:"countries"`
	Year        int          `json:"year"`
	Status      int          `json:"status"`
	RatingScore float64      `json:"rating_score"`
	DMC         bool         `json:"dmc"`
	Licensed    bool         `json:"licensed"`
	Genres      []string     `json:"genres"`
	Description string       `json:"description_short"`
	Runtime     int          `json:"runtime"`
	Episodes    EpisodesInfo `json:"episodes"`
	Poster      string       `json:"poster"`
	Restrict    int          `json:"restrict"`
	ReleaseDate string       `json:"release_date"`
	Updated     Updated      `json:"updated"`
	IsFavorite  int          `json:"is_favorite"`
	WatchStatus int          `json:"watch_status"`
}

type PageData struct {
	Items []ReleaseBrief `json:"items"`
	Page  int            `json:"page"`
	Total int            `json:"total"`
}

type HomeItem struct {
	ReleaseBrief
}

type HomeSection struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Type        string         `json:"type"`
	ItemView    string         `json:"item_view_type"`
	Orientation string         `json:"orientation"`
	More        bool           `json:"more"`
	Total       int            `json:"total"`
	Items       []ReleaseBrief `json:"items"`
}

type SearchData PageData

type SeasonEntry struct {
	ID       int    `json:"id"`
	Number   int    `json:"number"`
	Title    string `json:"title"`
	Episodes []struct {
		ID              int      `json:"id"`
		Number          int      `json:"number"`
		Title           string   `json:"title"`
		Preview         string   `json:"preview"`
		Release         *string  `json:"release"`
		TranslationType []string `json:"translation_type"`
		CommentsCount   int      `json:"comments_count"`
		ProgressMS      int64    `json:"progress_ms"`
	} `json:"episodes"`
}

type EpisodesData struct {
	Seasons []SeasonEntry `json:"seasons"`
}

// ScheduleSeason — график выхода из details.schedule: даты серий по сезонам.
type ScheduleSeason struct {
	Number   int `json:"number"`
	Episodes []struct {
		Number  int     `json:"number"`
		Release *string `json:"release"`
	} `json:"episodes"`
}

type TranslationSource struct {
	SourceID            int     `json:"source_id"`
	LinkID              int     `json:"link_id"`
	EpisodeID           int     `json:"episode_id"`
	EpisodeFrom         int     `json:"episode_from"`
	EpisodeTo           int     `json:"episode_to"`
	SourceTitle         string  `json:"source_title"`
	Title               *string `json:"title"`
	URL                 string  `json:"url"`
	UpdatedAt           string  `json:"updated_at"`
	AutoSelectEnabled   bool    `json:"auto_select_enabled"`
	AutoSelectPriority  int     `json:"auto_select_priority"`
	Downloadable        bool    `json:"downloadable"`
	PlayerMode          string  `json:"player_mode"`
	WebPlayer           bool    `json:"web_player"`
	WebPlayerAdapter    string  `json:"web_player_adapter"`
	Adblock             bool    `json:"adblock"`
	ProxyRecommendedID  *int    `json:"proxy_recommended_id"`
	ProxyRecommendedIDs []int   `json:"proxy_recommended_ids"`
}

type Translation struct {
	ID      int                 `json:"id"`
	Title   string              `json:"title"`
	Type    string              `json:"type"`
	Sources []TranslationSource `json:"sources"`
}

type TranslationsData struct {
	Translations []Translation `json:"translations"`
}

type StaffPerson struct {
	ID       int     `json:"id"`
	Name     string  `json:"name"`
	EName    string  `json:"ename"`
	Born     string  `json:"born"`
	Photo    string  `json:"photo"`
	RoleType string  `json:"role_type"`
	RoleName *string `json:"role_name"`
}

type Staff struct {
	Cast struct {
		Main []StaffPerson `json:"main"`
	} `json:"cast"`
}

type ReleaseDetails struct {
	Summary ReleaseBrief `json:"summary"`
	Details struct {
		Description *string `json:"description"`
		Media       struct {
			Posters          []string `json:"posters"`
			PostersOriginals []string `json:"posters_originals"`
		} `json:"media"`
		Rating struct {
			Score float64 `json:"score"`
			Votes int     `json:"votes"`
		} `json:"rating"`
		Staff             Staff            `json:"staff"`
		Episodes          []SeasonEntry    `json:"episodes"`
		Schedule          []ScheduleSeason `json:"schedule"`
		ExternalSourcesRU []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"external_sources_ru"`
	} `json:"details"`
	Similar struct {
		Connected []RelatedRelease `json:"connected"`
		Similar   []RelatedRelease `json:"similar"`
	} `json:"similar"`
	Tags []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"tags"`
	Trailers []struct {
		URL string `json:"url"`
	} `json:"trailers"`
}

// RelatedRelease is one entry of the similar/connected lists of a release.
// The server mixes two shapes there: "similar" items wrap the release
// ({"id":…,"release":{…}}), while "connected" items are the release itself,
// without the wrapper.
type RelatedRelease struct {
	ID      int          `json:"id"`
	Release ReleaseBrief `json:"release"`
}

// UnmarshalJSON accepts both shapes of a related item. Without this the flat
// "connected" items parse into an empty release — a blank card that leads to
// the "release_id must be ≥ 1" error when opened.
func (r *RelatedRelease) UnmarshalJSON(data []byte) error {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	if raw, ok := probe["release"]; ok {
		if len(raw) == 0 || string(raw) == "null" {
			r.Release = ReleaseBrief{}
			return nil
		}
		if err := json.Unmarshal(raw, &r.Release); err != nil {
			return err
		}
	} else if err := json.Unmarshal(data, &r.Release); err != nil {
		return err
	}
	r.ID = r.Release.ID
	return nil
}

type PersonData struct {
	Person struct {
		ID        int    `json:"id"`
		Name      string `json:"name"`
		EName     string `json:"ename"`
		Biography string `json:"biography"`
		Birthday  string `json:"birthday"`
		Deathday  string `json:"deathday"`
		BornPlace string `json:"born_place"`
		Photo     string `json:"photo"`
	} `json:"person"`
	Filmography []struct {
		Title   string `json:"title"`
		Entries []struct {
			Release ReleaseBrief `json:"release"`
		} `json:"entries"`
	} `json:"filmography"`
	CoStars []StaffPerson     `json:"co_stars"`
	Looks   []json.RawMessage `json:"looks"`
	Gallery []json.RawMessage `json:"gallery"`
}

type Tag struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
	Count int    `json:"count"`
}

// ---- mapping to models ----

var kindNames = map[int]string{0: "movie", 1: "series", 2: "miniseries"}
var statusNames = map[int]string{0: "upcoming", 1: "ongoing", 2: "finished", 3: "cancelled"}

func (r ReleaseBrief) Title() models.Title {
	name := r.Titles.Ru
	if name == "" {
		name = r.Titles.En
	}
	genres := make([]models.Genre, 0, len(r.Genres))
	for i, g := range r.Genres {
		genres = append(genres, models.Genre{ID: i, Name: g})
	}
	overview := r.Description
	if s := overview; s != "" {
		overview = strings.TrimSpace(s)
	}
	year := r.Year
	if year == 0 && len(r.ReleaseDate) >= 4 {
		year = atoi4(r.ReleaseDate)
	}
	return models.Title{
		ID:           fmt.Sprintf("%d", r.ID),
		Name:         name,
		OriginalName: r.Titles.En,
		Overview:     overview,
		PosterPath:   r.Poster,
		FirstAirDate: r.ReleaseDate,
		Status:       statusNames[r.Status],
		Countries:    r.Countries,
		Genres:       genres,
		Adult:        r.Restrict >= 18,
		VoteAverage:  r.RatingScore,
		VoteCount:    0,
		Seasons:      r.Episodes.LastSeason,
		Episodes:     r.Episodes.Total,
		Year:         year,
		Kind:         kindNames[r.Kind],
	}
}

func atoi4(s string) int {
	n := 0
	for i := 0; i < 4 && i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return n
		}
		n = n*10 + int(s[i]-'0')
	}
	return n
}
