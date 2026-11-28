import { useEffect, useMemo, useState } from "react";
import type {
  LocalFile,
  Season,
} from "../../bindings/doramaw/internal/models/models.js";
import {
  Catalog,
  Library,
  Player,
  STATUS_LABELS,
  errorText,
  formatDate,
  imageUrl,
} from "../api";
import { useApp } from "../context";
import {
  Empty,
  ErrorBox,
  Icon,
  PageLoader,
  Poster,
  Stars,
  isBL,
  useToast,
} from "../components";
import { useAsync } from "../hooks";
import { navigate } from "../router";
import DownloadDialog from "../dialogs/DownloadDialog";
import PlayerModal from "../dialogs/PlayerModal";
import SourceDialog from "../dialogs/SourceDialog";

const PROVIDER_KIND: Record<string, string> = {
  flatrate: "Подписка",
  free: "Бесплатно",
  ads: "С рекламой",
  rent: "Аренда",
  buy: "Покупка",
};

export default function TitlePage({ id }: { id: string }) {
  const toast = useToast();
  const { bump, provider } = useApp();
  const details = useAsync(() => Catalog.Title(id), [id, bump]);
  const entry = useAsync(() => Library.Entry(id), [id, bump]);
  const progress = useAsync(() => Library.Progress(id), [id, bump]);
  const watchedList = useAsync(
    async () => (await Library.WatchedEpisodes(id)) ?? [],
    [id, bump],
  );
  const files = useAsync(
    async () => (await Library.FilesForTitle(id)) ?? [],
    [id, bump],
  );

  const [openSeason, setOpenSeason] = useState<number | null>(null);
  const [seasons, setSeasons] = useState<Record<number, Season>>({});
  const [seasonLoading, setSeasonLoading] = useState<number | null>(null);
  const [downloadTarget, setDownloadTarget] = useState<{
    season: number;
    episode: number;
  } | null>(null);
  const [sourceTarget, setSourceTarget] = useState<{
    season: number;
    episode: number;
  } | null>(null);
  const [playerFile, setPlayerFile] = useState<LocalFile | null>(null);
  const [note, setNote] = useState("");
  const [noteDirty, setNoteDirty] = useState(false);

  const d = details.data;
  const watched = useMemo(
    () => new Set(watchedList.data ?? []),
    [watchedList.data],
  );
  const fileMap = useMemo(() => {
    const map = new Map<string, LocalFile>();
    for (const f of files.data ?? []) {
      if (f.season > 0 && f.episode > 0) map.set(`${f.season}:${f.episode}`, f);
    }
    return map;
  }, [files.data]);

  useEffect(() => {
    if (!noteDirty && entry.data) setNote(entry.data.note ?? "");
  }, [entry.data, noteDirty]);

  useEffect(() => {
    if (!d) return;
    const list = d.seasonList ?? [];
    const preferred = list.find((s) => s.season >= 1) ?? list[0];
    if (preferred && openSeason === null) setOpenSeason(preferred.season);
  }, [d]);

  useEffect(() => {
    if (
      openSeason === null ||
      seasons[openSeason] ||
      seasonLoading === openSeason
    )
      return;
    setSeasonLoading(openSeason);
    Catalog.Season(id, openSeason)
      .then((season) => {
        if (season) setSeasons((prev) => ({ ...prev, [openSeason]: season }));
      })
      .catch((err) => toast(errorText(err), "error"))
      .finally(() => setSeasonLoading(null));
  }, [openSeason, id, seasons, seasonLoading, toast]);

  if (details.loading)
    return (
      <div className="page">
        <PageLoader />
      </div>
    );
  if (details.error)
    return (
      <div className="page">
        <ErrorBox text={details.error} />
      </div>
    );
  if (!d)
    return (
      <div className="page">
        <Empty title="Тайтл не найден" />
      </div>
    );

  const rawId = id.includes(":") ? id.split(":").slice(1).join(":") : id;
  const tmdbUrl =
    provider?.id === "tmdb" ? `https://www.themoviedb.org/tv/${rawId}` : "";
  const totalEpisodes =
    d.episodes ||
    d.seasonList?.reduce((acc, s) => acc + s.episodeCount, 0) ||
    0;
  const watchedCount = progress.data?.watchedEpisodes ?? 0;
  const percent =
    totalEpisodes > 0 ? Math.round((watchedCount / totalEpisodes) * 100) : 0;

  const changeStatus = async (status: string) => {
    try {
      if (!status) await Library.RemoveEntry(id);
      else await Library.SetStatus(id, status);
      entry.reload();
      toast(
        status ? `Статус: ${STATUS_LABELS[status]}` : "Удалено из списков",
        "ok",
      );
    } catch (err) {
      toast(errorText(err), "error");
    }
  };

  const toggleWatched = async (season: number, episode: number) => {
    try {
      await Library.MarkEpisode(
        id,
        season,
        episode,
        !watched.has(`${season}:${episode}`),
      );
      watchedList.reload();
      progress.reload();
    } catch (err) {
      toast(errorText(err), "error");
    }
  };

  const openPlayer = (file: LocalFile) => setPlayerFile(file);

  const seasonList = [...(d.seasonList ?? [])].sort(
    (a, b) => a.season - b.season,
  );

  return (
    <div>
      <div className="detail-hero">
        <div className="hero-bg">
          {d.backdropPath || d.posterPath ? (
            <img
              src={imageUrl(d.backdropPath || d.posterPath, "w1280")}
              alt=""
            />
          ) : null}
        </div>
        <div className="detail-body">
          {d.posterPath ? (
            <div className="detail-poster">
              <img src={imageUrl(d.posterPath, "w500")} alt="" />
            </div>
          ) : null}
          <div className="detail-info">
            <div className="hero-eyebrow">
              {d.countries?.length ? d.countries.join(" · ") : "Дорама"}
              {d.status ? ` · ${d.status}` : ""}
            </div>
            <h1 className="detail-title">{d.name}</h1>
            {d.originalName && d.originalName !== d.name ? (
              <div className="detail-original">{d.originalName}</div>
            ) : null}
            <div className="detail-meta">
              {d.firstAirDate ? (
                <span className="badge">{d.firstAirDate.slice(0, 4)}</span>
              ) : null}
              {d.voteAverage > 0 ? (
                <span className="badge rating">
                  ★ {d.voteAverage.toFixed(1)}{" "}
                  <span className="subtle">({d.voteCount})</span>
                </span>
              ) : null}
              {d.adult ? <span className="badge adult">18+</span> : null}
              {isBL(d.genres) ? <span className="badge bl">BL</span> : null}
              {(d.genres ?? []).slice(0, 4).map((g) => (
                <span key={g.id} className="badge">
                  {g.name}
                </span>
              ))}
            </div>
            {d.tagline ? (
              <div className="subtle" style={{ fontStyle: "italic" }}>
                {d.tagline}
              </div>
            ) : null}
            {d.overview ? (
              <p className="detail-overview">{d.overview}</p>
            ) : null}
            <div className="hero-actions">
              {fileMap.size > 0 ? (
                <button
                  className="btn primary"
                  onClick={() => {
                    const first = [...fileMap.values()].sort(
                      (a, b) => a.season - b.season || a.episode - b.episode,
                    )[0];
                    openPlayer(first);
                  }}
                >
                  <Icon name="play" size={15} /> Смотреть
                </button>
              ) : (
                <button
                  className="btn primary"
                  onClick={() => setDownloadTarget({ season: 1, episode: 1 })}
                >
                  <Icon name="download" size={15} /> Скачать серию
                </button>
              )}
              <button
                className={`btn${entry.data?.favorite ? " danger" : ""}`}
                onClick={async () => {
                  try {
                    await Library.ToggleFavorite(id);
                    entry.reload();
                  } catch (err) {
                    toast(errorText(err), "error");
                  }
                }}
              >
                <Icon name="heart" size={15} />{" "}
                {entry.data?.favorite ? "В избранном" : "В избранное"}
              </button>
              {d.trailerUrl ? (
                <button
                  className="btn"
                  onClick={() => Player.OpenURL(d.trailerUrl).catch(() => {})}
                >
                  Трейлер
                </button>
              ) : null}
            </div>
          </div>
        </div>
      </div>

      <div className="page" style={{ paddingTop: 0 }}>
        <div className="stat-row">
          <div className="stat">
            <b>{d.seasons || seasonList.length}</b>
            <span>сезонов</span>
          </div>
          <div className="stat">
            <b>{totalEpisodes}</b>
            <span>серий</span>
          </div>
          <div className="stat">
            <b>{watchedCount}</b>
            <span>просмотрено</span>
          </div>
          <div className="stat">
            <b>{percent}%</b>
            <span>прогресс</span>
          </div>
        </div>
        {totalEpisodes > 0 ? (
          <div className="bar" style={{ maxWidth: 420 }}>
            <span style={{ width: `${percent}%` }} />
          </div>
        ) : null}

        <div className="detail-columns" style={{ marginTop: 26 }}>
          <div>
            <div className="section">
              <div className="section-head">
                <h2 className="section-title">Сезоны и серии</h2>
                <span className="section-sub">
                  Отмечайте просмотренное и скачивайте серии
                </span>
              </div>
              {seasonList.length === 0 ? <Empty title="Нет серий" /> : null}
              {seasonList.map((summary) => {
                const expanded = openSeason === summary.season;
                const season = seasons[summary.season];
                return (
                  <div className="season" key={summary.season}>
                    <button
                      className="season-head"
                      onClick={() =>
                        setOpenSeason(expanded ? null : summary.season)
                      }
                    >
                      <Icon
                        name={expanded ? "chevronDown" : "chevronRight"}
                        size={16}
                      />
                      <span className="season-name">
                        {summary.name || `Сезон ${summary.season}`}
                      </span>
                      <span className="season-meta">
                        {summary.episodeCount} сер.{" "}
                        {summary.airDate
                          ? `· ${summary.airDate.slice(0, 4)}`
                          : ""}
                      </span>
                    </button>
                    {expanded ? (
                      <div className="season-body">
                        {seasonLoading === summary.season && !season ? (
                          <div
                            className="center-loader"
                            style={{ padding: 24 }}
                          >
                            <div className="spinner" />
                          </div>
                        ) : null}
                        {(season?.episodes ?? []).map((ep) => {
                          const key = `${ep.season}:${ep.number}`;
                          const isWatched = watched.has(key);
                          const file = fileMap.get(key);
                          return (
                            <div
                              key={key}
                              className={`episode${isWatched ? " watched" : ""}`}
                            >
                              <button
                                className={`watch-dot${isWatched ? " on" : ""}`}
                                onClick={() =>
                                  toggleWatched(ep.season, ep.number)
                                }
                                aria-label={
                                  isWatched
                                    ? "Снять отметку"
                                    : "Отметить просмотренным"
                                }
                              />
                              <div>
                                <div className="episode-name">
                                  {ep.name || `Серия ${ep.number}`}
                                </div>
                                <div className="episode-sub">
                                  {[
                                    ep.airDate ? formatDate(ep.airDate) : "",
                                    ep.runtime ? `${ep.runtime} мин` : "",
                                    file ? "файл в библиотеке" : "",
                                  ]
                                    .filter(Boolean)
                                    .join(" · ")}
                                </div>
                              </div>
                              <div className="episode-actions">
                                {file ? (
                                  <button
                                    className="btn icon ghost small"
                                    title="Смотреть"
                                    onClick={() => openPlayer(file)}
                                  >
                                    <Icon name="play" size={14} />
                                  </button>
                                ) : null}
                                <button
                                  className="btn icon ghost small"
                                  title="Скачать"
                                  onClick={() =>
                                    setDownloadTarget({
                                      season: ep.season,
                                      episode: ep.number,
                                    })
                                  }
                                >
                                  <Icon name="download" size={14} />
                                </button>
                                <button
                                  className="btn icon ghost small"
                                  title="Источники"
                                  onClick={() =>
                                    setSourceTarget({
                                      season: ep.season,
                                      episode: ep.number,
                                    })
                                  }
                                >
                                  <Icon name="link" size={14} />
                                </button>
                              </div>
                            </div>
                          );
                        })}
                      </div>
                    ) : null}
                  </div>
                );
              })}
            </div>

            {(d.similar ?? []).length > 0 ? (
              <div className="section">
                <div className="section-head">
                  <h2 className="section-title">Похожие</h2>
                </div>
                <div className="grid">
                  {[...(d.similar ?? []), ...(d.recommendations ?? [])]
                    .filter(
                      (t, i, arr) => arr.findIndex((x) => x.id === t.id) === i,
                    )
                    .slice(0, 12)
                    .map((t) => (
                      <Poster
                        key={t.id}
                        title={t}
                        onClick={() =>
                          navigate(`/title/${encodeURIComponent(t.id)}`)
                        }
                      />
                    ))}
                </div>
              </div>
            ) : null}

            {(d.cast ?? []).length > 0 ? (
              <div className="section">
                <div className="section-head">
                  <h2 className="section-title">В ролях</h2>
                </div>
                <div className="cast-row">
                  {(d.cast ?? []).map((person) => (
                    <button
                      key={person.id}
                      className="person"
                      onClick={() =>
                        navigate(
                          `/person/${encodeURIComponent("tmdb:" + person.id)}`,
                        )
                      }
                    >
                      <div className="person-avatar">
                        {person.profilePath ? (
                          <img
                            src={imageUrl(person.profilePath, "w185")}
                            alt=""
                            loading="lazy"
                          />
                        ) : null}
                      </div>
                      <div className="person-name">{person.name}</div>
                      <div className="person-role">{person.character}</div>
                    </button>
                  ))}
                </div>
              </div>
            ) : null}
          </div>

          <aside className="aside-panel">
            <div className="panel">
              <div className="panel-title" style={{ fontSize: 16 }}>
                Мой список
              </div>
              <div className="field" style={{ marginBottom: 12 }}>
                <span>Статус</span>
                <select
                  className="select"
                  value={entry.data?.status ?? ""}
                  onChange={(e) => changeStatus(e.target.value)}
                >
                  <option value="">Не в списке</option>
                  {Object.entries(STATUS_LABELS).map(([value, label]) => (
                    <option key={value} value={value}>
                      {label}
                    </option>
                  ))}
                </select>
              </div>
              <div className="field" style={{ marginBottom: 12 }}>
                <span>Оценка</span>
                <Stars
                  value={entry.data?.rating ?? 0}
                  onSet={async (v) => {
                    try {
                      await Library.SetRating(id, v);
                      entry.reload();
                    } catch (err) {
                      toast(errorText(err), "error");
                    }
                  }}
                />
              </div>
              <div className="field">
                <span>Заметка</span>
                <textarea
                  className="textarea"
                  style={{ minHeight: 70 }}
                  value={note}
                  onChange={(e) => {
                    setNote(e.target.value);
                    setNoteDirty(true);
                  }}
                  onBlur={async () => {
                    if (!noteDirty) return;
                    try {
                      await Library.SetNote(id, note);
                      setNoteDirty(false);
                      entry.reload();
                    } catch (err) {
                      toast(errorText(err), "error");
                    }
                  }}
                />
              </div>
            </div>

            <div className="panel">
              <div className="panel-title" style={{ fontSize: 16 }}>
                Детали
              </div>
              <div className="kv">
                <span>Оригинал</span>
                <span>{d.originalName || "—"}</span>
              </div>
              <div className="kv">
                <span>Премьера</span>
                <span>{formatDate(d.firstAirDate) || "—"}</span>
              </div>
              <div className="kv">
                <span>Финал</span>
                <span>{formatDate(d.lastAirDate) || "—"}</span>
              </div>
              <div className="kv">
                <span>Статус</span>
                <span>{d.status || "—"}</span>
              </div>
              <div className="kv">
                <span>Страны</span>
                <span>{(d.countries ?? []).join(", ") || "—"}</span>
              </div>
              <div className="kv">
                <span>Студии</span>
                <span>{(d.networks ?? []).join(", ") || "—"}</span>
              </div>
              <div className="kv">
                <span>Рейтинг</span>
                <span>
                  {d.voteAverage > 0 ? `${d.voteAverage.toFixed(1)} / 10` : "—"}
                </span>
              </div>
              {d.contentRating ? (
                <div className="kv">
                  <span>Возраст</span>
                  <span>{d.contentRating}</span>
                </div>
              ) : null}
              {d.externalIds?.imdb_id ? (
                <div className="kv">
                  <span>IMDb</span>
                  <span>
                    <a
                      href="#"
                      onClick={(e) => {
                        e.preventDefault();
                        Player.OpenURL(
                          `https://www.imdb.com/title/${d.externalIds?.imdb_id}/`,
                        ).catch(() => {});
                      }}
                    >
                      Открыть
                    </a>
                  </span>
                </div>
              ) : null}
              {tmdbUrl ? (
                <div className="kv">
                  <span>TMDB</span>
                  <span>
                    <a
                      href="#"
                      onClick={(e) => {
                        e.preventDefault();
                        Player.OpenURL(tmdbUrl).catch(() => {});
                      }}
                    >
                      Открыть
                    </a>
                  </span>
                </div>
              ) : null}
            </div>

            {(d.watchProviders ?? []).length > 0 ? (
              <div className="panel">
                <div className="panel-title" style={{ fontSize: 16 }}>
                  Где смотреть
                </div>
                <div className="rows">
                  {(d.watchProviders ?? []).map((p, i) => (
                    <div
                      className="kv"
                      key={`${p.name}-${i}`}
                      style={{ alignItems: "center" }}
                    >
                      <span
                        style={{
                          display: "flex",
                          alignItems: "center",
                          gap: 8,
                        }}
                      >
                        {p.logoPath ? (
                          <img
                            src={imageUrl(p.logoPath, "w92")}
                            alt=""
                            style={{ width: 22, height: 22, borderRadius: 5 }}
                          />
                        ) : null}
                        {p.name}
                      </span>
                      <span>
                        {PROVIDER_KIND[p.type] ?? p.type}
                        {p.url ? (
                          <>
                            {" "}
                            ·{" "}
                            <a
                              href="#"
                              onClick={(e) => {
                                e.preventDefault();
                                Player.OpenURL(p.url).catch(() => {});
                              }}
                            >
                              открыть
                            </a>
                          </>
                        ) : null}
                      </span>
                    </div>
                  ))}
                </div>
              </div>
            ) : null}

            <div className="panel">
              <div className="panel-title" style={{ fontSize: 16 }}>
                Источники
              </div>
              <div className="subtle" style={{ marginBottom: 10 }}>
                Ссылки на серии сохраняются отдельно для каждой серии.
              </div>
              <button
                className="btn small"
                onClick={() =>
                  setSourceTarget({ season: openSeason ?? 1, episode: 1 })
                }
              >
                <Icon name="link" size={14} /> Управлять источниками
              </button>
            </div>
          </aside>
        </div>
      </div>

      {downloadTarget ? (
        <DownloadDialog
          titleId={id}
          titleName={d.name}
          season={downloadTarget.season}
          episode={downloadTarget.episode}
          onClose={() => setDownloadTarget(null)}
        />
      ) : null}

      {sourceTarget ? (
        <SourceDialog
          titleId={id}
          season={sourceTarget.season}
          episode={sourceTarget.episode}
          onClose={() => setSourceTarget(null)}
        />
      ) : null}

      {playerFile ? (
        <PlayerModal file={playerFile} onClose={() => setPlayerFile(null)} />
      ) : null}
    </div>
  );
}
