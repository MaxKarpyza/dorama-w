package models

// Subscription is a release the app watches for new episodes. When a matching
// episode appears it is queued for download automatically.
type Subscription struct {
	TitleID       string `json:"titleId"`
	TitleName     string `json:"titleName"`
	PosterPath    string `json:"posterPath"`
	TranslationID int    `json:"translationId"`
	SourceID      int    `json:"sourceId"`
	Season        int    `json:"season"`
	FromEpisode   int    `json:"fromEpisode"`
	MaxQuality    int    `json:"maxQuality"`
	Enabled       bool   `json:"enabled"`
	LastEpisode   int    `json:"lastEpisode"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
	LastCheckAt   string `json:"lastCheckAt"`
	LastError     string `json:"lastError"`
}

type SubscriptionInput struct {
	TitleID       string `json:"titleId"`
	TranslationID int    `json:"translationId"`
	SourceID      int    `json:"sourceId"`
	Season        int    `json:"season"`
	FromEpisode   int    `json:"fromEpisode"`
	MaxQuality    int    `json:"maxQuality"`
}

// BatchDownload queues several episodes of one release at once.
type BatchDownload struct {
	TitleID       string `json:"titleId"`
	Season        int    `json:"season"`
	Episodes      []int  `json:"episodes"`
	TranslationID int    `json:"translationId"`
	SourceID      int    `json:"sourceId"`
	MaxQuality    int    `json:"maxQuality"`
	Label         string `json:"label"`
	Conflict      string `json:"conflict"` // "", "overwrite", "number", "translation"
}

// BatchResult reports per-episode outcomes of a batch queueing request.
type BatchResult struct {
	Queued []string `json:"queued"`
	Failed []struct {
		Episode int    `json:"episode"`
		Error   string `json:"error"`
	} `json:"failed"`
}

// EpisodeRef identifies one episode for download/subscribe actions.
type EpisodeRef struct {
	EpisodeID int `json:"episodeId"`
	Season    int `json:"season"`
	Number    int `json:"number"`
}
