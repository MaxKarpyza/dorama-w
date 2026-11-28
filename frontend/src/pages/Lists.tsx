import { useMemo, useState } from "react";
import type { LibraryEntry } from "../../bindings/doramaw/internal/models/models.js";
import { Library, STATUS_LABELS, errorText, imageUrl } from "../api";
import { useApp } from "../context";
import {
  Empty,
  ErrorBox,
  Icon,
  PageLoader,
  Stars,
  useToast,
} from "../components";
import { useAsync } from "../hooks";
import { navigate } from "../router";

const TABS: { key: string; label: string }[] = [
  { key: "all", label: "Все" },
  { key: "watching", label: "Смотрю" },
  { key: "planned", label: "В планах" },
  { key: "completed", label: "Просмотрено" },
  { key: "paused", label: "Отложено" },
  { key: "dropped", label: "Брошено" },
  { key: "favorite", label: "Избранное" },
];

export default function ListsPage() {
  const { bump } = useApp();
  const toast = useToast();
  const [tab, setTab] = useState("all");
  const { data, error, loading, reload } = useAsync(
    async () => (await Library.Entries()) ?? [],
    [bump],
  );

  const entries = useMemo(() => {
    const list = data ?? [];
    switch (tab) {
      case "favorite":
        return list.filter((e) => e.favorite);
      case "all":
        return list;
      default:
        return list.filter((e) => e.status === tab);
    }
  }, [data, tab]);

  const changeStatus = async (entry: LibraryEntry, status: string) => {
    try {
      if (status === "") await Library.RemoveEntry(entry.titleId);
      else await Library.SetStatus(entry.titleId, status);
      reload();
    } catch (err) {
      toast(errorText(err), "error");
    }
  };

  if (loading)
    return (
      <div className="page">
        <PageLoader />
      </div>
    );

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1 className="page-title">Мои списки</h1>
          <p className="page-sub">
            Статусы, оценки и заметки хранятся локально.
          </p>
        </div>
        <div className="subtle">{(data ?? []).length} тайтлов</div>
      </div>

      <div className="tabs">
        {TABS.map((t) => (
          <button
            key={t.key}
            className={`tab${tab === t.key ? " active" : ""}`}
            onClick={() => setTab(t.key)}
          >
            {t.label}
          </button>
        ))}
      </div>

      {error ? <ErrorBox text={error} /> : null}

      {entries.length === 0 ? (
        <Empty title="Пусто" hint="Откройте тайтл и добавьте его в список." />
      ) : (
        <div className="rows">
          {entries.map((entry) => (
            <div
              key={entry.titleId}
              className="list-row"
              style={{ gridTemplateColumns: "62px minmax(0,1fr) auto auto" }}
            >
              <button
                className="list-thumb"
                style={{ border: 0, padding: 0 }}
                onClick={() =>
                  navigate(`/title/${encodeURIComponent(entry.titleId)}`)
                }
              >
                {entry.title?.posterPath ? (
                  <img src={imageUrl(entry.title.posterPath, "w185")} alt="" />
                ) : null}
              </button>
              <div style={{ minWidth: 0 }}>
                <button
                  style={{
                    border: 0,
                    background: "transparent",
                    color: "inherit",
                    padding: 0,
                    textAlign: "left",
                  }}
                  onClick={() =>
                    navigate(`/title/${encodeURIComponent(entry.titleId)}`)
                  }
                >
                  <div className="list-title">
                    {entry.title?.name ?? entry.titleId}
                  </div>
                  <div className="list-sub">
                    {[
                      entry.title?.firstAirDate?.slice(0, 4),
                      STATUS_LABELS[entry.status],
                      entry.title?.countries?.join(", "),
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </div>
                </button>
              </div>
              <Stars value={entry.rating} />
              <div className="inline" style={{ gap: 6 }}>
                <select
                  className="select"
                  style={{ width: 150 }}
                  value={entry.status}
                  onChange={(e) => changeStatus(entry, e.target.value)}
                >
                  {Object.entries(STATUS_LABELS).map(([value, label]) => (
                    <option key={value} value={value}>
                      {label}
                    </option>
                  ))}
                  <option value="">Убрать</option>
                </select>
                <button
                  className={`btn icon ghost small${entry.favorite ? " danger" : ""}`}
                  onClick={async () => {
                    try {
                      await Library.ToggleFavorite(entry.titleId);
                      reload();
                    } catch (err) {
                      toast(errorText(err), "error");
                    }
                  }}
                  aria-label="Избранное"
                >
                  <Icon name="heart" size={14} />
                </button>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
