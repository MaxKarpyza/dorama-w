package demo

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"doramaw/internal/models"
)

const (
	providerID = "demo"
	pageSize   = 20
)

var (
	genreDrama    = models.Genre{ID: 18, Name: "Drama"}
	genreRomance  = models.Genre{ID: 10749, Name: "Romance"}
	genreComedy   = models.Genre{ID: 35, Name: "Comedy"}
	genreBL       = models.Genre{ID: 9001, Name: "BL"}
	genreMystery  = models.Genre{ID: 9648, Name: "Mystery"}
	genreThriller = models.Genre{ID: 53, Name: "Thriller"}
	genreFantasy  = models.Genre{ID: 10765, Name: "Fantasy"}
	genreAdult    = models.Genre{ID: 9002, Name: "18+"}
)

var genreCatalog = []models.Genre{
	genreDrama, genreRomance, genreComedy, genreBL,
	genreMystery, genreThriller, genreFantasy, genreAdult,
}

// Provider is the offline demo catalog used when no TMDB token is configured.
type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) ID() string { return providerID }

func (p *Provider) Name() string { return "Демо-каталог" }

func (p *Provider) Home(ctx context.Context) ([]models.HomeSection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nonAdult := make([]fixture, 0, len(fixtures))
	for _, f := range fixtures {
		if !f.adult {
			nonAdult = append(nonAdult, f)
		}
	}
	sections := []models.HomeSection{
		{ID: "trending", Title: "Сейчас популярно", Subtitle: "Демо-подборка", Kind: "poster",
			Items: titlesOf(topBy(nonAdult, 12, byPopularity))},
		{ID: "new", Title: "Новинки", Subtitle: "Свежие премьеры", Kind: "poster",
			Items: titlesOf(topBy(filterYearFrom(nonAdult, 2025), 8, byFirstAirDate))},
		{ID: "bl", Title: "BL", Subtitle: "Boys love", Kind: "poster",
			Items: titlesOf(topBy(filterGenre(nonAdult, genreBL.ID), 6, byPopularity))},
		{ID: "kr", Title: "Корея", Subtitle: "К-дорамы", Kind: "poster",
			Items: titlesOf(topBy(filterCountry(nonAdult, "KR"), 8, byPopularity))},
		{ID: "th", Title: "Таиланд", Subtitle: "Тайские сериалы", Kind: "poster",
			Items: titlesOf(topBy(filterCountry(nonAdult, "TH"), 8, byPopularity))},
	}
	out := sections[:0]
	for _, s := range sections {
		if len(s.Items) > 0 {
			out = append(out, s)
		}
	}
	return out, nil
}

func (p *Provider) Search(ctx context.Context, query string, page int) (models.Page, error) {
	if err := ctx.Err(); err != nil {
		return models.Page{}, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	matched := make([]fixture, 0, len(fixtures))
	for _, f := range fixtures {
		if q == "" ||
			strings.Contains(strings.ToLower(f.name), q) ||
			strings.Contains(strings.ToLower(f.original), q) {
			matched = append(matched, f)
		}
	}
	return pageOf(matched, page), nil
}

func (p *Provider) Discover(ctx context.Context, q models.DiscoverQuery) (models.Page, error) {
	if err := ctx.Err(); err != nil {
		return models.Page{}, err
	}
	countries := make(map[string]bool, len(q.Countries))
	for _, c := range q.Countries {
		if c = strings.ToUpper(strings.TrimSpace(c)); c != "" {
			countries[c] = true
		}
	}
	genres := make(map[int]bool, len(q.Genres))
	for _, g := range q.Genres {
		genres[g] = true
	}

	out := make([]fixture, 0, len(fixtures))
	for _, f := range fixtures {
		if !q.IncludeAdult && f.adult {
			continue
		}
		if len(countries) > 0 && !countries[f.country] {
			continue
		}
		if !hasAllGenres(f, genres) {
			continue
		}
		if q.YearFrom > 0 && f.year < q.YearFrom {
			continue
		}
		if q.YearTo > 0 && f.year > q.YearTo {
			continue
		}
		out = append(out, f)
	}
	sortFixtures(out, q.Sort)
	return pageOf(out, q.Page), nil
}

func (p *Provider) Title(ctx context.Context, id string) (*models.TitleDetails, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, ok := findFixture(id)
	if !ok {
		return nil, fmt.Errorf("demo: тайтл %q не найден", id)
	}
	d := &models.TitleDetails{
		Title:           f.summary(),
		Tagline:         f.tagline,
		Runtime:         runtimeOf(f),
		Networks:        append([]string(nil), f.networks...),
		Homepage:        fmt.Sprintf("https://example.com/demo/%d", f.id),
		ExternalIDs:     map[string]string{},
		SeasonList:      f.seasonSummaries(),
		Cast:            f.cast(),
		Similar:         titlesOf(similarFixtures(f, []int{1, 4, 7})),
		Recommendations: titlesOf(similarFixtures(f, []int{2, 5, 9})),
		WatchProviders:  f.providers(),
		ContentRating:   f.contentRating(),
	}
	return d, nil
}

func (p *Provider) Season(ctx context.Context, id string, season int) (*models.Season, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, ok := findFixture(id)
	if !ok {
		return nil, fmt.Errorf("demo: тайтл %q не найден", id)
	}
	if season < 1 || season > f.seasons {
		return nil, fmt.Errorf("demo: сезон %d у тайтла %q отсутствует", season, id)
	}

	start := dateOrZero(f.firstAir).AddDate(0, 0, f.episodeOffset(season)*7)
	out := &models.Season{
		Season:     season,
		Name:       fmt.Sprintf("Сезон %d", season),
		Overview:   fmt.Sprintf("Сезон %d сериала «%s».", season, f.name),
		AirDate:    start.Format("2006-01-02"),
		PosterPath: f.seasonPoster(season),
		Episodes:   []models.Episode{},
	}
	for n := 1; n <= f.episodesIn(season); n++ {
		out.Episodes = append(out.Episodes, models.Episode{
			Season:    season,
			Number:    n,
			Name:      fmt.Sprintf("Серия %d", n),
			Overview:  fmt.Sprintf("Серия %d сезона %d сериала «%s».", n, season, f.name),
			AirDate:   start.AddDate(0, 0, (n-1)*7).Format("2006-01-02"),
			Runtime:   40 + (f.id+season+n)%25,
			StillPath: fmt.Sprintf("demo:%d:s%d:e%d", f.id, season, n),
		})
	}
	return out, nil
}

func (p *Provider) Person(ctx context.Context, id string) (*models.Person, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	personID, err := strconv.Atoi(strings.TrimSpace(id))
	if err != nil {
		return nil, fmt.Errorf("demo: персона %q: %w", id, err)
	}
	for _, person := range people {
		if person.id != personID {
			continue
		}
		out := &models.Person{
			ID:           strconv.Itoa(person.id),
			Name:         person.name,
			Biography:    person.bio,
			Birthday:     person.birthday,
			PlaceOfBirth: person.place,
			ProfilePath:  profilePath(person.id),
			KnownFor:     []models.Title{},
		}
		for _, f := range fixtures {
			if containsInt(f.castIDs(), person.id) {
				out.KnownFor = append(out.KnownFor, f.summary())
			}
		}
		sort.SliceStable(out.KnownFor, func(a, b int) bool {
			if out.KnownFor[a].VoteAverage != out.KnownFor[b].VoteAverage {
				return out.KnownFor[a].VoteAverage > out.KnownFor[b].VoteAverage
			}
			return out.KnownFor[a].Name < out.KnownFor[b].Name
		})
		if len(out.KnownFor) > 12 {
			out.KnownFor = out.KnownFor[:12]
		}
		return out, nil
	}
	return nil, fmt.Errorf("demo: персона %q не найдена", id)
}

func (p *Provider) Genres(ctx context.Context) ([]models.Genre, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append([]models.Genre(nil), genreCatalog...), nil
}

type fixture struct {
	id          int
	name        string
	original    string
	overview    string
	tagline     string
	country     string
	genres      []models.Genre
	year        int
	firstAir    string
	adult       bool
	voteAverage float64
	voteCount   int
	popularity  float64
	seasons     int
	networks    []string
}

type demoPerson struct {
	id       int
	name     string
	birthday string
	place    string
	bio      string
}

var people = []demoPerson{
	{1, "Ким Со А", "1991-03-12", "Сеул", "Актриса демо-каталога, известна ролями в романтических дорамах."},
	{2, "Чон Ха Ныль", "1993-07-05", "Пусан", "Актриса демо-каталога, играет в драмах о городской жизни."},
	{3, "Линь Вэй", "1988-11-23", "Шанхай", "Актёр демо-каталога, снимается в костюмных историях."},
	{4, "Сакура Ито", "1995-01-30", "Токио", "Актриса демо-каталога с опытом в театре."},
	{5, "Пим Нарин", "1994-05-17", "Бангкок", "Актриса демо-каталога, лицо тайских романтических сериалов."},
	{6, "Чжан Юэ", "1990-09-08", "Пекин", "Актриса демо-каталога, любимица фестивальных драмеди."},
	{7, "Пак Мин Джун", "1989-02-14", "Инчхон", "Актёр демо-каталога, специализируется на триллерах."},
	{8, "Сюй Лань", "1996-12-02", "Чэнду", "Актриса демо-каталога, дебютировала в подростковых сериалах."},
	{9, "Аюми Кобаяси", "1992-06-21", "Осака", "Актриса демо-каталога, играет в семейных драмах."},
	{10, "Таня Суван", "1997-08-09", "Чиангмай", "Актриса демо-каталога, известна комедийными ролям."},
	{11, "Хён У", "1994-10-27", "Тэгу", "Актёр демо-каталога, поёт и снимается в мюзиклах."},
	{12, "Ван Чэнь", "1987-04-03", "Ханчжоу", "Актёр демо-каталога, мастер боевых сцен."},
	{13, "Рина Мори", "1998-03-25", "Саппоро", "Актриса демо-каталога, играет в молодёжных историях."},
	{14, "Нуан Пхет", "1993-11-11", "Пхукет", "Актриса демо-каталога, снимается в BL-сериалах."},
	{15, "Со Джун", "1990-01-19", "Сеул", "Актёр демо-каталога, известен ролями второго плана."},
	{16, "Мэй Линь", "1995-07-30", "Тайбэй", "Актриса демо-каталога, работает в жанре мистики."},
}

var fixtures = []fixture{
	{
		id: 1, name: "Лунный чай", original: "Moon Tea", country: "KR", year: 2024,
		firstAir: "2024-03-08", seasons: 2,
		genres:  []models.Genre{genreDrama, genreRomance},
		tagline: "Иногда чай остывает раньше, чем признание",
		overview: "Владелица маленькой чайной в Сеуле встречает архитектора, который " +
			"проектирует дом напротив. Их разговоры о вкусах и потерях постепенно " +
			"превращаются в нечто большее.",
		voteAverage: 8.4, voteCount: 18400, popularity: 92.4,
		networks: []string{"Seoul One"},
	},
	{
		id: 2, name: "После дождя", original: "After the Rain", country: "KR", year: 2025,
		firstAir: "2025-06-12", seasons: 1,
		genres:  []models.Genre{genreDrama, genreRomance},
		tagline: "У каждой грозы есть продолжение",
		overview: "Метеоролог и уличный музыкант делят один зонт на автобусной " +
			"остановке. Одна случайная встреча связывает их на целое лето.",
		voteAverage: 8.1, voteCount: 15200, popularity: 88.1,
		networks: []string{"Han River TV"},
	},
	{
		id: 3, name: "Сердце на двоих", original: "Two Hearts", country: "TH", year: 2023,
		firstAir: "2023-09-02", seasons: 2,
		genres:  []models.Genre{genreDrama, genreBL, genreRomance},
		tagline: "Одно сердце — две судьбы",
		overview: "Два студента медицинского колледжа оказываются напарниками в " +
			"больничной практике и постепенно понимают, что их чувства сильнее дружбы.",
		voteAverage: 7.9, voteCount: 9800, popularity: 81.7,
		networks: []string{"Bangkok 9"},
	},
	{
		id: 4, name: "Письма из Сеула", original: "Letters from Seoul", country: "KR", year: 2022,
		firstAir: "2022-11-18", seasons: 3,
		genres:  []models.Genre{genreDrama, genreMystery},
		tagline: "Старые письма не умеют молчать",
		overview: "Реставратор архивных документов находит пачку писем, которые " +
			"меняют её представление о собственной семье.",
		voteAverage: 8.6, voteCount: 20400, popularity: 74.5,
		networks: []string{"Seoul One"},
	},
	{
		id: 5, name: "Тихий океан", original: "Silent Ocean", country: "JP", year: 2025,
		firstAir: "2025-04-05", seasons: 1,
		genres:  []models.Genre{genreDrama, genreRomance},
		tagline: "Море помнит всё",
		overview: "Смотритель маяка на маленьком острове учит сёрфера читать " +
			"прогнозы погоды и заново доверять людям.",
		voteAverage: 8.2, voteCount: 11200, popularity: 79.3,
		networks: []string{"Tokyo Bay"},
	},
	{
		id: 6, name: "Второй дубль", original: "Second Take", country: "CN", year: 2024,
		firstAir: "2024-08-21", seasons: 2,
		genres:  []models.Genre{genreComedy, genreRomance},
		tagline: "Снимаем ещё раз, и ещё раз",
		overview: "Актриса, которую постоянно вырезают из монтажа, случайно " +
			"становится главной звездой сериала о самой себе.",
		voteAverage: 7.6, voteCount: 8900, popularity: 76.8,
		networks: []string{"Pearl Studio"},
	},
	{
		id: 7, name: "Сосед по комнате", original: "Roommate", country: "KR", year: 2026,
		firstAir: "2026-01-16", seasons: 1,
		genres:  []models.Genre{genreRomance, genreBL, genreComedy},
		tagline: "Правила общежития не про чувства",
		overview: "Двое первокурсников вынуждены делить крошечную комнату в " +
			"общежитии и вместе пережить первый учебный год.",
		voteAverage: 7.4, voteCount: 6400, popularity: 85.2,
		networks: []string{"Han River TV"},
	},
	{
		id: 8, name: "Красная нить", original: "Red Thread", country: "CN", year: 2021,
		firstAir: "2021-05-30", seasons: 3,
		genres:  []models.Genre{genreFantasy, genreRomance},
		tagline: "Судьба вяжет узлы",
		overview: "В древнем городе девушка-ткачиха видит красные нити, которые " +
			"соединяют людей, и однажды замечает нить, ведущую к ней самой.",
		voteAverage: 8.0, voteCount: 17600, popularity: 68.9,
		networks: []string{"Jade Pictures"},
	},
	{
		id: 9, name: "Ночной рынок", original: "Night Market", country: "TW", year: 2023,
		firstAir: "2023-10-07", seasons: 2,
		genres:  []models.Genre{genreThriller, genreMystery, genreAdult},
		tagline: "После полуночи здесь торгуют тайнами",
		overview: "Журналистка расследует исчезновения на ночном рынке Тайбэя и " +
			"понимает, что каждый лоток хранит чью-то тёмную историю.",
		adult:       true,
		voteAverage: 7.7, voteCount: 7300, popularity: 71.2,
		networks: []string{"Taipei 3"},
	},
	{
		id: 10, name: "Параллельные", original: "Parallels", country: "CN", year: 2025,
		firstAir: "2025-02-14", seasons: 1,
		genres:  []models.Genre{genreFantasy, genreBL, genreDrama},
		tagline: "Две линии, одна точка встречи",
		overview: "Два незнакомца каждую ночь видят один и тот же сон о городе, " +
			"которого нет на картах, и пытаются найти друг друга наяву.",
		voteAverage: 8.3, voteCount: 12900, popularity: 83.6,
		networks: []string{"Pearl Studio"},
	},
	{
		id: 11, name: "Снег в апреле", original: "April Snow", country: "JP", year: 2020,
		firstAir: "2020-04-11", seasons: 2,
		genres:  []models.Genre{genreDrama, genreRomance},
		tagline: "Весна, которую никто не ждал",
		overview: "Учительница в маленьком городке на севере Японии встречает " +
			"художника, который приехал рисовать последний снег.",
		voteAverage: 9.0, voteCount: 22100, popularity: 64.3,
		networks: []string{"Tokyo Bay"},
	},
	{
		id: 12, name: "Голос за кадром", original: "Voice Over", country: "TH", year: 2026,
		firstAir: "2026-03-20", seasons: 2,
		genres:  []models.Genre{genreThriller, genreDrama, genreAdult},
		tagline: "Кто-то говорит вместо тебя",
		overview: "Актёр озвучивания начинает слышать в записях собственный голос, " +
			"произносящий то, чего он никогда не говорил.",
		adult:       true,
		voteAverage: 6.7, voteCount: 3100, popularity: 69.8,
		networks: []string{"Bangkok 9"},
	},
}

func findFixture(providerID string) (fixture, bool) {
	id, err := strconv.Atoi(strings.TrimSpace(providerID))
	if err != nil {
		return fixture{}, false
	}
	for _, f := range fixtures {
		if f.id == id {
			return f, true
		}
	}
	return fixture{}, false
}

func (f fixture) episodesIn(season int) int {
	return 8 + (f.id*7+season*3)%9
}

func (f fixture) episodeOffset(season int) int {
	offset := 0
	for s := 1; s < season; s++ {
		offset += f.episodesIn(s)
	}
	return offset
}

func (f fixture) totalEpisodes() int {
	total := 0
	for s := 1; s <= f.seasons; s++ {
		total += f.episodesIn(s)
	}
	return total
}

func (f fixture) lastAirDate() string {
	start := dateOrZero(f.firstAir)
	offset := f.episodeOffset(f.seasons) + f.episodesIn(f.seasons) - 1
	return start.AddDate(0, 0, offset*7).Format("2006-01-02")
}

func (f fixture) status() string {
	if f.year >= 2026 {
		return "Returning Series"
	}
	return "Ended"
}

func (f fixture) poster() string {
	runes := []rune(f.name)
	if len(runes) == 0 {
		return fmt.Sprintf("demo:%d:", f.id)
	}
	return fmt.Sprintf("demo:%d:%s", f.id, string(runes[0]))
}

func (f fixture) seasonPoster(season int) string {
	return fmt.Sprintf("demo:%d:s%d", f.id, season)
}

func (f fixture) contentRating() string {
	if f.adult {
		return "18+"
	}
	return ""
}

func (f fixture) castIDs() []int {
	count := 3 + f.id%3
	ids := make([]int, 0, count)
	for k := 0; k < count; k++ {
		ids = append(ids, people[(f.id*3+k*7)%len(people)].id)
	}
	return ids
}

func (f fixture) cast() []models.CastMember {
	characters := []string{"Со Ён", "Мин Хо", "Вэй", "Сакура", "Нарин", "Джун", "Лань", "Аюми", "Пим", "Чэнь", "Рина", "Нуан"}
	ids := f.castIDs()
	out := make([]models.CastMember, 0, len(ids))
	for i, id := range ids {
		out = append(out, models.CastMember{
			ID:          strconv.Itoa(id),
			Name:        personName(id),
			Character:   characters[(f.id+i)%len(characters)],
			ProfilePath: profilePath(id),
			Order:       i,
		})
	}
	return out
}

func (f fixture) seasonSummaries() []models.SeasonSummary {
	start := dateOrZero(f.firstAir)
	out := make([]models.SeasonSummary, 0, f.seasons)
	for s := 1; s <= f.seasons; s++ {
		out = append(out, models.SeasonSummary{
			Season:       s,
			Name:         fmt.Sprintf("Сезон %d", s),
			EpisodeCount: f.episodesIn(s),
			AirDate:      start.AddDate(0, 0, f.episodeOffset(s)*7).Format("2006-01-02"),
			PosterPath:   f.seasonPoster(s),
			Overview:     fmt.Sprintf("Сезон %d сериала «%s».", s, f.name),
		})
	}
	return out
}

func (f fixture) providers() []models.WatchProvider {
	url := fmt.Sprintf("https://example.com/watch/%d", f.id)
	out := []models.WatchProvider{
		{Name: "Kinopoisk", LogoPath: "demo:provider:kinopoisk", Type: "flatrate", URL: url},
	}
	if f.id%3 == 0 {
		out = append(out, models.WatchProvider{
			Name: "Viki", LogoPath: "demo:provider:viki", Type: "free", URL: url,
		})
	}
	return out
}

func (f fixture) summary() models.Title {
	return models.Title{
		ID:           strconv.Itoa(f.id),
		Provider:     providerID,
		Name:         f.name,
		OriginalName: f.original,
		Overview:     f.overview,
		PosterPath:   f.poster(),
		BackdropPath: f.poster(),
		FirstAirDate: f.firstAir,
		LastAirDate:  f.lastAirDate(),
		Status:       f.status(),
		Countries:    []string{f.country},
		Genres:       append([]models.Genre(nil), f.genres...),
		Adult:        f.adult,
		VoteAverage:  f.voteAverage,
		VoteCount:    f.voteCount,
		Seasons:      f.seasons,
		Episodes:     f.totalEpisodes(),
	}
}

func runtimeOf(f fixture) int {
	return 40 + (f.id*3)%25
}

func profilePath(id int) string {
	return fmt.Sprintf("demo:person:%d", id)
}

func personName(id int) string {
	for _, p := range people {
		if p.id == id {
			return p.name
		}
	}
	return ""
}

func dateOrZero(value string) time.Time {
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}
	}
	return t
}

func similarFixtures(f fixture, offsets []int) []fixture {
	out := make([]fixture, 0, len(offsets))
	for _, off := range offsets {
		id := (f.id+off-1)%len(fixtures) + 1
		if target, ok := findFixture(strconv.Itoa(id)); ok {
			out = append(out, target)
		}
	}
	return out
}

func titlesOf(list []fixture) []models.Title {
	out := make([]models.Title, 0, len(list))
	for _, f := range list {
		out = append(out, f.summary())
	}
	return out
}

func pageOf(list []fixture, page int) models.Page {
	if page < 1 {
		page = 1
	}
	total := len(list)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	items := make([]models.Title, 0, end-start)
	for _, f := range list[start:end] {
		items = append(items, f.summary())
	}
	pages := (total + pageSize - 1) / pageSize
	return models.Page{
		Page:         page,
		TotalPages:   pages,
		TotalResults: total,
		Items:        items,
	}
}

func topBy(list []fixture, n int, less func(a, b fixture) bool) []fixture {
	out := append([]fixture(nil), list...)
	sort.SliceStable(out, func(i, j int) bool { return less(out[i], out[j]) })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func filterCountry(list []fixture, country string) []fixture {
	out := make([]fixture, 0, len(list))
	for _, f := range list {
		if f.country == country {
			out = append(out, f)
		}
	}
	return out
}

func filterGenre(list []fixture, genre int) []fixture {
	out := make([]fixture, 0, len(list))
	for _, f := range list {
		if hasAllGenres(f, map[int]bool{genre: true}) {
			out = append(out, f)
		}
	}
	return out
}

func filterYearFrom(list []fixture, year int) []fixture {
	out := make([]fixture, 0, len(list))
	for _, f := range list {
		if f.year >= year {
			out = append(out, f)
		}
	}
	return out
}

func hasAllGenres(f fixture, want map[int]bool) bool {
	if len(want) == 0 {
		return true
	}
	have := make(map[int]bool, len(f.genres))
	for _, g := range f.genres {
		have[g.ID] = true
	}
	for id := range want {
		if !have[id] {
			return false
		}
	}
	return true
}

func containsInt(list []int, value int) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}

func sortFixtures(list []fixture, sortBy string) {
	s := strings.ToLower(strings.TrimSpace(sortBy))
	switch {
	case strings.Contains(s, "vote_average"), strings.Contains(s, "voteaverage"), strings.Contains(s, "rating"):
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].voteAverage != list[j].voteAverage {
				return list[i].voteAverage > list[j].voteAverage
			}
			return list[i].popularity > list[j].popularity
		})
	case strings.Contains(s, "first_air"), strings.Contains(s, "date"):
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].firstAir != list[j].firstAir {
				return list[i].firstAir > list[j].firstAir
			}
			return list[i].popularity > list[j].popularity
		})
	default:
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].popularity > list[j].popularity
		})
	}
}

func byPopularity(a, b fixture) bool   { return a.popularity > b.popularity }
func byFirstAirDate(a, b fixture) bool { return a.firstAir > b.firstAir }
