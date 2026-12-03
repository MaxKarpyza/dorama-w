import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type {
  Genre,
  SortOption,
  Title,
} from "../../bindings/doramaw/internal/models/models.js";
import { Catalog, errorText } from "../api";
import * as SettingsService from "../../bindings/doramaw/internal/app/settingsservice.js";
import type { CatalogFilters } from "../../bindings/doramaw/internal/models/models.js";
import { useApp } from "../context";
import { useMediaQuery } from "../hooks";
import {
  Empty,
  ErrorBox,
  Icon,
  Poster,
  ScrollToTop,
  SkeletonGrid,
} from "../components";
import { navigate } from "../router";

// Binding allows null for the slice; we always keep a non-null array locally.
type StoredFilters = Omit<CatalogFilters, "countries"> & {
  countries: string[];
};

const EMPTY_FILTERS: StoredFilters = {
  countries: [],
  genre: 0,
  yearFrom: "",
  yearTo: "",
  sort: "",
  blOnly: false,
  hideNoEpisodes: false,
  kind: "",
};

function normalize(
  data: Partial<CatalogFilters> | null | undefined,
): StoredFilters {
  if (!data || typeof data !== "object") return { ...EMPTY_FILTERS };
  return {
    countries: Array.isArray(data.countries)
      ? data.countries.filter((c): c is string => typeof c === "string")
      : [],
    genre:
      typeof data.genre === "number" && Number.isFinite(data.genre)
        ? data.genre
        : 0,
    yearFrom: typeof data.yearFrom === "string" ? data.yearFrom : "",
    yearTo: typeof data.yearTo === "string" ? data.yearTo : "",
    sort: typeof data.sort === "string" ? data.sort : "",
    blOnly: data.blOnly === true,
    hideNoEpisodes: data.hideNoEpisodes === true,
    kind: data.kind === "movie" || data.kind === "series" ? data.kind : "",
  };
}

// Состояние каталога живёт между переходами в карточку и обратно:
// фильтры, страница и позиция прокрутки восстанавливаются на ремоунте.
let memoryFilters: StoredFilters | null = null;
let memoryPage = 1;
let memoryScroll = 0;
let memoryItems: Title[] | null = null;
let memoryTotalPages = 1;
let memoryBlTag = 0;

// Каталог лежит в прокручиваемом контейнере .content, а не в самом окне:
// прокручивать и восстанавливать надо именно его.
function scroller(): HTMLElement | null {
  return document.querySelector<HTMLElement>(".content");
}

// scrollTo двигает список. Восстановление позиции делаем без анимации,
// иначе плавная прокрутка успевает сбиться при перерисовке.
function scrollTo(y: number, instant = false): void {
  const el = scroller();
  if (!el) {
    window.scrollTo(0, y);
    return;
  }
  if (!instant) {
    el.scrollTop = y;
    return;
  }
  const prev = el.style.scrollBehavior;
  el.style.scrollBehavior = "auto";
  el.scrollTop = y;
  el.style.scrollBehavior = prev;
}

export default function CatalogPage() {
  const { bump, settings } = useApp();
  const narrow = useMediaQuery("(max-width: 900px)");
  const [filtersOpen, setFiltersOpen] = useState(false);
  const [saved, setSaved] = useState<StoredFilters>(
    memoryFilters ?? EMPTY_FILTERS,
  );
  const savedRef = useRef<StoredFilters>(memoryFilters ?? EMPTY_FILTERS);
  const appliedRef = useRef(false);
  const restoring = memoryItems !== null;
  const restoreScrollRef = useRef<number | null>(
    restoring ? memoryScroll : null,
  );
  const firstRunRef = useRef(true);
  const [countries, setCountries] = useState<string[]>(saved.countries);
  const [countryList, setCountryList] = useState<Genre[]>([]);
  const [sortOptions, setSortOptions] = useState<SortOption[]>([]);
  const [blTag, setBlTag] = useState<number>(memoryBlTag);
  const [blOnly, setBlOnly] = useState(saved.blOnly);
  const [hideNoEpisodes, setHideNoEpisodes] = useState(saved.hideNoEpisodes);
  const [genre, setGenre] = useState(saved.genre);
  const [yearFrom, setYearFrom] = useState(saved.yearFrom);
  const [yearTo, setYearTo] = useState(saved.yearTo);
  const [sort, setSort] = useState(saved.sort);
  const [kind, setKind] = useState(saved.kind);
  const [page, setPage] = useState(restoring ? memoryPage : 1);
  const [items, setItems] = useState<Title[]>(
    restoring ? (memoryItems ?? []) : [],
  );
  const [genres, setGenres] = useState<Genre[]>([]);
  const [loading, setLoading] = useState(!restoring || !memoryItems);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | undefined>();
  const [totalPages, setTotalPages] = useState(
    restoring ? memoryTotalPages : 1,
  );
  const [reachedEnd, setReachedEnd] = useState(false);
  const itemsRef = useRef<Title[]>(restoring ? (memoryItems ?? []) : []);
  const skipRestoreRef = useRef(restoring);

  const canLoadMore = page < totalPages && !reachedEnd;

  // Наблюдатель привязывается к текущему узлу-маркеру через callback-ref:
  // React пересоздаёт его при смене фильтров, и наблюдение за старым
  // (оторванным) узлом больше не срабатывает — прокрутка перестаёт грузить.
  const observerRef = useRef<IntersectionObserver | null>(null);
  const canLoadMoreRef = useRef(false);
  const pendingRef = useRef(false);
  canLoadMoreRef.current = canLoadMore;

  const attachSentinel = useCallback((node: HTMLDivElement | null) => {
    observerRef.current?.disconnect();
    observerRef.current = null;
    if (!node) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (!entries.some((e) => e.isIntersecting)) return;
        if (!canLoadMoreRef.current || pendingRef.current) return;
        pendingRef.current = true;
        setPage((p) => p + 1);
      },
      { rootMargin: "600px" },
    );
    observer.observe(node);
    observerRef.current = observer;
  }, []);

  useEffect(() => () => observerRef.current?.disconnect(), []);

  const filterKey = useMemo(
    () =>
      JSON.stringify({
        countries,
        genre,
        yearFrom,
        yearTo,
        sort,
        blOnly,
        blTag,
        hideNoEpisodes,
        kind,
        bump,
      }),
    [
      countries,
      genre,
      yearFrom,
      yearTo,
      sort,
      blOnly,
      blTag,
      hideNoEpisodes,
      kind,
      bump,
    ],
  );

  useEffect(() => {
    Catalog.Genres()
      .then((list) => setGenres(list ?? []))
      .catch(() => {});
    Catalog.Countries()
      .then((list) => setCountryList(list ?? []))
      .catch(() => {});
    Catalog.Tags("romance")
      .then((list) => {
        const tag = (list ?? []).find((t) =>
          /^(bl|бл|гей|boys.?love|yaoi)/i.test(t.name.trim()),
        );
        if (tag) {
          memoryBlTag = tag.id;
          setBlTag(tag.id);
        }
      })
      .catch(() => {});
    Catalog.Sorts()
      .then((list) => {
        const opts = list ?? [];
        setSortOptions(opts);
        setSort((cur) => {
          if (opts.some((o) => o.id === cur)) return cur;
          return opts.find((o) => o.default)?.id ?? opts[0]?.id ?? cur;
        });
      })
      .catch(() => {});
  }, [bump]);

  // Once settings are loaded, apply the stored catalog filters (first time only).
  useEffect(() => {
    if (appliedRef.current || !settings) return;
    appliedRef.current = true;
    if (restoring) return; // живое состояние актуальнее сохранённого
    const stored = normalize(settings.catalogFilters);
    savedRef.current = stored;
    setSaved(stored);
    setCountries(stored.countries);
    setBlOnly(stored.blOnly);
    setHideNoEpisodes(stored.hideNoEpisodes);
    setGenre(stored.genre);
    setYearFrom(stored.yearFrom);
    setYearTo(stored.yearTo);
    setSort(stored.sort);
    setKind(stored.kind);
  }, [settings]);

  // Позиция прокрутки запоминается на лету: при размонтировании список уже
  // убран из DOM и браузер обнуляет scrollTop контейнера.
  useEffect(() => {
    const el = scroller();
    if (!el) return;
    const onScroll = () => {
      memoryScroll = el.scrollTop;
    };
    el.addEventListener("scroll", onScroll, { passive: true });
    return () => el.removeEventListener("scroll", onScroll);
  }, []);

  // Список сохраняется на уходе со страницы, чтобы вернуться из карточки
  // без повторной загрузки первой страницы.
  useEffect(() => {
    return () => {
      memoryItems = itemsRef.current;
    };
  }, []);

  // Число страниц держится в памяти для восстановления.
  useEffect(() => {
    memoryTotalPages = totalPages;
  }, [totalPages]);

  useEffect(() => {
    const cur: StoredFilters = {
      countries,
      genre,
      yearFrom,
      yearTo,
      sort,
      blOnly,
      hideNoEpisodes,
      kind,
    };
    // Фильтры запоминаются всегда: без этого возврат из карточки теряет
    // выбранную страну и тип, и список грузится заново с первой страницы.
    memoryFilters = cur;
    if (JSON.stringify(cur) === JSON.stringify(savedRef.current)) return;
    memoryFilters = cur;
    const t = setTimeout(() => {
      savedRef.current = cur;
      SettingsService.SaveCatalogFilters(cur).catch(() => {});
    }, 300);
    return () => clearTimeout(t);
  }, [countries, genre, yearFrom, yearTo, sort, blOnly, hideNoEpisodes, kind]);

  useEffect(() => {
    if (firstRunRef.current) {
      firstRunRef.current = false;
      return;
    }
    setPage(1);
    setItems([]);
    setReachedEnd(false);
    pendingRef.current = false;
    // Новый список начинается с начала — прокрутка возвращается наверх.
    scrollTo(0, true);
  }, [filterKey]);

  // Текущая страница держится в памяти для восстановления.
  useEffect(() => {
    if (memoryFilters) memoryPage = page;
  }, [page]);

  useEffect(() => {
    // при возврате из карточки список уже в памяти — только возвращаем скролл
    if (skipRestoreRef.current && page === memoryPage) {
      skipRestoreRef.current = false;
      const y = restoreScrollRef.current;
      if (y) {
        requestAnimationFrame(() => scrollTo(y, true));
        setTimeout(() => scrollTo(y, true), 60);
      }
      restoreScrollRef.current = null;
      setLoading(false);
      return;
    }
    skipRestoreRef.current = false;
    let alive = true;
    const first = page === 1;
    if (first) setLoading(true);
    else setLoadingMore(true);
    Catalog.Discover({
      countries,
      genres: genre ? [genre] : [],
      tags: blOnly && blTag ? [blTag] : [],
      yearFrom: Number(yearFrom) || 0,
      yearTo: Number(yearTo) || 0,
      sort,
      page,
      query: "",
      includeAdult: settings?.includeAdult ?? true,
      kind,
    })
      .then((result) => {
        if (!alive) return;
        const rows = (result.items ?? []).filter(
          // фильмы приходят без счётчика серий, но части у них есть
          (t) =>
            !(hideNoEpisodes && t.kind !== "movie" && (t.episodes ?? 0) <= 0),
        );
        if (first) {
          itemsRef.current = rows;
          setItems(rows);
          setReachedEnd(rows.length === 0);
        } else {
          const seen = new Set(itemsRef.current.map((t) => t.id));
          const added = rows.filter((t) => !seen.has(t.id));
          if (added.length === 0) {
            setReachedEnd(true);
          } else {
            itemsRef.current = [...itemsRef.current, ...added];
            setItems(itemsRef.current);
          }
        }
        setTotalPages(result.totalPages || 1);
        setError(undefined);
      })
      .catch((err) => alive && setError(errorText(err)))
      .finally(() => {
        if (!alive) return;
        setLoading(false);
        setLoadingMore(false);
        // Страница загружена — можно запрашивать следующую.
        pendingRef.current = false;
      });
    return () => {
      alive = false;
    };
  }, [filterKey, page]);

  const toggleCountry = (name: string) => {
    setCountries((prev) =>
      prev.includes(name) ? prev.filter((c) => c !== name) : [...prev, name],
    );
  };

  const activeFilters =
    countries.length +
    (genre ? 1 : 0) +
    (yearFrom ? 1 : 0) +
    (yearTo ? 1 : 0) +
    (blOnly ? 1 : 0) +
    (hideNoEpisodes ? 1 : 0) +
    (kind ? 1 : 0) +
    (sort && sort !== "date_updated" ? 1 : 0);

  return (
    <div className="page">
      <div className="page-head">
        <h1 className="page-title">Каталог</h1>
      </div>

      <button
        type="button"
        className="btn ghost filters-toggle"
        onClick={() => setFiltersOpen((v) => !v)}
      >
        <Icon name="list" size={15} /> Фильтры
        {activeFilters > 0 ? ` · ${activeFilters}` : ""}
        <span
          className={filtersOpen ? "filters-chevron open" : "filters-chevron"}
        >
          <Icon name="chevronDown" size={14} />
        </span>
      </button>

      <div
        className={`panel${narrow && !filtersOpen ? " filters-collapsed" : ""}`}
        style={{ marginBottom: 22 }}
      >
        <div className="filters">
          <div>
            <div className="label" style={{ marginBottom: 8 }}>
              Страны
            </div>
            <div className="chips">
              {countryList.map((c) => (
                <button
                  key={c.id}
                  className={`chip${countries.includes(c.name) ? " active" : ""}`}
                  onClick={() => toggleCountry(c.name)}
                >
                  {c.name}
                </button>
              ))}
              {blTag ? (
                <button
                  className={`chip${blOnly ? " active" : ""}`}
                  onClick={() => setBlOnly((v) => !v)}
                  title="Гей-романтика (тег BL)"
                >
                  BL
                </button>
              ) : null}
              <button
                className={`chip${hideNoEpisodes ? " active" : ""}`}
                onClick={() => setHideNoEpisodes((v) => !v)}
                title="Скрывать тайтлы без вышедших серий"
              >
                С сериями
              </button>
            </div>
          </div>
          <div className="inline" style={{ gap: 14 }}>
            <div className="field" style={{ minWidth: 140 }}>
              <span>Тип</span>
              <select
                className="select"
                value={kind}
                onChange={(e) => setKind(e.target.value)}
              >
                <option value="">Всё</option>
                <option value="series">Сериалы</option>
                <option value="movie">Фильмы</option>
              </select>
            </div>
            <div className="field" style={{ minWidth: 190 }}>
              <span>Жанр</span>
              <select
                className="select"
                value={genre}
                onChange={(e) => setGenre(Number(e.target.value))}
              >
                <option value={0}>Все жанры</option>
                {genres.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.name}
                  </option>
                ))}
              </select>
            </div>
            <div className="field" style={{ width: 110 }}>
              <span>Год с</span>
              <YearField
                label="Год с"
                value={yearFrom}
                onChange={setYearFrom}
                max={Number(yearTo) || undefined}
              />
            </div>
            <div className="field" style={{ width: 110 }}>
              <span>Год по</span>
              <YearField
                label="Год по"
                value={yearTo}
                onChange={setYearTo}
                min={Number(yearFrom) || undefined}
              />
            </div>
            <div className="field" style={{ minWidth: 200 }}>
              <span>Сортировка</span>
              <select
                className="select"
                value={sort}
                onChange={(e) => setSort(e.target.value)}
              >
                {sortOptions.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
            </div>
            <button
              className="btn ghost"
              style={{ marginTop: 18 }}
              onClick={() => {
                setCountries([]);
                setBlOnly(false);
                setHideNoEpisodes(false);
                setGenre(0);
                setYearFrom("");
                setYearTo("");
                setSort("date_updated");
                setKind("");
              }}
            >
              <Icon name="refresh" size={14} /> Сбросить
            </button>
          </div>
        </div>
      </div>

      {error ? <ErrorBox text={error} /> : null}

      {loading ? (
        <SkeletonGrid />
      ) : items.length === 0 ? (
        <Empty
          title="Ничего не найдено"
          hint="Ослабьте фильтры или смените страну."
        />
      ) : (
        <>
          <div className="grid">
            {items.map((t) => (
              <Poster
                key={t.id}
                title={t}
                onClick={() => navigate(`/title/${encodeURIComponent(t.id)}`)}
              />
            ))}
          </div>
          <div
            className="inline"
            style={{ justifyContent: "center", marginTop: 28 }}
            ref={attachSentinel}
          >
            {loadingMore ? (
              <span className="load-more-progress">Загружаем ещё серии…</span>
            ) : canLoadMore ? (
              <span className="subtle">
                Прокрутите вниз — следующие серии подгрузятся автоматически
              </span>
            ) : (
              <span className="subtle">
                Это все результаты по выбранным фильтрам
              </span>
            )}
          </div>
        </>
      )}

      <ScrollToTop pages={2} />
    </div>
  );
}

function YearField({
  label,
  value,
  onChange,
  min,
  max,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  min?: number;
  max?: number;
}) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement | null>(null);
  const popRef = useRef<HTMLDivElement | null>(null);
  const targetRef = useRef<HTMLButtonElement | null>(null);
  const currentYear = new Date().getFullYear();
  const target = Number(value) || currentYear;
  const years = useMemo(() => {
    const list: number[] = [];
    for (let y = currentYear + 1; y >= 1960; y--) list.push(y);
    return list;
  }, [currentYear]);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const pop = popRef.current;
    const node = targetRef.current;
    if (!pop || !node) return;
    pop.scrollTop =
      node.offsetTop - pop.clientHeight / 2 + node.offsetHeight / 2;
  }, [open]);

  return (
    <div className="year-field" ref={rootRef}>
      <button
        type="button"
        className="input year-trigger"
        aria-label={label}
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <span className={value ? undefined : "subtle"}>{value || "Любой"}</span>
        <Icon name="chevronDown" size={14} />
      </button>
      {open ? (
        <div className="year-pop" ref={popRef}>
          <button
            type="button"
            className={`year-any${value ? "" : " selected"}`}
            onClick={() => {
              onChange("");
              setOpen(false);
            }}
          >
            Любой
          </button>
          <div className="year-grid">
            {years.map((y) => {
              const disabled =
                (min !== undefined && y < min) ||
                (max !== undefined && y > max);
              return (
                <button
                  key={y}
                  type="button"
                  ref={y === target ? targetRef : undefined}
                  className={`year-cell${value === String(y) ? " selected" : ""}`}
                  disabled={disabled}
                  onClick={() => {
                    onChange(String(y));
                    setOpen(false);
                  }}
                >
                  {y}
                </button>
              );
            })}
          </div>
        </div>
      ) : null}
    </div>
  );
}
