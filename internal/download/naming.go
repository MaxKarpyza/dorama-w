package download

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// EpisodeBaseName returns the canonical file stem for a downloaded episode:
// "Название - Серия 07" (or "Название - S02 - Серия 07" for later seasons).
func EpisodeBaseName(titleName string, season, episode int) string {
	name := sanitizeName(titleName)
	if name == "" {
		name = "video"
	}
	if episode <= 0 {
		return name
	}
	if season > 1 {
		return fmt.Sprintf("%s - S%02d - Серия %02d", name, season, episode)
	}
	return fmt.Sprintf("%s - Серия %02d", name, episode)
}

// EpisodeFileName is EpisodeBaseName with the .mp4 extension.
func EpisodeFileName(titleName string, season, episode int) string {
	return EpisodeBaseName(titleName, season, episode) + ".mp4"
}

var (
	reLabelPrefix = regexp.MustCompile(`^S\d{1,3}E\d{1,4}\s*·\s*(.+)$`)
	reCanonical   = regexp.MustCompile(`(?i)^.+? - (?:S(\d{1,3}) - )?Серия (\d{1,4})((?: \[[^\[\]]*\])?(?: \(\d+\))?)$`)
	reSxxEyySerie = regexp.MustCompile(`(?i)^.+? - S(\d{1,3})E(\d{1,4})\s+серия((?: \[[^\[\]]*\])?(?: \(\d+\))?)$`)
	reSxxEyy      = regexp.MustCompile(`(?i)^.+? S(\d{1,3})E(\d{1,4})((?: \[[^\[\]]*\])?(?: \(\d+\))?)$`)
	reTitleNSerie = regexp.MustCompile(`(?i)^.+? - (\d{1,4})\s+серия((?: \[[^\[\]]*\])?(?: \(\d+\))?)$`)
	reNSerie      = regexp.MustCompile(`(?i)^(\d{1,4})\s+серия((?: \[[^\[\]]*\])?(?: \(\d+\))?)$`)
	reEyy         = regexp.MustCompile(`(?i)^.+? E(\d{1,4})((?: \[[^\[\]]*\])?(?: \(\d+\))?)$`)
	reSeries      = regexp.MustCompile(`(?i)^Серия (\d{1,4})((?: \[[^\[\]]*\])?(?: \(\d+\))?)$`)
	reEp          = regexp.MustCompile(`(?i)^ep\s*(\d{1,4})((?: \[[^\[\]]*\])?(?: \(\d+\))?)$`)
	reDoramaWTag  = regexp.MustCompile(`\[(?:озвучка|субтитры)-`)
)

// parseEpisodeStem extracts the season/episode numbers and any translation or
// duplicate suffix from a downloaded file stem. It understands both the
// current format and the legacy ones ("Название S01E07", "Название - 7 серия",
// "7 серия", "ep7", "Серия 7").
func parseEpisodeStem(stem string) (season, episode int, suffix string, ok bool) {
	if m := reCanonical.FindStringSubmatch(stem); m != nil {
		season = 1
		if m[1] != "" {
			season, _ = strconv.Atoi(m[1])
		}
		episode, _ = strconv.Atoi(m[2])
		return season, episode, m[3], episode > 0
	}
	if m := reSxxEyySerie.FindStringSubmatch(stem); m != nil {
		season, _ = strconv.Atoi(m[1])
		episode, _ = strconv.Atoi(m[2])
		return season, episode, m[3], episode > 0
	}
	if m := reSxxEyy.FindStringSubmatch(stem); m != nil {
		season, _ = strconv.Atoi(m[1])
		episode, _ = strconv.Atoi(m[2])
		return season, episode, m[3], episode > 0
	}
	if m := reTitleNSerie.FindStringSubmatch(stem); m != nil {
		episode, _ = strconv.Atoi(m[1])
		return 1, episode, m[2], episode > 0
	}
	if m := reNSerie.FindStringSubmatch(stem); m != nil {
		episode, _ = strconv.Atoi(m[1])
		return 1, episode, m[2], episode > 0
	}
	if m := reEyy.FindStringSubmatch(stem); m != nil {
		episode, _ = strconv.Atoi(m[1])
		return 1, episode, m[2], episode > 0
	}
	if m := reSeries.FindStringSubmatch(stem); m != nil {
		episode, _ = strconv.Atoi(m[1])
		return 1, episode, m[2], episode > 0
	}
	if m := reEp.FindStringSubmatch(stem); m != nil {
		episode, _ = strconv.Atoi(m[1])
		return 1, episode, m[2], episode > 0
	}
	return 0, 0, "", false
}

// hasDownloadSignature reports whether a folder looks like it contains files
// created by DoramaW, so unrelated user videos are never renamed.
func hasDownloadSignature(names []string) bool {
	epFiles := 0
	for _, name := range names {
		if reDoramaWTag.MatchString(name) {
			return true
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		for _, re := range []*regexp.Regexp{reCanonical, reSxxEyySerie, reSxxEyy, reEyy, reSeries, reTitleNSerie} {
			if re.MatchString(stem) {
				return true
			}
		}
		if reEp.MatchString(stem) {
			epFiles++
		}
	}
	// A pack of "ep1.mp4", "ep2.mp4", ... is a series too, but a single
	// stray "ep1" in a mixed folder is not enough to touch anything.
	return epFiles >= 2
}

// NormalizeDownloads walks the download folder and renames every episode
// file that still uses an old naming scheme to the canonical one. It runs in
// the background at startup so existing downloads stay consistent.
func (m *Manager) NormalizeDownloads() {
	root := m.settings().DownloadDir
	if root == "" {
		return
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	changed := false
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if m.normalizeTitleDir(e.Name(), filepath.Join(root, e.Name())) {
			changed = true
		}
	}
	if changed {
		m.emit("library:changed", nil)
	}
}

func (m *Manager) normalizeTitleDir(title, dir string) bool {
	files, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		if !f.IsDir() {
			names = append(names, f.Name())
		}
	}
	if !hasDownloadSignature(names) {
		return false
	}
	changed := false
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		name := f.Name()
		ext := filepath.Ext(name)
		if !strings.EqualFold(ext, ".mp4") {
			continue
		}
		stem := strings.TrimSuffix(name, ext)
		season, episode, suffix, ok := parseEpisodeStem(stem)
		if !ok {
			continue
		}
		want := EpisodeBaseName(title, season, episode) + suffix + ".mp4"
		if want == name {
			continue
		}
		src := filepath.Join(dir, name)
		dst := filepath.Join(dir, want)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := os.Rename(src, dst); err != nil {
			continue
		}
		changed = true
		_ = m.store.SetLocalFilePath(src, dst)
		_ = m.store.SetJobOutputPath(src, dst)

		oldSub := strings.TrimSuffix(src, ext) + ".vtt"
		newSub := strings.TrimSuffix(dst, ext) + ".vtt"
		if _, err := os.Stat(oldSub); err == nil {
			if _, err := os.Stat(newSub); os.IsNotExist(err) {
				_ = os.Rename(oldSub, newSub)
			}
		}
	}
	return changed
}

// titleFromLabel recovers a readable title from an episode label such as
// "S01E07 · КОМНАТА ДИДИ" when the title row is unavailable.
func titleFromLabel(label string) string {
	if m := reLabelPrefix.FindStringSubmatch(label); m != nil {
		return m[1]
	}
	return label
}
