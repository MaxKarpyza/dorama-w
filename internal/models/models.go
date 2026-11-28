package models

// Settings are user preferences. The TMDB token is handled separately and never
// returned to the frontend in clear text.
type Settings struct {
	TmdbTokenSet    bool     `json:"tmdbTokenSet"`
	TmdbTokenMasked string   `json:"tmdbTokenMasked"`
	Language        string   `json:"language"`
	IncludeAdult    bool     `json:"includeAdult"`
	Theme           string   `json:"theme"`
	DownloadDir     string   `json:"downloadDir"`
	MaxJobs         int      `json:"maxJobs"`
	SegmentsPerJob  int      `json:"segmentsPerJob"`
	SpeedLimitKBps  int      `json:"speedLimitKBps"`
	MaxHeight       int      `json:"maxHeight"`
	FFmpegPath      string   `json:"ffmpegPath"`
	FFprobePath     string   `json:"ffprobePath"`
	LibraryFolders  []string `json:"libraryFolders"`
	ImageCacheMB    int      `json:"imageCacheMB"`
	AutoResume      bool     `json:"autoResume"`
}

func DefaultSettings() Settings {
	return Settings{
		Language:       "ru-RU",
		IncludeAdult:   true,
		Theme:          "dark",
		MaxJobs:        2,
		SegmentsPerJob: 6,
		MaxHeight:      1080,
		ImageCacheMB:   512,
		AutoResume:     true,
		FFmpegPath:     "ffmpeg",
		FFprobePath:    "ffprobe",
		LibraryFolders: []string{},
	}
}

type Genre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Title struct {
	ID           string   `json:"id"`
	Provider     string   `json:"provider"`
	Name         string   `json:"name"`
	OriginalName string   `json:"originalName"`
	Overview     string   `json:"overview"`
	PosterPath   string   `json:"posterPath"`
	BackdropPath string   `json:"backdropPath"`
	FirstAirDate string   `json:"firstAirDate"`
	LastAirDate  string   `json:"lastAirDate"`
	Status       string   `json:"status"`
	Countries    []string `json:"countries"`
	Genres       []Genre  `json:"genres"`
	Adult        bool     `json:"adult"`
	VoteAverage  float64  `json:"voteAverage"`
	VoteCount    int      `json:"voteCount"`
	Seasons      int      `json:"seasons"`
	Episodes     int      `json:"episodes"`
}

type Page struct {
	Page         int     `json:"page"`
	TotalPages   int     `json:"totalPages"`
	TotalResults int     `json:"totalResults"`
	Items        []Title `json:"items"`
}

type HomeSection struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Subtitle string  `json:"subtitle"`
	Kind     string  `json:"kind"` // poster | wide
	Items    []Title `json:"items"`
}

type Home struct {
	Provider ProviderInfo  `json:"provider"`
	Sections []HomeSection `json:"sections"`
}

type ProviderInfo struct {
	ID       string `json:"id"`   // tmdb | demo
	Name     string `json:"name"` // human readable
	HasToken bool   `json:"hasToken"`
	Notice   string `json:"notice"`
}

type SeasonSummary struct {
	Season       int    `json:"season"`
	Name         string `json:"name"`
	EpisodeCount int    `json:"episodeCount"`
	AirDate      string `json:"airDate"`
	PosterPath   string `json:"posterPath"`
	Overview     string `json:"overview"`
}

type Episode struct {
	Season    int    `json:"season"`
	Number    int    `json:"number"`
	Name      string `json:"name"`
	Overview  string `json:"overview"`
	AirDate   string `json:"airDate"`
	Runtime   int    `json:"runtime"`
	StillPath string `json:"stillPath"`
}

type Season struct {
	Season     int       `json:"season"`
	Name       string    `json:"name"`
	Overview   string    `json:"overview"`
	AirDate    string    `json:"airDate"`
	PosterPath string    `json:"posterPath"`
	Episodes   []Episode `json:"episodes"`
}

type CastMember struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	ProfilePath string `json:"profilePath"`
	Order       int    `json:"order"`
}

type WatchProvider struct {
	Name     string `json:"name"`
	LogoPath string `json:"logoPath"`
	Type     string `json:"type"`
	URL      string `json:"url"`
}

type TitleDetails struct {
	Title
	Tagline         string            `json:"tagline"`
	Runtime         int               `json:"runtime"`
	Networks        []string          `json:"networks"`
	Homepage        string            `json:"homepage"`
	ExternalIDs     map[string]string `json:"externalIds"`
	SeasonList      []SeasonSummary   `json:"seasonList"`
	Cast            []CastMember      `json:"cast"`
	Similar         []Title           `json:"similar"`
	Recommendations []Title           `json:"recommendations"`
	WatchProviders  []WatchProvider   `json:"watchProviders"`
	TrailerURL      string            `json:"trailerUrl"`
	ContentRating   string            `json:"contentRating"`
}

type Person struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Biography    string  `json:"biography"`
	Birthday     string  `json:"birthday"`
	Deathday     string  `json:"deathday"`
	PlaceOfBirth string  `json:"placeOfBirth"`
	ProfilePath  string  `json:"profilePath"`
	KnownFor     []Title `json:"knownFor"`
}

type DiscoverQuery struct {
	Countries    []string `json:"countries"`
	Genres       []int    `json:"genres"`
	YearFrom     int      `json:"yearFrom"`
	YearTo       int      `json:"yearTo"`
	Sort         string   `json:"sort"`
	Page         int      `json:"page"`
	Query        string   `json:"query"`
	IncludeAdult bool     `json:"includeAdult"`
}

// Library

type LibraryEntry struct {
	TitleID   string `json:"titleId"`
	Status    string `json:"status"` // planned | watching | completed | paused | dropped
	Rating    int    `json:"rating"` // 0..10
	Favorite  bool   `json:"favorite"`
	Note      string `json:"note"`
	AddedAt   string `json:"addedAt"`
	UpdatedAt string `json:"updatedAt"`
	Title     *Title `json:"title,omitempty"`
}

type Progress struct {
	TitleID         string `json:"titleId"`
	WatchedEpisodes int    `json:"watchedEpisodes"`
	TotalEpisodes   int    `json:"totalEpisodes"`
	LastSeason      int    `json:"lastSeason"`
	LastEpisode     int    `json:"lastEpisode"`
	PositionMs      int64  `json:"positionMs"`
	DurationMs      int64  `json:"durationMs"`
}

type Source struct {
	ID        int64  `json:"id"`
	TitleID   string `json:"titleId"`
	Season    int    `json:"season"`
	Episode   int    `json:"episode"`
	Kind      string `json:"kind"` // voice | subs
	Label     string `json:"label"`
	URL       string `json:"url"`
	Priority  int    `json:"priority"`
	CreatedAt string `json:"createdAt"`
	LastOKAt  string `json:"lastOkAt"`
	FailCount int    `json:"failCount"`
}

type SourceInput struct {
	TitleID  string `json:"titleId"`
	Season   int    `json:"season"`
	Episode  int    `json:"episode"`
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	URL      string `json:"url"`
	Priority int    `json:"priority"`
}

type LocalFile struct {
	ID         int64  `json:"id"`
	Path       string `json:"path"`
	TitleID    string `json:"titleId"`
	TitleName  string `json:"titleName"`
	Season     int    `json:"season"`
	Episode    int    `json:"episode"`
	Size       int64  `json:"size"`
	DurationMs int64  `json:"durationMs"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	VCodec     string `json:"vcodec"`
	ACodec     string `json:"acodec"`
	Container  string `json:"container"`
	CreatedAt  string `json:"createdAt"`
	ThumbURL   string `json:"thumbUrl"`
}

type ScanResult struct {
	Added     int         `json:"added"`
	Updated   int         `json:"updated"`
	Removed   int         `json:"removed"`
	Unmatched int         `json:"unmatched"`
	Files     []LocalFile `json:"files"`
}

type ScanProgress struct {
	Done  int    `json:"done"`
	Total int    `json:"total"`
	File  string `json:"file"`
}

type LibraryChanged struct {
	TitleID string `json:"titleId"`
}

// Downloads

type Variant struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // hls | dash | file
	URL         string `json:"url"`
	Label       string `json:"label"`
	Codecs      string `json:"codecs"`
	AudioLang   string `json:"audioLang"`
	AudioURL    string `json:"audioUrl"`
	SubtitleURL string `json:"subtitleUrl"`
	Height      int    `json:"height"`
	Width       int    `json:"width"`
	Bandwidth   int    `json:"bandwidth"`
}

type ProbeResult struct {
	Kind          string    `json:"kind"`
	URL           string    `json:"url"`
	Variants      []Variant `json:"variants"`
	DurationMs    int64     `json:"durationMs"`
	SuggestedName string    `json:"suggestedName"`
}

type AddDownload struct {
	URL      string  `json:"url"`
	Kind     string  `json:"kind"`
	Variant  Variant `json:"variant"`
	TitleID  string  `json:"titleId"`
	Season   int     `json:"season"`
	Episode  int     `json:"episode"`
	Label    string  `json:"label"`
	SourceID int64   `json:"sourceId"`
}

type Job struct {
	ID            string  `json:"id"`
	TitleID       string  `json:"titleId"`
	TitleName     string  `json:"titleName"`
	Season        int     `json:"season"`
	Episode       int     `json:"episode"`
	Label         string  `json:"label"`
	URL           string  `json:"url"`
	Kind          string  `json:"kind"`
	VariantID     string  `json:"variantId"`
	Variant       Variant `json:"variant"`
	Status        string  `json:"status"`
	Error         string  `json:"error"`
	BytesDone     int64   `json:"bytesDone"`
	BytesTotal    int64   `json:"bytesTotal"`
	SpeedBps      int64   `json:"speedBps"`
	SegmentsDone  int     `json:"segmentsDone"`
	SegmentsTotal int     `json:"segmentsTotal"`
	OutputPath    string  `json:"outputPath"`
	CreatedAt     string  `json:"createdAt"`
	UpdatedAt     string  `json:"updatedAt"`
}

type DownloadProgress struct {
	ID            string  `json:"id"`
	Status        string  `json:"status"`
	BytesDone     int64   `json:"bytesDone"`
	BytesTotal    int64   `json:"bytesTotal"`
	SpeedBps      int64   `json:"speedBps"`
	SegmentsDone  int     `json:"segmentsDone"`
	SegmentsTotal int     `json:"segmentsTotal"`
	Percent       float64 `json:"percent"`
	ETASec        int     `json:"etaSec"`
}

type DownloadState struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

const (
	StatusQueued      = "queued"
	StatusProbing     = "probing"
	StatusDownloading = "downloading"
	StatusMuxing      = "muxing"
	StatusDone        = "done"
	StatusPaused      = "paused"
	StatusFailed      = "failed"
	StatusCancelled   = "cancelled"
)
