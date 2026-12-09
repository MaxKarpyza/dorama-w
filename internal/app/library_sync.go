package app

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"doramaw/internal/library"
	"doramaw/internal/logfile"
	"doramaw/internal/models"
	"doramaw/internal/store"
)

// catalogFinder — часть catalog.Service, нужная синхронизации библиотеки.
// Интерфейс позволяет тестировать проход с заглушкой провайдера.
type catalogFinder interface {
	Search(ctx context.Context, query string, page int) (models.Page, error)
	Season(ctx context.Context, id string, season int) (*models.Season, error)
}

const (
	syncWorkers    = 3 // параллельных групп за проход
	syncTimeout    = 15 * time.Minute
	syncSearchPage = 2  // страниц поиска каталога на имя
	syncNameLimit  = 3  // имён на группу для поиска
	syncMissingCap = 12 // недостающих серий в отчёте
)

// showGroup — группа непривязанных файлов одного сериала: папка тайтла и
// имена, по которым в каталоге искали.
type showGroup struct {
	folder string
	names  []string
	files  []models.LocalFile
}

// runLibrarySync запускает после скана фоновый проход: сторонние сериалы
// библиотеки ищутся в каталоге нечётким сравнением (порог
// library.FuzzyThreshold), у совпадений проверяется наличие серий и файлы
// привязываются к найденному тайтлу. Проходы не перекрываются.
func (a *App) runLibrarySync() {
	if !a.libSyncMu.TryLock() {
		return
	}
	go func() {
		defer a.libSyncMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
		defer cancel()
		res := a.syncUnmatched(ctx, a.Catalog)
		logfile.Infof("library sync: групп=%d совпало=%d", res.Groups, res.Matched)
		if len(res.Items) > 0 {
			a.emit("library:sync", res)
		}
	}()
}

// syncUnmatched — весь проход: группировка, поиск, проверка серий, привязка.
func (a *App) syncUnmatched(ctx context.Context, cat catalogFinder) models.LibrarySyncResult {
	res := models.LibrarySyncResult{RunAt: store.NowStamp()}
	files, err := a.Store.LocalFiles()
	if err != nil {
		logfile.Warnf("library sync: файлы: %v", err)
		return res
	}
	groups := groupUnmatched(files)
	res.Groups = len(groups)
	if len(groups) == 0 {
		return res
	}
	// Локальный снапшот тайтлов — первые кандидаты: сравнение офлайн и
	// бесплатное. Сетевой поиск подключается, если снапшот молчит.
	snapshot, err := a.Store.AllTitles()
	if err != nil {
		logfile.Warnf("library sync: снапшот тайтлов: %v", err)
		snapshot = nil
	}

	var (
		mu    sync.Mutex
		items []models.LibrarySyncItem
		wg    sync.WaitGroup
	)
	jobs := make(chan showGroup)
	for i := 0; i < syncWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for g := range jobs {
				if ctx.Err() != nil {
					continue
				}
				if item, ok := a.syncGroup(ctx, cat, g, snapshot); ok {
					mu.Lock()
					items = append(items, item)
					mu.Unlock()
				}
			}
		}()
	}
feed:
	for _, g := range groups {
		select {
		case <-ctx.Done():
			break feed
		case jobs <- g:
		}
	}
	close(jobs)
	wg.Wait()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	res.Items = items
	res.Matched = len(items)
	return res
}

// groupUnmatched группирует непривязанные файлы по сериалу:
//
//   - файл лежит в папке сезона или глубже — группа это папка тайтла
//     (ближайший предок, не являющийся папкой сезона);
//   - файл лежит прямо в папке и имя из файла есть — группа по разобранному
//     имени, чтобы разные сериалы в одной папке не слипались;
//   - файл без имени — группа это папка, имя берётся из её названия
//     (как у сканера: «S01E02.mkv» получает название папки).
//
// Файлы, отвязанные пользователем, пропускаются: их автопривязка запрещена.
func groupUnmatched(files []models.LocalFile) []showGroup {
	type grp struct {
		folder    string
		folderKey bool // группа образована папкой, а не именем из файла
		names     []string
		seen      map[string]bool
		files     []models.LocalFile
	}
	var order []string
	byKey := map[string]*grp{}
	for _, f := range files {
		if f.TitleID != "" || f.MatchedBy == "detached" {
			continue
		}
		dir := filepath.Dir(f.Path)
		tf := library.TitleFolder(f.Path)
		pt := parsedTitle(f.Path)
		key := ""
		folderKey := false
		switch {
		case tf != dir:
			key, folderKey = tf, true
		case pt != "":
			key = dir + "\x00" + library.Normalize(pt)
		default:
			key, folderKey = tf, true
		}
		g := byKey[key]
		if g == nil {
			g = &grp{folder: tf, folderKey: folderKey, seen: map[string]bool{}}
			byKey[key] = g
			order = append(order, key)
		}
		g.files = append(g.files, f)
		if pt != "" && !g.seen[pt] {
			g.seen[pt] = true
			g.names = append(g.names, pt)
		}
	}
	out := make([]showGroup, 0, len(order))
	for _, k := range order {
		g := byKey[k]
		if len(g.files) == 0 {
			continue
		}
		// Имя папки — кандидат наравне с именами из файлов: файлы вида
		// «S01E02.mkv» своего названия не несут.
		if g.folderKey {
			if n := folderName(g.folder); n != "" && !g.seen[n] {
				g.names = append(g.names, n)
			}
		}
		if len(g.names) == 0 {
			continue
		}
		if len(g.names) > syncNameLimit {
			g.names = g.names[:syncNameLimit]
		}
		out = append(out, showGroup{folder: g.folder, names: g.names, files: g.files})
	}
	return out
}

func parsedTitle(path string) string {
	return library.ParseFilename(filepath.Base(path)).Title
}

// folderName очищает имя папки до названия сериала: «Близкие друзья (2000)»
// → «Близкие друзья», релиз-теги и скобки отбрасываются.
func folderName(dir string) string {
	base := filepath.Base(dir)
	if n := library.ParseFilename(base).Title; n != "" {
		return n
	}
	return library.CleanTitle(base)
}

// syncGroup ищет одно совпадение для группы, проверяет серии и привязывает
// файлы. Возвращает отчёт и признак «совпадение найдено».
func (a *App) syncGroup(ctx context.Context, cat catalogFinder, g showGroup, snapshot []models.Title) (models.LibrarySyncItem, bool) {
	title, score, ok := library.BestTitle(g.names, snapshot)
	if !ok {
		title, score, ok = searchCatalog(ctx, cat, g.names)
	}
	if !ok {
		return models.LibrarySyncItem{}, false
	}
	item := models.LibrarySyncItem{
		Folder:    filepath.Base(g.folder),
		Name:      g.names[0],
		TitleID:   title.ID,
		TitleName: title.Name,
		Poster:    title.PosterPath,
		Score:     score,
	}
	a.checkEpisodes(ctx, cat, &item, g.files, title)
	attached := 0
	for _, f := range g.files {
		if err := a.Store.AttachLocalFile(f.ID, title.ID, f.Season, f.Episode, "fuzzy"); err != nil {
			logfile.Warnf("library sync: привязка %s: %v", f.Path, err)
			continue
		}
		attached++
	}
	item.Attached = attached
	a.emit("library:changed", models.LibraryChanged{TitleID: title.ID})
	return item, true
}

// checkEpisodes сравнивает серии каталога с локальными файлами группы.
// У фильмов списка серий нет — проверка пропускается.
func (a *App) checkEpisodes(ctx context.Context, cat catalogFinder, item *models.LibrarySyncItem, files []models.LocalFile, title models.Title) {
	if title.Kind == "movie" {
		return
	}
	seasons, err := cat.Season(ctx, title.ID, 0)
	if err != nil {
		logfile.Warnf("library sync: серии %s: %v", title.ID, err)
		return
	}
	item.EpisodesChecked = true
	type epRef struct{ season, number int }
	catalogSet := map[epRef]bool{}
	for _, e := range seasons.Episodes {
		catalogSet[epRef{e.Season, e.Number}] = true
	}
	localSet := map[epRef]bool{}
	for _, f := range files {
		if f.Episode <= 0 {
			continue
		}
		localSet[epRef{f.Season, f.Episode}] = true
	}
	present := 0
	var missing []epRef
	for ref := range catalogSet {
		if localSet[ref] {
			present++
			continue
		}
		missing = append(missing, ref)
	}
	sort.Slice(missing, func(i, j int) bool {
		if missing[i].season != missing[j].season {
			return missing[i].season < missing[j].season
		}
		return missing[i].number < missing[j].number
	})
	item.EpisodesTotal = len(catalogSet)
	item.EpisodesPresent = present
	item.EpisodesMissing = len(missing)
	shown := missing
	if len(shown) > syncMissingCap {
		shown = shown[:syncMissingCap]
	}
	item.MissingEpisodes = make([]string, 0, len(shown))
	for _, ref := range shown {
		item.MissingEpisodes = append(item.MissingEpisodes,
			fmt.Sprintf("S%02dE%02d", ref.season, ref.number))
	}
}

// searchCatalog ищет совпадения в каталоге по именам группы: не больше
// syncSearchPage страниц на имя, ранний выход при совпадении ≥ порога.
func searchCatalog(ctx context.Context, cat catalogFinder, names []string) (models.Title, float64, bool) {
	var best models.Title
	bestScore := 0.0
	seen := map[string]bool{}
	limit := len(names)
	if limit > syncNameLimit {
		limit = syncNameLimit
	}
	for _, name := range names[:limit] {
		for page := 1; page <= syncSearchPage; page++ {
			pg, err := cat.Search(ctx, name, page)
			if err != nil {
				logfile.Warnf("library sync: поиск %q: %v", name, err)
				break
			}
			for _, t := range pg.Items {
				if t.ID == "" || seen[t.ID] {
					continue
				}
				seen[t.ID] = true
				for _, tn := range []string{t.Name, t.OriginalName} {
					if s := library.Similarity(name, tn); s > bestScore {
						bestScore, best = s, t
					}
				}
			}
			if bestScore >= library.FuzzyThreshold {
				return best, bestScore, true
			}
			if len(pg.Items) == 0 || page >= pg.TotalPages {
				break
			}
		}
	}
	if bestScore >= library.FuzzyThreshold {
		return best, bestScore, true
	}
	return models.Title{}, bestScore, false
}
