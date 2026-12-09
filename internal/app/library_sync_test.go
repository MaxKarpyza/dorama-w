package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"doramaw/internal/models"
	"doramaw/internal/store"
)

// stubFinder — заглушка каталога для прохода синхронизации.
type stubFinder struct {
	page    models.Page
	season  *models.Season
	err     error
	searchN int
}

func (s *stubFinder) Search(ctx context.Context, query string, page int) (models.Page, error) {
	s.searchN++
	if s.err != nil {
		return models.Page{}, s.err
	}
	return s.page, nil
}

func (s *stubFinder) Season(ctx context.Context, id string, season int) (*models.Season, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.season == nil {
		return &models.Season{Episodes: []models.Episode{}}, nil
	}
	return s.season, nil
}

func TestSyncUnmatched(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	dir := filepath.Join(t.TempDir(), "Близкие друзья (2000)", "Сезон 1")
	var paths []string
	for i := 1; i <= 3; i++ {
		p := filepath.Join(dir, fmt.Sprintf("Близкие друзья - Серия %02d.mkv", i))
		paths = append(paths, p)
		if _, err := st.UpsertLocalFile(models.LocalFile{Path: p, Season: 1, Episode: i}); err != nil {
			t.Fatal(err)
		}
	}

	stub := &stubFinder{
		page: models.Page{Page: 1, TotalPages: 1, Items: []models.Title{
			{ID: "adrama:7", Name: "Близкие друзья", OriginalName: "Queer as Folk", Kind: "series", PosterPath: "/p.jpg"},
		}},
		season: &models.Season{Season: 1, Episodes: []models.Episode{
			{Season: 1, Number: 1}, {Season: 1, Number: 2}, {Season: 1, Number: 3},
			{Season: 1, Number: 4}, {Season: 1, Number: 5},
		}},
	}

	a := &App{Store: st}
	res := a.syncUnmatched(context.Background(), stub)

	if res.Groups != 1 || res.Matched != 1 {
		t.Fatalf("групп=%d совпало=%d; want 1/1", res.Groups, res.Matched)
	}
	item := res.Items[0]
	if item.TitleID != "adrama:7" || item.TitleName != "Близкие друзья" {
		t.Errorf("item = %+v", item)
	}
	if item.Score < 0.95 {
		t.Errorf("score %f < 0.95", item.Score)
	}
	if item.Poster != "/p.jpg" {
		t.Errorf("poster = %q", item.Poster)
	}
	if !item.EpisodesChecked || item.EpisodesTotal != 5 || item.EpisodesPresent != 3 || item.EpisodesMissing != 2 {
		t.Errorf("эпизоды: checked=%v total=%d present=%d missing=%d",
			item.EpisodesChecked, item.EpisodesTotal, item.EpisodesPresent, item.EpisodesMissing)
	}
	if len(item.MissingEpisodes) != 2 || item.MissingEpisodes[0] != "S01E04" || item.MissingEpisodes[1] != "S01E05" {
		t.Errorf("missing = %v; want [S01E04 S01E05]", item.MissingEpisodes)
	}
	if item.Attached != 3 {
		t.Errorf("attached = %d; want 3", item.Attached)
	}
	for _, p := range paths {
		f, err := st.LocalFileByPath(p)
		if err != nil || f == nil {
			t.Fatalf("файл %s: %v", p, err)
		}
		if f.TitleID != "adrama:7" || f.MatchedBy != "fuzzy" {
			t.Errorf("%s: titleId=%q matchedBy=%q; want adrama:7/fuzzy", p, f.TitleID, f.MatchedBy)
		}
	}
}

// Совпадение ниже порога не привязывает файлы и не роняет проход.
func TestSyncUnmatchedBelowThreshold(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p := filepath.Join(t.TempDir(), "Неизвестный сериал", "Серия 01.mkv")
	if _, err := st.UpsertLocalFile(models.LocalFile{Path: p, Season: 1, Episode: 1}); err != nil {
		t.Fatal(err)
	}
	stub := &stubFinder{
		page: models.Page{Page: 1, TotalPages: 1, Items: []models.Title{
			{ID: "adrama:8", Name: "Совсем другое имя", Kind: "series"},
		}},
	}

	a := &App{Store: st}
	res := a.syncUnmatched(context.Background(), stub)

	if res.Matched != 0 || len(res.Items) != 0 {
		t.Fatalf("matched = %d; want 0", res.Matched)
	}
	if stub.searchN == 0 {
		t.Error("поиск каталога не выполнялся")
	}
	f, err := st.LocalFileByPath(p)
	if err != nil || f == nil {
		t.Fatal(err)
	}
	if f.TitleID != "" {
		t.Errorf("файл привязан без совпадения: %q", f.TitleID)
	}
}

// Снапшот тайтлов находится офлайн: сетевой поиск не вызывается.
func TestSyncUnmatchedSnapshot(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.UpsertTitle(models.Title{
		ID: "adrama:3", Name: "Истина в костях", OriginalName: "Truth in Bones", Kind: "series",
	}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "Истина в костях", "Истина в костях - Серия 07.mkv")
	if _, err := st.UpsertLocalFile(models.LocalFile{Path: p, Season: 1, Episode: 7}); err != nil {
		t.Fatal(err)
	}
	stub := &stubFinder{season: &models.Season{Episodes: []models.Episode{
		{Season: 1, Number: 7}, {Season: 1, Number: 8},
	}}}

	a := &App{Store: st}
	res := a.syncUnmatched(context.Background(), stub)

	if res.Matched != 1 || res.Items[0].TitleID != "adrama:3" {
		t.Fatalf("res = %+v", res)
	}
	if stub.searchN != 0 {
		t.Errorf("сетевой поиск вызван %d раз; want 0", stub.searchN)
	}
	if res.Items[0].EpisodesMissing != 1 || res.Items[0].MissingEpisodes[0] != "S01E08" {
		t.Errorf("missing = %v", res.Items[0].MissingEpisodes)
	}
}

// Фильмы не проверяются на наличие серий.
func TestSyncUnmatchedMovie(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p := filepath.Join(t.TempDir(), "Фильм.mkv")
	if _, err := st.UpsertLocalFile(models.LocalFile{Path: p}); err != nil {
		t.Fatal(err)
	}
	stub := &stubFinder{
		page: models.Page{Page: 1, TotalPages: 1, Items: []models.Title{
			{ID: "adrama:9", Name: "Фильм", Kind: "movie"},
		}},
		season: &models.Season{Episodes: []models.Episode{{Season: 1, Number: 1}}},
	}

	a := &App{Store: st}
	res := a.syncUnmatched(context.Background(), stub)

	if res.Matched != 1 {
		t.Fatalf("matched = %d; want 1", res.Matched)
	}
	if res.Items[0].EpisodesChecked || res.Items[0].EpisodesTotal != 0 {
		t.Errorf("у фильма проверка серий должна пропускаться: %+v", res.Items[0])
	}
	if res.Items[0].Attached != 1 {
		t.Errorf("attached = %d; want 1", res.Items[0].Attached)
	}
}

// Сбой каталога не привязывает файлы и не прерывает проход.
func TestSyncUnmatchedCatalogError(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p := filepath.Join(t.TempDir(), "Офлайн сериал", "Серия 01.mkv")
	if _, err := st.UpsertLocalFile(models.LocalFile{Path: p, Season: 1, Episode: 1}); err != nil {
		t.Fatal(err)
	}
	a := &App{Store: st}
	res := a.syncUnmatched(context.Background(), &stubFinder{err: errors.New("нет сервера")})

	if res.Matched != 0 {
		t.Fatalf("matched = %d; want 0", res.Matched)
	}
	f, err := st.LocalFileByPath(p)
	if err != nil || f == nil {
		t.Fatal(err)
	}
	if f.TitleID != "" {
		t.Errorf("файл привязан при сбое каталога: %q", f.TitleID)
	}
}

func TestGroupUnmatched(t *testing.T) {
	files := []models.LocalFile{
		{Path: `C:\dl\Дорама А - Серия 01.mkv`},
		{Path: `C:\dl\Дорама Б - Серия 02.mkv`},
		{Path: `C:\dl\S01E01.mkv`}, // без имени — группа по имени папки
		{Path: `C:\dl\Show\Сезон 1\Серия 01.mkv`},
		{Path: `C:\dl\Show\Сезон 1\Серия 02.mkv`},
		{Path: `C:\dl\Show\Без маркера.mkv`}, // рыхлый файл с именем в папке тайтла
		{TitleID: "adrama:1", Path: `C:\dl\Привязан - Серия 01.mkv`},
		{MatchedBy: "detached", Path: `C:\dl\Отвязан - Серия 01.mkv`},
	}
	groups := groupUnmatched(files)
	// Дорама А, Дорама Б, корень «dl» (файл без имени), Show, «Без маркера».
	if len(groups) != 5 {
		t.Fatalf("групп = %d; want 5: %+v", len(groups), groups)
	}
	byFirst := map[string]showGroup{}
	for _, g := range groups {
		byFirst[g.names[0]] = g
	}
	if g, ok := byFirst["Дорама А"]; !ok || len(g.files) != 1 {
		t.Errorf("группа «Дорама А» = %+v", g)
	}
	if g, ok := byFirst["Дорама Б"]; !ok || len(g.files) != 1 {
		t.Errorf("группа «Дорама Б» = %+v", g)
	}
	if g, ok := byFirst["Без маркера"]; !ok || len(g.files) != 1 {
		t.Errorf("группа «Без маркера» = %+v", g)
	}
	// Папка Show: файлы «Серия 0N.mkv» имён не несут, имя берётся из папки.
	if g, ok := byFirst["Show"]; !ok || len(g.files) != 2 {
		t.Errorf("группа «Show» = %+v", g)
	}
	// Файл без имени в корне — имя из корня (как у сканера).
	if g, ok := byFirst["dl"]; !ok || len(g.files) != 1 {
		t.Errorf("группа «dl» = %+v", g)
	}
	for _, g := range groups {
		for _, f := range g.files {
			if f.TitleID != "" || f.MatchedBy == "detached" {
				t.Errorf("в группу попал привязанный/отвязанный файл: %s", f.Path)
			}
		}
	}
}

// Папка тайтла даёт имя даже когда файлы без имён, а год в скобках отбрасывается.
func TestGroupUnmatchedFolderName(t *testing.T) {
	files := []models.LocalFile{
		{Path: `C:\dl\Близкие друзья (2000)\Сезон 1\S01E01.mkv`},
		{Path: `C:\dl\Близкие друзья (2000)\S01E02.mkv`},
	}
	groups := groupUnmatched(files)
	if len(groups) != 1 {
		t.Fatalf("групп = %d; want 1: %+v", len(groups), groups)
	}
	g := groups[0]
	if len(g.names) == 0 || g.names[0] != "Близкие друзья" {
		t.Errorf("names = %v; want [Близкие друзья ...]", g.names)
	}
	if len(g.files) != 2 {
		t.Errorf("files = %d; want 2", len(g.files))
	}
}
