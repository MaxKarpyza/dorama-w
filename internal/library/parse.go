package library

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Parsed is the metadata guessed from a media file name.
type Parsed struct {
	Title   string
	Season  int // 0 если не найден
	Episode int // 0 если не найден
	Year    int

	// seasonInName: сезон взят из имени файла, а не подставлен по умолчанию.
	seasonInName bool
}

var (
	rxExt = regexp.MustCompile(`(?i)\.(?:mp4|mkv|avi|webm|mov|m4v|ts)$`)

	rxSeasonEpisode = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])s(\d{1,2})[\s._-]*e(?:p)?[\s._-]*(\d{1,3})`)
	rxNxM           = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])(\d{1,2})x(\d{1,3})(?:[^0-9a-z]|$)`)
	// rxSxxSerie покрывает каноническое имя загрузки seasons > 1:
	// «Название - S02 - Серия 07». Без него «S02» остаётся в названии,
	// а сезон теряется.
	rxSxxSerie  = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])s(\d{1,2})[\s._-]*(?:серия|выпуск|эпизод|episode)[\s._-]*(\d{1,3})(?:[^0-9a-z]|$)`)
	rxEpisode   = regexp.MustCompile(`(?i)(?:^|[^0-9a-z])(?:ep|e)[\s._-]*(\d{1,3})(?:[^0-9a-z]|$)`)
	rxRuEpisode = regexp.MustCompile(`(?i)(?:серия|выпуск)[\s._-]*(\d{1,3})`)
	rxYear      = regexp.MustCompile(`(?:^|[\s(\[.-])((?:19|20)\d{2})(?:[\s)\].,-]|$)`)
	// rxSeasonFolder — папка, названная номером сезона: «S01», «Season 2», «Сезон 3».
	rxSeasonFolder = regexp.MustCompile(`(?i)^(?:(?:s|season|сезон)[\s._-]*(\d{1,2})|(\d{1,2})[\s._-]*(?:season|сезон))$`)

	rxBracket = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)|\{[^}]*\}`)
	// rxTagToken matches common release tags that are never part of a title.
	rxTagToken = regexp.MustCompile(`(?i)^(?:480p|720p|1080p|2160p|4k|uhd|hdr|web|web-?dl|webrip|web-rip|bluray|blu-ray|brrip|bdrip|hdrip|dvdrip|hdtv|hdcam|remux|x264|x265|h264|h265|hevc|avc|av1|aac|ac3|eac3|dts|ddp?5\.1|atmos|rus|eng|jpn|kor|ukr|sub|subs|dub|dubs|multi|dual)$`)
)

type marker struct {
	start   int
	end     int
	season  int
	episode int
}

// ParseFilename extracts title, season, episode and year from a file name.
func ParseFilename(name string) Parsed {
	var p Parsed
	base := rxExt.ReplaceAllString(filepath.Base(name), "")
	cut := len(base)
	var spans [][2]int

	if m, ok := findEpisodeMarker(base); ok {
		p.Season, p.Episode = m.season, m.episode
		p.seasonInName = m.season > 0
		// Имя загрузки первого сезона не содержит маркера сезона
		// («Название - Серия 07»): серия без сезона означает первый.
		if p.Season <= 0 {
			p.Season = 1
		}
		if m.start < cut {
			cut = m.start
		}
		spans = append(spans, [2]int{m.start, m.end})
	}
	if m := rxYear.FindStringSubmatchIndex(base); m != nil {
		p.Year, _ = strconv.Atoi(base[m[2]:m[3]])
		if m[0] < cut {
			cut = m[0]
		}
		spans = append(spans, [2]int{m[0], m[1]})
	}

	p.Title = cleanTitle(base[:cut])
	if p.Title == "" && len(spans) > 0 {
		// the name starts with a marker: use whatever is left of it
		rest := []byte(base)
		for _, sp := range spans {
			for i := sp[0]; i < sp[1] && i < len(rest); i++ {
				rest[i] = ' '
			}
		}
		p.Title = cleanTitle(string(rest))
	}
	return p
}

func findEpisodeMarker(base string) (marker, bool) {
	for _, rx := range []*regexp.Regexp{rxSeasonEpisode, rxNxM} {
		if m := rx.FindStringSubmatchIndex(base); m != nil {
			season, _ := strconv.Atoi(base[m[2]:m[3]])
			episode, _ := strconv.Atoi(base[m[4]:m[5]])
			return marker{start: m[0], end: m[1], season: season, episode: episode}, true
		}
	}
	if m := rxSxxSerie.FindStringSubmatchIndex(base); m != nil {
		season, _ := strconv.Atoi(base[m[2]:m[3]])
		episode, _ := strconv.Atoi(base[m[4]:m[5]])
		return marker{start: m[0], end: m[1], season: season, episode: episode}, true
	}
	for _, rx := range []*regexp.Regexp{rxEpisode, rxRuEpisode} {
		if m := rx.FindStringSubmatchIndex(base); m != nil {
			episode, _ := strconv.Atoi(base[m[2]:m[3]])
			return marker{start: m[0], end: m[1], episode: episode}, true
		}
	}
	return marker{}, false
}

// SeasonFolder возвращает номер сезона из имени папки («S01», «Season 2»,
// «Сезон 3»); ok = false, если папка названа иначе.
func SeasonFolder(name string) (int, bool) {
	m := rxSeasonFolder.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil {
		return 0, false
	}
	digits := m[1]
	if digits == "" {
		digits = m[2]
	}
	n, _ := strconv.Atoi(digits)
	return n, true
}

// TitleFolder возвращает ближайшую папку-предка файла, которая не является
// папкой сезона: именно она называет сериал («Show/Сезон 1/серия.mkv» → «Show»).
func TitleFolder(path string) string {
	dir := filepath.Dir(path)
	for {
		if _, inSeason := SeasonFolder(filepath.Base(dir)); !inSeason {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// CleanTitle removes bracketed release tags, separators and known tag words.
func CleanTitle(s string) string { return cleanTitle(s) }

// cleanTitle removes bracketed release tags, separators and known tag words.
func cleanTitle(s string) string {
	s = rxBracket.ReplaceAllStringFunc(s, func(m string) string {
		inner := strings.Trim(m, "[](){}")
		if inner == "" || rxTagToken.MatchString(inner) {
			return " "
		}
		return " " + inner + " "
	})
	s = strings.NewReplacer(".", " ", "_", " ", "+", " ").Replace(s)
	fields := strings.Fields(s)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.Trim(f, "-–—,;:!?\"'")
		if f == "" || rxTagToken.MatchString(f) {
			continue
		}
		out = append(out, f)
	}
	return strings.Join(out, " ")
}
