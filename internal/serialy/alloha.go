package serialy

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// AllohaItem — версия серии из каталога плеера Alloha.
type AllohaItem struct {
	FileID      string // id (узел), не id_file
	VoiceTag    string // id_translation
	Translation string // translation
	Quality     string // quality
	Season      int    // seasons (фолбэк season); нет — 0
	Episode     int    // episode; нет — 0
}

// Блок с каталогом на странице плеера: fileList, фолбэк — config.
var (
	allohaFileListRe = regexp.MustCompile(`(?:const|var|let)?\s*fileList\s*=\s*JSON\.parse\('((?:[^'\\]|\\.)*)'\)`)
	allohaConfigRe   = regexp.MustCompile(`(?:const|var|let)?\s*config\s*=\s*JSON\.parse\('((?:[^'\\]|\\.)*)'\)`)
)

// ParseAllohaPage разбирает HTML страницы плеера Alloha и возвращает каталог версий.
func ParseAllohaPage(page []byte) ([]AllohaItem, error) {
	m := allohaFileListRe.FindSubmatch(page)
	if m == nil {
		m = allohaConfigRe.FindSubmatch(page)
	}
	if m == nil {
		return nil, errors.New("alloha: каталог не найден")
	}
	var doc any
	if err := json.Unmarshal([]byte(allohaUnescapeJS(string(m[1]))), &doc); err != nil {
		return nil, fmt.Errorf("alloha: %w", err)
	}
	var items []AllohaItem
	seen := make(map[string]bool)
	allohaWalk(doc, &items, seen)
	return items, nil
}

// allohaUnescapeJS разворачивает экранирование JS-строки: \' → ' и \\ → \.
// Остальные \x остаются как есть — их разберёт json.
func allohaUnescapeJS(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '\'' || s[i+1] == '\\') {
			b.WriteByte(s[i+1])
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// allohaWalk рекурсивно обходит значение и собирает узлы-версии.
// Ключи map обходятся отсортированными, чтобы порядок результатов был детерминированным.
func allohaWalk(v any, items *[]AllohaItem, seen map[string]bool) {
	switch node := v.(type) {
	case map[string]any:
		if it, ok := allohaNodeItem(node); ok {
			key := it.FileID + "\x00" + it.VoiceTag
			if !seen[key] {
				seen[key] = true
				*items = append(*items, it)
			}
		}
		keys := make([]string, 0, len(node))
		for k := range node {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			allohaWalk(node[k], items, seen)
		}
	case []any:
		for _, child := range node {
			allohaWalk(child, items, seen)
		}
	}
}

// allohaNodeItem извлекает узел-версию: объект с ключами id и id_translation.
// Узлы без FileID или VoiceTag не считаются.
func allohaNodeItem(node map[string]any) (AllohaItem, bool) {
	idRaw, okID := node["id"]
	tagRaw, okTag := node["id_translation"]
	if !okID || !okTag {
		return AllohaItem{}, false
	}
	item := AllohaItem{
		FileID:      allohaText(idRaw),
		VoiceTag:    allohaText(tagRaw),
		Translation: allohaText(node["translation"]),
		Quality:     allohaText(node["quality"]),
		Episode:     allohaInt(node["episode"]),
	}
	if item.FileID == "" || item.VoiceTag == "" {
		return AllohaItem{}, false
	}
	if v, ok := node["seasons"]; ok {
		item.Season = allohaInt(v)
	} else {
		item.Season = allohaInt(node["season"])
	}
	return item, true
}

// allohaText приводит значение к строке: строка как есть, число через strconv;
// bool и null пропускаются.
func allohaText(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// allohaInt приводит число к int; не-число — 0.
func allohaInt(v any) int {
	if f, ok := v.(float64); ok {
		return int(f)
	}
	return 0
}
