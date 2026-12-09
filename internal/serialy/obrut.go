package serialy

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ObrutItem — один дорожкой перевода из конфига плеера Obrut.
type ObrutItem struct {
	Season  int    // индекс сезона в file[] + 1
	Episode int    // индекс серии в folder[] + 1
	Voice   string // очищенное имя перевода
	URL     string // лучший поток
}

// Конфиг плеера: new Player("<base64 с мусором вида //…=>").
var obrutPlayerRe = regexp.MustCompile(`new\s+Player\("([^"]+)"\)`)

// Поток в поле file: «[1080p]https://…,[720p]https://…».
var obrutStreamRe = regexp.MustCompile(`(?:^|,)\[([^\]]+)\](https?://[^,]+)`)

// Марка перевода в начале имени: «(RU)», «(EN)», регистр не важен.
var obrutVoiceMarkRe = regexp.MustCompile(`(?i)^\((?:ru|en)\)`)

// Приоритет качества при выборе лучшего потока.
var obrutQualityPriority = []string{"1080p", "720p", "480p", "360p", "240p", "auto"}

type obrutConfig struct {
	File []struct {
		Title  string `json:"title"`
		Folder []struct {
			Title  string `json:"title"`
			Folder []struct {
				Title string `json:"title"`
				File  string `json:"file"`
			} `json:"folder"`
		} `json:"folder"`
	} `json:"file"`
}

// ParseObrutPage разбирает конфиг плеера Obrut со страницы.
func ParseObrutPage(page []byte) ([]ObrutItem, error) {
	m := obrutPlayerRe.FindSubmatch(page)
	if m == nil {
		return nil, errors.New("obrut: конфиг не найден")
	}
	s := string(m[1])
	if s == "" {
		return nil, errors.New("obrut: пустой конфиг")
	}
	s = s[1:] // отбрасываем первый символ

	// Обрезаем всё до начала base64 от {"lang".
	if i := strings.Index(s, "eyJsYW5nIjoi"); i >= 0 {
		s = s[i:]
	}

	// Вырезаем мусорные фрагменты «//…=», вставленные в base64.
	for {
		i := strings.Index(s, "//")
		if i < 0 {
			break
		}
		j := strings.Index(s[i+2:], "=")
		if j < 0 {
			break
		}
		s = s[:i] + s[i+2+j+1:]
	}

	// Дополняем до длины, кратной 4.
	if r := len(s) % 4; r != 0 {
		s += strings.Repeat("=", 4-r)
	}

	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("obrut: %w", err)
	}

	js, err := obrutExtractJSON(string(data))
	if err != nil {
		return nil, fmt.Errorf("obrut: %w", err)
	}

	var cfg obrutConfig
	if err := json.Unmarshal([]byte(js), &cfg); err != nil {
		return nil, fmt.Errorf("obrut: %w", err)
	}

	var items []ObrutItem
	seen := make(map[ObrutItem]struct{})
	for i, season := range cfg.File {
		for j, ep := range season.Folder {
			for _, track := range ep.Folder {
				streamURL := bestObrutStream(track.File)
				if streamURL == "" {
					continue
				}
				it := ObrutItem{
					Season:  i + 1,
					Episode: j + 1,
					Voice:   cleanObrutVoice(track.Title),
					URL:     streamURL,
				}
				if _, ok := seen[it]; ok {
					continue
				}
				seen[it] = struct{}{}
				items = append(items, it)
			}
		}
	}
	return items, nil
}

// obrutExtractJSON вырезает сбалансированный JSON: от «{"lang"» или первой «{»,
// с учётом кавычек и экранированных «\"».
func obrutExtractJSON(text string) ([]byte, error) {
	start := strings.Index(text, `{"lang"`)
	if start < 0 {
		start = strings.IndexByte(text, '{')
	}
	if start < 0 {
		return nil, errors.New("json не найден")
	}
	depth := 0
	inStr := false
	escaped := false
	for i := 0; i < len(text)-start; i++ {
		c := text[start+i]
		if inStr {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				return []byte(text[start : start+i+1]), nil
			}
			if depth < 0 {
				return nil, errors.New("json не сбалансирован")
			}
		}
	}
	return nil, errors.New("json не завершён")
}

// cleanObrutVoice очищает имя перевода: убирает марку «(RU)»/«(EN)» в начале,
// оставляет часть после последнего «|», обрезает пробелы.
func cleanObrutVoice(title string) string {
	v := obrutVoiceMarkRe.ReplaceAllString(strings.TrimSpace(title), "")
	if i := strings.LastIndex(v, "|"); i >= 0 {
		v = v[i+1:]
	}
	return strings.TrimSpace(v)
}

// bestObrutStream выбирает лучший поток из поля file по приоритету качества,
// иначе — первый URL. Пустой file или отсутствие URL дают пустую строку.
func bestObrutStream(file string) string {
	matches := obrutStreamRe.FindAllStringSubmatch(file, -1)
	if len(matches) == 0 {
		return ""
	}
	for _, quality := range obrutQualityPriority {
		for _, m := range matches {
			if strings.EqualFold(m[1], quality) {
				return strings.TrimSpace(m[2])
			}
		}
	}
	return strings.TrimSpace(matches[0][2])
}
