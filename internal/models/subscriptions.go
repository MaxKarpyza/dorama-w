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
	Seasons       []int  `json:"seasons"` // непусто — загрузить перечисленные сезоны (Episodes пусто = все серии)
	Episodes      []int  `json:"episodes"`
	TranslationID int    `json:"translationId"`
	SourceID      int    `json:"sourceId"`
	MaxQuality    int    `json:"maxQuality"`
	Label         string `json:"label"`
	Conflict      string `json:"conflict"` // "", "overwrite", "number", "translation"
}

// EpisodeFailure is one episode that could not be queued.
type EpisodeFailure struct {
	Episode int    `json:"episode"`
	Error   string `json:"error"`
}

// BatchResult reports per-episode outcomes of a batch queueing request. Since
// the batch runs in the background, the returned value is always empty; the
// real outcome arrives in the final "episodes:progress" event.
type BatchResult struct {
	Queued []string         `json:"queued"`
	Failed []EpisodeFailure `json:"failed"`
}

// EpisodeRef identifies one episode for download/subscribe actions.
type EpisodeRef struct {
	EpisodeID int `json:"episodeId"`
	Season    int `json:"season"`
	Number    int `json:"number"`
}

// QueueProgress reports per-episode progress while a batch of episodes is
// being resolved and queued. Emitted as "episodes:progress". The last event of
// a batch carries Final with the totals: Queued holds the ids of the queued
// jobs, Failed the episodes that were not queued. When the whole batch failed
// before any episode (the season list could not be loaded), the final event
// has Error set and no episodes.
type QueueProgress struct {
	TitleID string           `json:"titleId"`
	Season  int              `json:"season"`
	Done    int              `json:"done"`
	Total   int              `json:"total"`
	Episode int              `json:"episode"`
	OK      bool             `json:"ok"`
	Error   string           `json:"error,omitempty"`
	Final   bool             `json:"final"`
	Queued  []string         `json:"queued,omitempty"`
	Failed  []EpisodeFailure `json:"failed,omitempty"`
}
