package serialy

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"time"

	"doramaw/internal/models"
)

const (
	titleTTL      = 10 * time.Minute
	titleCacheMax = 200
)

// cvhAPIBase — база запросов плейлиста плеера CDNVideoHub.
var cvhAPIBase = "https://plapi.cdnvideohub.com/api/v1/player/sv"

// episodePlayers — плееры в порядке обхода карточки и разбора спорных серий.
var episodePlayers = []string{"cvh", "alloha", "obrut"}

// playerSources — номер и имя источника по плееру.
var playerSources = map[string]struct {
	id   int
	name string
}{
	"cvh":    {1, "CDNVideoHub"},
	"alloha": {2, "Alloha"},
	"obrut":  {3, "Obrut"},
}

// titleEntry — карточка тайтла в кэше провайдера.
type titleEntry struct {
	data    *titleData
	fetched time.Time
}

// titleData — серия, переводы и страница тайтла.
type titleData struct {
	page   *TitlePage
	media  []mediaRef
	voices []string // уникальные имена переводов в порядке появления
}

// mediaRef — одна версия серии: перевод из конкретного плеера.
type mediaRef struct {
	Season   int
	Episode  int
	Voice    string
	Kind     string // "voice" | "subtitles"
	Player   string // "cvh" | "alloha" | "obrut"
	URL      string
	FileID   int // alloha: id (file), для bnsi
	VoiceTag int // alloha: id_translation
}

// fetchTitleData возвращает серии и переводы тайтла из кэша или с сайта.
func (p *Provider) fetchTitleData(ctx context.Context, id string) (*titleData, error) {
	p.mu.RLock()
	e, ok := p.titles[id]
	p.mu.RUnlock()
	if ok && time.Since(e.fetched) < titleTTL {
		return e.data, nil
	}
	body, err := p.c.Get(ctx, "/"+id+"-.html")
	if err != nil {
		return nil, err
	}
	tp := ParseTitlePage(body)
	data, err := buildTitleData(ctx, p.c, tp)
	if err != nil {
		return nil, err
	}
	data.page = &tp
	p.titleCachePut(id, titleEntry{data: data, fetched: time.Now()})
	return data, nil
}

// buildTitleData собирает серии из всех плееров страницы: сначала cvh,
// затем alloha, затем obrut; внутри одного kind — в порядке страницы.
// Ошибку одного плеера игнорируем и идём к следующему.
func buildTitleData(ctx context.Context, c *Client, tp TitlePage) (*titleData, error) {
	var media []mediaRef
	for _, kind := range episodePlayers {
		for _, pl := range tp.Players {
			if pl.Kind != kind {
				continue
			}
			items, err := playerMedia(ctx, c, pl)
			if err != nil {
				continue
			}
			media = append(media, items...)
		}
	}
	if len(media) == 0 {
		return nil, errors.New("serialy: не удалось получить серии")
	}

	// Дедупликация по (Season, Episode, Voice, Player, URL).
	seen := make(map[string]bool, len(media))
	deduped := make([]mediaRef, 0, len(media))
	for _, m := range media {
		key := fmt.Sprintf("%d\x00%d\x00%s\x00%s\x00%s", m.Season, m.Episode, m.Voice, m.Player, m.URL)
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, m)
	}
	sort.SliceStable(deduped, func(i, j int) bool {
		a, b := deduped[i], deduped[j]
		if a.Season != b.Season {
			return a.Season < b.Season
		}
		if a.Episode != b.Episode {
			return a.Episode < b.Episode
		}
		if a.Voice != b.Voice {
			return a.Voice < b.Voice
		}
		return playerRank(a.Player) < playerRank(b.Player)
	})

	var voices []string
	seenVoice := make(map[string]bool)
	for _, m := range deduped {
		if !seenVoice[m.Voice] {
			seenVoice[m.Voice] = true
			voices = append(voices, m.Voice)
		}
	}
	return &titleData{media: deduped, voices: voices}, nil
}

// playerMedia достаёт версии серии из одного плеера.
func playerMedia(ctx context.Context, c *Client, pl Player) ([]mediaRef, error) {
	switch pl.Kind {
	case "cvh":
		return cvhMedia(ctx, c, pl)
	case "alloha":
		return allohaMedia(ctx, c, pl)
	case "obrut":
		return obrutMedia(ctx, c, pl)
	}
	return nil, fmt.Errorf("serialy: неизвестный плеер %q", pl.Kind)
}

// cvhMedia запрашивает плейлист CDNVideoHub и превращает его в mediaRef.
func cvhMedia(ctx context.Context, c *Client, pl Player) ([]mediaRef, error) {
	u := fmt.Sprintf("%s/playlist?pub=%s&aggr=%s&id=%s",
		cvhAPIBase, url.QueryEscape(pl.Pub), url.QueryEscape(pl.Aggr), url.QueryEscape(pl.TitleID))
	body, err := c.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	_, items, err := ParseCDNVideoHub(body)
	if err != nil {
		return nil, err
	}
	out := make([]mediaRef, 0, len(items))
	for _, it := range items {
		out = append(out, mediaRef{
			Season: it.Season, Episode: it.Episode, Voice: it.Voice,
			Kind:   subtitleKind(IsSubtitlesVoice(it.VoiceType, it.Voice)),
			Player: "cvh", URL: it.URL,
		})
	}
	return out, nil
}

// allohaMedia загружает страницу плеера Alloha и превращает каталог в mediaRef.
func allohaMedia(ctx context.Context, c *Client, pl Player) ([]mediaRef, error) {
	body, err := c.Get(ctx, pl.URL)
	if err != nil {
		return nil, err
	}
	items, err := ParseAllohaPage(body)
	if err != nil {
		return nil, err
	}
	out := make([]mediaRef, 0, len(items))
	for _, it := range items {
		fileID, _ := strconv.Atoi(it.FileID)
		tag, _ := strconv.Atoi(it.VoiceTag)
		out = append(out, mediaRef{
			Season: it.Season, Episode: it.Episode, Voice: it.Translation,
			Kind:   subtitleKind(IsSubtitlesVoice("", it.Translation)),
			Player: "alloha", URL: pl.URL,
			FileID: fileID, VoiceTag: tag,
		})
	}
	return out, nil
}

// obrutMedia загружает страницу плеера Obrut и превращает конфиг в mediaRef.
func obrutMedia(ctx context.Context, c *Client, pl Player) ([]mediaRef, error) {
	body, err := c.Get(ctx, pl.URL)
	if err != nil {
		return nil, err
	}
	items, err := ParseObrutPage(body)
	if err != nil {
		return nil, err
	}
	out := make([]mediaRef, 0, len(items))
	for _, it := range items {
		out = append(out, mediaRef{
			Season: it.Season, Episode: it.Episode, Voice: it.Voice,
			Kind:   subtitleKind(IsSubtitlesVoice("", it.Voice)),
			Player: "obrut", URL: it.URL,
		})
	}
	return out, nil
}

// subtitleKind возвращает тип дорожки: субтитры или озвучка.
func subtitleKind(isSubtitles bool) string {
	if isSubtitles {
		return "subtitles"
	}
	return "voice"
}

// playerRank возвращает место плеера в порядке cvh → alloha → obrut.
func playerRank(kind string) int {
	for i, k := range episodePlayers {
		if k == kind {
			return i
		}
	}
	return len(episodePlayers)
}

// voiceIDs выдаёт ID переводам из общей нумерации: отсортированные имена,
// ID = индекс+1.
func voiceIDs(voices []string) map[string]int {
	sorted := append([]string(nil), voices...)
	sort.Strings(sorted)
	out := make(map[string]int, len(sorted))
	for i, v := range sorted {
		out[v] = i + 1
	}
	return out
}

// Seasons возвращает сезоны тайтла с числом серий по возрастанию сезона.
func (p *Provider) Seasons(ctx context.Context, id string) ([]models.SeasonSummary, error) {
	data, err := p.fetchTitleData(ctx, id)
	if err != nil {
		return nil, err
	}
	var seasons []int
	counts := make(map[int]int)
	for i, m := range data.media {
		if i > 0 && m.Season == data.media[i-1].Season && m.Episode == data.media[i-1].Episode {
			continue // та же серия, другой перевод
		}
		if _, ok := counts[m.Season]; !ok {
			seasons = append(seasons, m.Season)
		}
		counts[m.Season]++
	}
	out := make([]models.SeasonSummary, 0, len(seasons))
	for _, s := range seasons {
		out = append(out, models.SeasonSummary{
			Season: s, Name: fmt.Sprintf("Сезон %d", s), EpisodeCount: counts[s],
		})
	}
	return out, nil
}

// Season возвращает серии тайтла: season <= 0 — все серии, иначе только этот сезон.
func (p *Provider) Season(ctx context.Context, id string, season int) (*models.Season, error) {
	data, err := p.fetchTitleData(ctx, id)
	if err != nil {
		return nil, err
	}
	out := &models.Season{Season: season, Episodes: []models.Episode{}}
	if season <= 0 {
		out.Season = data.media[0].Season
	}
	if out.Season > 0 {
		out.Name = fmt.Sprintf("Сезон %d", out.Season)
	}

	type epKey struct {
		season  int
		episode int
	}
	var order []epKey
	seen := make(map[epKey]bool)
	kinds := make(map[epKey]map[string]bool)
	for _, m := range data.media {
		if season > 0 && m.Season != season {
			continue
		}
		k := epKey{m.Season, m.Episode}
		if !seen[k] {
			seen[k] = true
			order = append(order, k)
		}
		if kinds[k] == nil {
			kinds[k] = map[string]bool{}
		}
		kinds[k][m.Kind] = true
	}
	for _, k := range order {
		var types []string
		if kinds[k]["voice"] {
			types = append(types, "voice")
		}
		if kinds[k]["subtitles"] {
			types = append(types, "subtitles")
		}
		out.Episodes = append(out.Episodes, models.Episode{
			ID:     strconv.Itoa(k.season*10000 + k.episode),
			Season: k.season,
			Number: k.episode,
			Name:   fmt.Sprintf("Серия %d", k.episode),
			Types:  types,
		})
	}
	return out, nil
}

// Tracks возвращает все переводы тайтла: озвучки и субтитры.
func (p *Provider) Tracks(ctx context.Context, id string) ([]models.Translation, error) {
	data, err := p.fetchTitleData(ctx, id)
	if err != nil {
		return nil, err
	}
	hasVoice := make(map[string]bool)
	for _, m := range data.media {
		if m.Kind == "voice" {
			hasVoice[m.Voice] = true
		}
	}
	ids := voiceIDs(data.voices)
	out := make([]models.Translation, 0, len(data.voices))
	for _, v := range data.voices {
		kind := "subtitles"
		if hasVoice[v] {
			kind = "voice"
		}
		out = append(out, models.Translation{ID: ids[v], Title: v, Type: kind})
	}
	return out, nil
}

// titlePageURL возвращает адрес страницы сериала на сайте.
func titlePageURL(id string) string {
	if id == "" {
		return ""
	}
	return baseURL + "/" + id + "-.html"
}

// EpisodeTranslationsAt возвращает переводы серии с источниками видео:
// для каждого перевода источники в порядке плееров cvh → alloha → obrut.
func (p *Provider) EpisodeTranslationsAt(ctx context.Context, id string, season, episode int) ([]models.Translation, error) {
	data, err := p.fetchTitleData(ctx, id)
	if err != nil {
		return nil, err
	}
	var order []string
	byVoice := make(map[string][]mediaRef)
	for _, m := range data.media {
		if m.Season != season || m.Episode != episode {
			continue
		}
		if _, ok := byVoice[m.Voice]; !ok {
			order = append(order, m.Voice)
		}
		byVoice[m.Voice] = append(byVoice[m.Voice], m)
	}
	ids := voiceIDs(data.voices)
	out := make([]models.Translation, 0, len(order))
	for _, voice := range order {
		list := byVoice[voice]
		tr := models.Translation{ID: ids[voice], Title: voice, Type: mediaKind(list)}
		for _, m := range list {
			src := playerSources[m.Player]
			tr.Sources = append(tr.Sources, models.TranslationSource{
				SourceID:     src.id,
				SourceName:   src.name,
				URL:          m.URL,
				Referer:      titlePageURL(id),
				LinkID:       m.VoiceTag,
				EpisodeID:    m.FileID,
				Downloadable: true,
			})
		}
		out = append(out, tr)
	}
	return out, nil
}

// mediaKind возвращает тип перевода из дорожек: если имя встречается и как
// озвучка, и как субтитры, приоритет у озвучки.
func mediaKind(list []mediaRef) string {
	for _, m := range list {
		if m.Kind == "voice" {
			return "voice"
		}
	}
	return "subtitles"
}

// ReleaseSources возвращает переводы уровня релиза: у сериалов их нет —
// источники видео живут в переводах серий.
func (p *Provider) ReleaseSources(ctx context.Context, id string) ([]models.Translation, error) {
	return []models.Translation{}, nil
}

// titleCachePut кладёт карточку в кэш; при переполнении удаляется самая старая.
func (p *Provider) titleCachePut(id string, e titleEntry) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.titles == nil {
		p.titles = map[string]titleEntry{}
	}
	p.titles[id] = e
	for len(p.titles) > titleCacheMax {
		oldest := ""
		var oldestAt time.Time
		first := true
		for k, v := range p.titles {
			if first || v.fetched.Before(oldestAt) {
				oldest, oldestAt, first = k, v.fetched, false
			}
		}
		delete(p.titles, oldest)
	}
}
