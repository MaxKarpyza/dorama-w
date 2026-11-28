import { useEffect, useState } from "react";
import type { Title } from "../../bindings/doramaw/internal/models/models.js";
import { Catalog, errorText } from "../api";
import { useApp } from "../context";
import { Empty, ErrorBox, Icon, Poster, SkeletonGrid } from "../components";
import { useDebounced } from "../hooks";
import { navigate } from "../router";

export default function SearchPage({ initialQuery }: { initialQuery: string }) {
  const { bump } = useApp();
  const [query, setQuery] = useState(initialQuery);
  const debounced = useDebounced(query.trim(), 400);
  const [page, setPage] = useState(1);
  const [items, setItems] = useState<Title[]>([]);
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | undefined>();
  const [totalPages, setTotalPages] = useState(1);

  useEffect(() => {
    setPage(1);
    setItems([]);
  }, [debounced, bump]);

  useEffect(() => {
    if (debounced.length < 2) {
      setItems([]);
      setError(undefined);
      setLoading(false);
      return;
    }
    let alive = true;
    const first = page === 1;
    if (first) setLoading(true);
    else setLoadingMore(true);
    Catalog.Search(debounced, page)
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
  }, [debounced, page]);

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1 className="page-title">Поиск</h1>
          <p className="page-sub">По русскому или оригинальному названию.</p>
        </div>
      </div>

      <div className="panel" style={{ marginBottom: 22 }}>
        <div
          className="input"
          style={{
            display: "flex",
            alignItems: "center",
            gap: 10,
            padding: "4px 12px",
          }}
        >
          <Icon name="search" size={17} />
          <input
            autoFocus
            style={{
              background: "transparent",
              border: 0,
              outline: "none",
              width: "100%",
              padding: "8px 0",
              color: "inherit",
            }}
            placeholder="Например, «Лунный чай»"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          {query ? (
            <button
              className="btn icon ghost small"
              onClick={() => setQuery("")}
              aria-label="Очистить"
            >
              <Icon name="close" size={14} />
            </button>
          ) : null}
        </div>
      </div>

      {error ? <ErrorBox text={error} /> : null}

      {debounced.length < 2 ? (
        <Empty
          title="Введите хотя бы два символа"
          hint="Поиск идёт по названию и оригинальному названию."
        />
      ) : loading ? (
        <SkeletonGrid />
      ) : items.length === 0 ? (
        <Empty
          title="Ничего не найдено"
          hint={`По запросу «${debounced}» ничего нет.`}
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
