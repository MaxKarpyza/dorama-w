package serialy

import (
	"context"
	"errors"
	"strings"

	"doramaw/internal/models"
)

// Title возвращает карточку сериала: данные страницы сериала, сезоны,
// переводы и актёрский состав. Сезоны и переводы берутся из уже прогретого
// кэша тайтла; ошибки их загрузки игнорируются — списки остаются пустыми.
func (p *Provider) Title(ctx context.Context, id string) (*models.TitleDetails, error) {
	data, err := p.fetchTitleData(ctx, id)
	if err != nil {
		return nil, err
	}
	tp := data.page
	if tp == nil {
		return nil, errors.New("serialy: страница сериала не разобрана")
	}

	var t models.Title
	t.ID = id
	t.Provider = providerID
	t.Name = strings.TrimSpace(nameYearTailRe.ReplaceAllString(tp.Name, ""))
	t.OriginalName = tp.OriginalName
	t.Overview = tp.Description
	t.PosterPath = tp.Poster
	t.BackdropPath = tp.Poster
	t.Year = tp.Year
	t.VoteAverage = tp.Rating
	t.VoteCount = tp.Votes
	t.Kind = "series"
	t.Adult = strings.Contains(tp.Age, "18")
	if tp.Country != "" {
		t.Countries = []string{tp.Country}
	}
	for _, g := range tp.Genres {
		if gid := genreID(g); gid > 0 {
			t.Genres = append(t.Genres, models.Genre{ID: gid, Name: g})
		}
	}
	seasonSeen := make(map[int]bool)
	epSeen := make(map[[2]int]bool)
	for _, m := range data.media {
		seasonSeen[m.Season] = true
		epSeen[[2]int{m.Season, m.Episode}] = true
	}
	t.Seasons = len(seasonSeen)
	t.Episodes = len(epSeen)
	t.AiredEpisodes = len(epSeen)

	out := &models.TitleDetails{Title: t}
	out.PosterLarge = tp.Poster
	out.Runtime = tp.RuntimeMin
	out.Cast = make([]models.CastMember, 0, len(tp.Actors))
	for i, actor := range tp.Actors {
		out.Cast = append(out.Cast, models.CastMember{Name: actor, Order: i})
	}
	out.SeasonList = []models.SeasonSummary{}
	if seasons, err := p.Seasons(ctx, id); err == nil {
		out.SeasonList = seasons
	}
	out.Translations = []models.Translation{}
	if tracks, err := p.Tracks(ctx, id); err == nil {
		out.Translations = tracks
	}
	out.Similar = []models.Title{}
	out.Recommendations = []models.Title{}
	out.WatchProviders = []models.WatchProvider{}
	return out, nil
}
