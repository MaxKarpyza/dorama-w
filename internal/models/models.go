package models

import "context"

// Settings are user preferences.
type Settings struct {
	Language       string          `json:"language"`
	IncludeAdult   bool            `json:"includeAdult"`
	Theme          string          `json:"theme"`
	DownloadDir    string          `json:"downloadDir"`
	MaxJobs        int             `json:"maxJobs"`
	SegmentsPerJob int             `json:"segmentsPerJob"`
	SpeedLimitKBps int             `json:"speedLimitKBps"`
	MaxHeight      int             `json:"maxHeight"`
	FFmpegPath     string          `json:"ffmpegPath"`
	FFprobePath    string          `json:"ffprobePath"`
	BrowserPath    string          `json:"browserPath"` // Chrome/Edge для браузерного резолва; пусто — автопоиск
	LibraryFolders []string        `json:"libraryFolders"`
	ImageCacheMB   int             `json:"imageCacheMB"`
	AutoResume     bool            `json:"autoResume"`
	CatalogFilters *CatalogFilters `json:"catalogFilters,omitempty"`
}

// CatalogFilters — сохранённые фильтры страницы каталога.
type CatalogFilters struct {
	Countries      []string `json:"countries"`
	Genre          int      `json:"genre"`
	YearFrom       string   `json:"yearFrom"`
	YearTo         string   `json:"yearTo"`
	Sort           string   `json:"sort"`
	BlOnly         bool     `json:"blOnly"`
	HideNoEpisodes bool     `json:"hideNoEpisodes"`
	Kind           string   `json:"kind"` // "" | movie | series
}

func DefaultSettings() Settings {
	return Settings{
		Language:       "ru-RU",
		IncludeAdult:   true,
		Theme:          "dark",
		DownloadDir:    DefaultDownloadDir(),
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

// SortOption is a catalog sort the provider accepts in DiscoverQuery.Sort.
type SortOption struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

type Title struct {
	ID            string   `json:"id"`
	Provider      string   `json:"provider"`
	Name          string   `json:"name"`
	OriginalName  string   `json:"originalName"`
	Overview      string   `json:"overview"`
	PosterPath    string   `json:"posterPath"`
	BackdropPath  string   `json:"backdropPath"`
	FirstAirDate  string   `json:"firstAirDate"`
	LastAirDate   string   `json:"lastAirDate"`
	Status        string   `json:"status"`
	Countries     []string `json:"countries"`
	Genres        []Genre  `json:"genres"`
	Adult         bool     `json:"adult"`
	VoteAverage   float64  `json:"voteAverage"`
	VoteCount     int      `json:"voteCount"`
	Seasons       int      `json:"seasons"`
	Episodes      int      `json:"episodes"`
	AiredEpisodes int      `json:"airedEpisodes"` // сколько серий уже вышло
	Year          int      `json:"year"`
	Kind          string   `json:"kind"` // movie | series | miniseries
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
	ID     string `json:"id"`   // provider id, e.g. adrama
	Name   string `json:"name"` // human readable
	Notice string `json:"notice"`
	// APIHost — адрес сервера каталога, выбранный при поиске (без схемы);
	// пусто, пока сервер не найден.
	APIHost string `json:"apiHost"`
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
	ID        string   `json:"id"`
	Season    int      `json:"season"`
	Number    int      `json:"number"`
	Name      string   `json:"name"`
	Overview  string   `json:"overview"`
	AirDate   string   `json:"airDate"`
	Runtime   int      `json:"runtime"`
	StillPath string   `json:"stillPath"`
	Types     []string `json:"types"` // voice | subtitles | auto_subtitles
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
	Translations    []Translation     `json:"translations"`
	// Schedule — даты выхода серий (график для онгоингов).
	Schedule []EpisodeAir `json:"schedule"`
	// PosterLarge — постер в полном разрешении: в списках приходит уменьшенный.
	PosterLarge string `json:"posterLarge"`
	// Gallery — кадры из сериала (средний размер), GalleryLarge — оригиналы.
	// Пусто, если источник не отдал галерею.
	Gallery      []string `json:"gallery"`
	GalleryLarge []string `json:"galleryLarge"`
}

// EpisodeAir — запланированная дата выхода одной серии.
type EpisodeAir struct {
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Date    string `json:"date"` // YYYY-MM-DD
}

// Translation is a dub/subtrack of a release. Its Sources are the video
// locations that can be resolved into a stream.
type Translation struct {
	ID      int                 `json:"id"`
	Title   string              `json:"title"`
	Type    string              `json:"type"` // voice | subtitles | auto_subtitles
	Sources []TranslationSource `json:"sources"`
}

type TranslationSource struct {
	SourceID     int    `json:"sourceId"`
	SourceName   string `json:"sourceName"`
	URL          string `json:"url"`
	Referer      string `json:"referer,omitempty"` // страница тайтла для браузерного резолва
	LinkID       int    `json:"linkId"`
	EpisodeID    int    `json:"episodeId"`
	Downloadable bool   `json:"downloadable"`
	Priority     int    `json:"priority"`
}

// TranslationStat is one voice/subtitle track with season-wide coverage.
type TranslationStat struct {
	ID       int                 `json:"id"`
	Title    string              `json:"title"`
	Type     string              `json:"type"` // voice | subtitles | auto_subtitles | original
	Episodes int                 `json:"episodes"`
	Total    int                 `json:"total"`
	Numbers  []int               `json:"numbers"`
	Sources  []TranslationSource `json:"sources"`
}

// TypeStat reports how many episodes have tracks of one kind.
type TypeStat struct {
	Type     string `json:"type"`
	Episodes int    `json:"episodes"`
}

// SeasonOverview describes which voices, subtitles and original audio a season
// has and how many episodes each track covers.
type SeasonOverview struct {
	Season       int               `json:"season"`
	Episodes     int               `json:"episodes"`
	Types        []TypeStat        `json:"types"`
	Translations []TranslationStat `json:"translations"`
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

type Tag struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
}

type DiscoverQuery struct {
	Countries    []string `json:"countries"`
	Genres       []int    `json:"genres"`
	Tags         []int    `json:"tags"`
	YearFrom     int      `json:"yearFrom"`
	YearTo       int      `json:"yearTo"`
	Sort         string   `json:"sort"`
	Page         int      `json:"page"`
	Query        string   `json:"query"`
	IncludeAdult bool     `json:"includeAdult"`
	Kind         string   `json:"kind"`     // "" | movie | series | miniseries
	Provider     string   `json:"provider"` // id каталога; пусто — активный
}

// Library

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
	PosterPath string `json:"posterPath"`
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
	// Watched и PositionMs берутся из episode_progress того же тайтла и серии:
	// по ним библиотека выбирает, с чего продолжить просмотр.
	Watched           bool   `json:"watched"`
	PositionMs        int64  `json:"positionMs"`
	ProgressUpdatedAt string `json:"progressUpdatedAt"`
	// MatchedBy — источник привязки: "" | "auto" | "download" | "manual" |
	// "fuzzy" ( автоподбор после скана) | "detached" (пользователь отвязал).
	MatchedBy string `json:"matchedBy"`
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

// LibrarySyncItem — один найденный в каталоге сторонний сериал библиотеки.
type LibrarySyncItem struct {
	// Folder — папка (или имя группы) локального сериала; Name — имя, по
	// которому искали в каталоге.
	Folder    string  `json:"folder"`
	Name      string  `json:"name"`
	TitleID   string  `json:"titleId"`
	TitleName string  `json:"titleName"`
	Poster    string  `json:"poster"`
	Score     float64 `json:"score"` // нечёткое совпадение имён, 0..1
	// Эпизоды каталога и их покрытие локальными файлами. EpisodesChecked
	// ложен, если список серий каталога не удалось получить.
	EpisodesChecked bool     `json:"episodesChecked"`
	EpisodesTotal   int      `json:"episodesTotal"`
	EpisodesPresent int      `json:"episodesPresent"`
	EpisodesMissing int      `json:"episodesMissing"`
	MissingEpisodes []string `json:"missingEpisodes"` // «S02E05», до 12 штук
	Attached        int      `json:"attached"`        // привязанных файлов
}

// LibrarySyncResult — итог автопрохода синхронизации библиотеки с каталогом
// после сканирования. Событие «library:sync».
type LibrarySyncResult struct {
	RunAt   string            `json:"runAt"`
	Groups  int               `json:"groups"`  // проверенных групп
	Matched int               `json:"matched"` // найденных совпадений ≥ порога
	Items   []LibrarySyncItem `json:"items"`
}

// FolderEntry is a directory row of the in-app folder browser.
type FolderEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// FolderListing lists the subdirectories of a folder; an empty path lists
// the storage roots (Parent is empty for roots).
type FolderListing struct {
	Path   string        `json:"path"`
	Parent string        `json:"parent"`
	Dirs   []FolderEntry `json:"dirs"`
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
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers"`
	Kind        string            `json:"kind"`
	Variant     Variant           `json:"variant"`
	TitleID     string            `json:"titleId"`
	Season      int               `json:"season"`
	Episode     int               `json:"episode"`
	Label       string            `json:"label"`
	Translation string            `json:"translation"`
	Conflict    string            `json:"conflict"` // "", "overwrite", "number", "translation"
	SourceID    int64             `json:"sourceId"`
	Proxy       string            `json:"-"`
}

type Job struct {
	ID            string            `json:"id"`
	TitleID       string            `json:"titleId"`
	TitleName     string            `json:"titleName"`
	EpisodeID     int               `json:"episodeId"`
	Season        int               `json:"season"`
	Episode       int               `json:"episode"`
	Label         string            `json:"label"`
	Translation   string            `json:"translation"`
	Conflict      string            `json:"conflict"` // "", "overwrite", "number", "translation"
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers"`
	Proxy         string            `json:"-"`
	Kind          string            `json:"kind"`
	VariantID     string            `json:"variantId"`
	Variant       Variant           `json:"variant"`
	Status        string            `json:"status"`
	Error         string            `json:"error"`
	BytesDone     int64             `json:"bytesDone"`
	BytesTotal    int64             `json:"bytesTotal"`
	SpeedBps      int64             `json:"speedBps"`
	SegmentsDone  int               `json:"segmentsDone"`
	SegmentsTotal int               `json:"segmentsTotal"`
	OutputPath    string            `json:"outputPath"`
	CreatedAt     string            `json:"createdAt"`
	UpdatedAt     string            `json:"updatedAt"`

	// HeadersFn отдаёт актуальные заголовки запроса: токен CDN обновляет
	// WebSocket, поэтому снимок в Headers быстро устаревает.
	HeadersFn func() map[string]string `json:"-"`
	// SegmentRefresh открывает новую сессию источника, когда текущая исчерпала
	// квоту (Alloha отдаёт 20% плейлиста на клиента). Возвращает новый URL
	// манифеста и его заголовки.
	SegmentRefresh func(ctx context.Context) (string, map[string]string, error) `json:"-"`
}

// RequestHeaders возвращает заголовки для текущего запроса.
func (j *Job) RequestHeaders() map[string]string {
	if j.HeadersFn != nil {
		return j.HeadersFn()
	}
	return j.Headers
}

// ExistingFile reports a download target file that is already on disk.
type ExistingFile struct {
	TitleID string `json:"titleId"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Path    string `json:"path"`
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

// DirMoveProgress reports progress of moving downloads to a new folder.
type DirMoveProgress struct {
	Phase string `json:"phase"` // preparing | moving | done | error
	Done  int    `json:"done"`
	Total int    `json:"total"`
	Error string `json:"error,omitempty"`
}

// NativeTrack — аудио- или субтитровая дорожка встроенного плеера.
type NativeTrack struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// NativePlayerState — снимок встроенного плеера для HTML-управления.
type NativePlayerState struct {
	Open       bool          `json:"open"`
	Index      int           `json:"index"`
	Title      string        `json:"title"`
	PositionMs int64         `json:"positionMs"`
	DurationMs int64         `json:"durationMs"`
	Paused     bool          `json:"paused"`
	Ended      bool          `json:"ended"`
	Rate       float64       `json:"rate"`
	Volume     int           `json:"volume"`
	Subtitle   string        `json:"subtitle"`
	Audio      string        `json:"audio"`
	Subtitles  []NativeTrack `json:"subtitles"`
	Audios     []NativeTrack `json:"audios"`
}
