package serialy

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// listingCardDar — реальная карточка с листинга serialy-novinki.vip.
const listingCardDar = `<article class="card d-flex">
    <a class="card__img img-fit-cover" href="https://serialy-novinki.vip/4540-dar-2026.html">
        <img src="/uploads/posts/2026-12/dar.jpg" loading="lazy" alt="Дар (2026)" title="Дар (2026)"/>
    </a>
    <div class="card__desc flex-grow-1">
        <h2 class="card__title"><a href="https://serialy-novinki.vip/4540-dar-2026.html">Дар (2026)</a></h2>
        <ul class="card__list">
            <li><span>Страна:</span> Корея Южная</li>
            <li><span>Сезоны:</span> 1 сезон</li>
            <li><span>Серии:</span> все</li>
            <li class="ws-nowrap"><span>Жанр:</span> <a href="https://serialy-novinki.vip/serialy-2026/">Сериалы 2026</a> / <a href="https://serialy-novinki.vip/fjentezi-2026/">Фэнтези 2026</a> / <a href="https://serialy-novinki.vip/korejskie-serialy/">Корейские сериалы</a> / <a href="https://serialy-novinki.vip/dramy-2026/">Драмы 2026</a> / <a href="https://serialy-novinki.vip/main-hd/">Смотреть сериалы онлайн</a></li>
            <li><span>Продолжительность серии:</span> 1 ч 10 мин</li>
            <li><span>Премьера сериала:</span> 5 декабря 2026</li>
            <li><span>Качество:</span> FHD (1080p)</li>
        </ul>
        <p class="card__text line-clamp">Описание сериала.</p>
    </div>
    <div class="card__bottom d-flex ai-center">
        <a class="card__btn btn" href="https://serialy-novinki.vip/4540-dar-2026.html">Смотреть онлайн</a>
        <div class="card__ratings flex-grow-1 d-flex">
            <div class="card__rating-ext site js-count-rating-all" data-text="">
				<div class="card__rating-ext-count centered-content">4.3</div>
                <span>Голосов: <span data-vote-num-id="4540">14</span></span>
            </div>
            <div class="card__rating-ext imdb" data-text="I">7.90 <span>(6)</span></div>
        </div>
    </div>
</article>`

// listingCardTest — вторая карточка: «Серии: 12», диапазон годов в названии,
// протоотносительный адрес постера и HTML-сущности в описании.
const listingCardTest = `<article class="card d-flex">
    <a class="card__img img-fit-cover" href="https://serialy-novinki.vip/4541-test-2014.html">
        <img src="//cdn.serialy-novinki.vip/uploads/posts/2014-01/test.jpg" alt="Тест (2014-2026)"/>
    </a>
    <div class="card__desc flex-grow-1">
        <h2 class="card__title"><a href="https://serialy-novinki.vip/4541-test-2014.html">Тест (2014-2026)</a></h2>
        <ul class="card__list">
            <li><span>Страна:</span> Россия</li>
            <li><span>Сезоны:</span> 2 сезона</li>
            <li><span>Серии:</span> 12</li>
            <li class="ws-nowrap"><span>Жанр:</span> <a href="https://serialy-novinki.vip/boeviki-2026/">Боевики 2026</a> / <a href="https://serialy-novinki.vip/serialy-2026/">Сериалы 2026</a></li>
            <li><span>Качество:</span> HD (720p)</li>
        </ul>
        <p class="card__text line-clamp">Описание &laquo;теста&raquo;.</p>
    </div>
    <div class="card__bottom d-flex ai-center">
        <a class="card__btn btn" href="https://serialy-novinki.vip/4541-test-2014.html">Смотреть онлайн</a>
        <div class="card__ratings flex-grow-1 d-flex">
            <div class="card__rating-ext site js-count-rating-all" data-text="">
                <div class="card__rating-ext-count centered-content">8.1</div>
                <span>Голосов: <span data-vote-num-id="4541">5</span></span>
            </div>
        </div>
    </div>
</article>`

// listingCardNoID — карточка без ссылки вида /<число>-....html, должна пропускаваться.
const listingCardNoID = `<article class="card d-flex">
    <a class="card__img img-fit-cover" href="/about.html">
        <img src="/uploads/posts/2026-12/x.jpg" alt="Без ID"/>
    </a>
</article>`

func TestParseCards(t *testing.T) {
	page := []byte("<html><body>" + listingCardDar + listingCardTest + listingCardNoID + "</body></html>")
	cards := ParseCards(page)
	if len(cards) != 2 {
		t.Fatalf("ParseCards: получено %d карточек, нужно 2 (карточка без ID должна пропускароваться)", len(cards))
	}

	dar := cards[0]
	for _, c := range []struct {
		name string
		got  any
		want any
	}{
		{"ID", dar.ID, "4540"},
		{"Name", dar.Name, "Дар (2026)"},
		{"Year", dar.Year, 2026},
		{"Country", dar.Country, "Корея Южная"},
		{"Episodes", dar.Episodes, 0},
		{"Seasons", dar.Seasons, 1},
		{"Rating", dar.Rating, 4.3},
		{"Votes", dar.Votes, 14},
		{"Poster", dar.Poster, "https://serialy-novinki.vip/uploads/posts/2026-12/dar.jpg"},
		{"Overview", dar.Overview, "Описание сериала."},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("карточка «Дар»: %s = %v, нужно %v", c.name, c.got, c.want)
		}
	}
	if got := dar.Genres; !reflect.DeepEqual(got, []string{"Фэнтези", "Драмы"}) {
		t.Errorf("карточка «Дар»: Genres = %v, нужно [Фэнтези Драмы]", got)
	}

	test := cards[1]
	for _, c := range []struct {
		name string
		got  any
		want any
	}{
		{"ID", test.ID, "4541"},
		{"Name", test.Name, "Тест (2014-2026)"},
		{"Year", test.Year, 2014},
		{"Country", test.Country, "Россия"},
		{"Episodes", test.Episodes, 12},
		{"Seasons", test.Seasons, 2},
		{"Rating", test.Rating, 8.1},
		{"Votes", test.Votes, 5},
		{"Poster", test.Poster, "https://cdn.serialy-novinki.vip/uploads/posts/2014-01/test.jpg"},
		{"Overview", test.Overview, "Описание «теста»."},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("карточка «Тест»: %s = %v, нужно %v", c.name, c.got, c.want)
		}
	}
	if got := test.Genres; !reflect.DeepEqual(got, []string{"Боевики"}) {
		t.Errorf("карточка «Тест»: Genres = %v, нужно [Боевики]", got)
	}

	if got := ParseCards(nil); len(got) != 0 {
		t.Errorf("ParseCards(nil): получено %d карточек, нужно 0", len(got))
	}
}

func TestParseTotalPages(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<div class="pagination">`)
	for i := 1; i <= 18; i++ {
		b.WriteString(`<a href="/page/` + strconv.Itoa(i) + `/">` + strconv.Itoa(i) + `</a>`)
	}
	b.WriteString(`</div>`)
	if got := ParseTotalPages([]byte(b.String())); got != 18 {
		t.Errorf("ParseTotalPages с пагинацией до /page/18/ = %d, нужно 18", got)
	}

	// Ссылки вида /page/N/ вне блока class="pagination" игнорируются.
	if got := ParseTotalPages([]byte(`<div class="cards"><a href="/page/18/">18</a></div>`)); got != 1 {
		t.Errorf("ParseTotalPages без пагинации = %d, нужно 1", got)
	}

	// Берётся максимум, даже если ссылки идут не по возрастанию.
	page := `<div class="pagination"><a href="/page/18/">18</a><a href="/page/2/">2</a></div>`
	if got := ParseTotalPages([]byte(page)); got != 18 {
		t.Errorf("ParseTotalPages с перепутанным порядком = %d, нужно 18", got)
	}

	// Реальная структура: вложенный div с кнопкой «Следующая» не должен обрывать блок.
	realPagination := `<div class="pagination ignore-select" id="pagination">
<div class="pagination__btn-loader d-flex jc-center ai-center"><a href="https://serialy-novinki.vip/korejskie-serialy/page/2/">Следующая</a></div>
<div class="pagination__pages d-flex jc-center"><span>1</span> <a href="/korejskie-serialy/page/2/">2</a> <a href="/korejskie-serialy/page/3/">3</a> <a href="/korejskie-serialy/page/18/">18</a></div>
</div>`
	if got := ParseTotalPages([]byte(realPagination)); got != 18 {
		t.Errorf("ParseTotalPages с реальной пагинацией = %d, нужно 18", got)
	}
}
