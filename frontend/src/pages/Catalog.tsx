import { useEffect, useMemo, useState } from "react";
import type {
  Genre,
  Title,
} from "../../bindings/doramaw/internal/models/models.js";
import { Catalog, COUNTRIES, SORTS, errorText } from "../api";
import { useApp } from "../context";
import { Empty, ErrorBox, Icon, Poster, SkeletonGrid } from "../components";
import { navigate } from "../router";

const DEFAULT_COUNTRIES = ["KR", "CN", "JP", "TW", "TH"];

export default function CatalogPage() {
  const { bump, settings } = useApp();
  const [countries, setCountries] = useState<string[]>(DEFAULT_COUNTRIES);
  const [genre, setGenre] = useState(0);
  const [yearFrom, setYearFrom] = useState("");
  const [yearTo, setYearTo] = useState("");
  const [sort, setSort] = useState("popularity.desc");
  const [page, setPage] = useState(1);
  const [items, setItems] = useState<Title[]>([]);
  const [genres, setGenres] = useState<Genre[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | undefined>();
  const [totalPages, setTotalPages] = useState(1);

  const filterKey = useMemo(
    () => JSON.stringify({ countries, genre, yearFrom, yearTo, sort, bump }),
    [countries, genre, yearFrom, yearTo, sort, bump],
  );

  useEffect(() => {
    Catalog.Genres()
      .then((list) => setGenres(list ?? []))
      .catch(() => {});
  }, [bump]);

  useEffect(() => {
    setPage(1);
    setItems([]);
  }, [filterKey]);

  useEffect(() => {
    let alive = true;
    const first = page === 1;
    if (first) setLoading(true);
    else setLoadingMore(true);
    Catalog.Discover({
      countries,
      genres: genre ? [genre] : [],
      yearFrom: Number(yearFrom) || 0,
      yearTo: Number(yearTo) || 0,
      sort,
      page,
      query: "",
      includeAdult: settings?.includeAdult ?? true,
    })
      .then((result) => {
        if (!alive) return;
        const rows = result.items ?? [];
        setItems((prev) => {
          if (first) return rows;
          const seen = new Set(prev.map((t) => t.id));
          return [...prev, ...rows.filter((t) => !seen.has(t.id))];
        });
        setTotalPages(result.totalPages || 1);
        setError(undefined);
      })
      .catch((err) => alive && setError(errorText(err)))
      .finally(() => {
        if (!alive) return;
        setLoading(false);
        setLoadingMore(false);
      });
    return () => {
      alive = false;
    };
  }, [filterKey, page]);

  const toggleCountry = (code: string) => {
    setCountries((prev) =>
      prev.includes(code) ? prev.filter((c) => c !== code) : [...prev, code],
    );
  };

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1 className="page-title">Каталог</h1>
          <p className="page-sub">
            Дорамы Кореи, Китая, Японии, Тайваня и Таиланда. Без региональных
            фильтров.
          </p>
        </div>
      </div>

      <div className="panel" style={{ marginBottom: 22 }}>
        <div className="filters">
          <div>
            <div className="label" style={{ marginBottom: 8 }}>
              Страны
            </div>
            <div className="chips">
              {COUNTRIES.map((c) => (
                <button
                  key={c.code}
                  className={`chip${countries.includes(c.code) ? " active" : ""}`}
                  onClick={() => toggleCountry(c.code)}
                >
                  {c.name}
                </button>
              ))}
            </div>
          </div>
          <div className="inline" style={{ gap: 14 }}>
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
              <input
                className="input"
                inputMode="numeric"
                placeholder="2015"
                value={yearFrom}
                onChange={(e) =>
                  setYearFrom(e.target.value.replace(/\D/g, "").slice(0, 4))
                }
              />
            </div>
            <div className="field" style={{ width: 110 }}>
              <span>Год по</span>
              <input
                className="input"
                inputMode="numeric"
                placeholder="2026"
                value={yearTo}
                onChange={(e) =>
                  setYearTo(e.target.value.replace(/\D/g, "").slice(0, 4))
                }
              />
            </div>
            <div className="field" style={{ minWidth: 200 }}>
              <span>Сортировка</span>
              <select
                className="select"
                value={sort}
                onChange={(e) => setSort(e.target.value)}
              >
                {SORTS.map((s) => (
                  <option key={s.value} value={s.value}>
                    {s.label}
                  </option>
                ))}
              </select>
            </div>
            <button
              className="btn ghost"
              style={{ marginTop: 18 }}
              onClick={() => {
                setCountries(DEFAULT_COUNTRIES);
                setGenre(0);
                setYearFrom("");
                setYearTo("");
                setSort("popularity.desc");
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
          >
            {page < totalPages ? (
              <button
                className="btn"
                disabled={loadingMore}
                onClick={() => setPage((p) => p + 1)}
              >
                {loadingMore ? "Загрузка…" : "Показать ещё"}
              </button>
            ) : (
              <span className="subtle">Это все результаты</span>
            )}
          </div>
        </>
      )}
    </div>
  );
}
