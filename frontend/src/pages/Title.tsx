import { useEffect, useMemo, useRef, useState } from "react";
import type {
  EpisodeAir,
  LocalFile,
  Season,
  SeasonOverview,
  TranslationStat,
} from "../../bindings/doramaw/internal/models/models.js";
import {
  Catalog,
  Episodes,
  Library,
  Player,
  errorText,
  formatDate,
  imageUrl,
  localToday,
  on,
} from "../api";
import { useApp } from "../context";
import {
  Empty,
  ErrorBox,
  Icon,
  Lightbox,
  PageLoader,
  Poster,
  isBL,
  useToast,
} from "../components";
import { useAsync } from "../hooks";
import { navigate } from "../router";
import { applyPlayerReturn, playNative } from "../player";
import SeriesDownloadDialog from "../dialogs/SeriesDownloadDialog";
import AllSeasonsDialog from "../dialogs/AllSeasonsDialog";

const PROVIDER_KIND: Record<string, string> = {
  flatrate: "Подписка",
  free: "Бесплатно",
  ads: "С рекламой",
  rent: "Аренда",
  buy: "Покупка",
};

const TRACK_LABELS: Record<string, string> = {
  original: "Оригинал",
  voice: "Озвучка",
  subtitles: "Субтитры",
  auto_subtitles: "Авто-субтитры",
};
const TRACK_ORDER = ["original", "voice", "subtitles", "auto_subtitles"];

// Короткая подпись типа перевода для чипа в списке серий.
const TRACK_SHORT: Record<string, string> = {
  original: "ориг.",
  voice: "озвучка",
  subtitles: "субт.",
  auto_subtitles: "авто-суб.",
};

const STATUS_RU: Record<string, string> = {
  upcoming: "анонс",
  ongoing: "онгоинг",
  finished: "завершён",
  cancelled: "отменён",
};

function trackKind(title: string, type: string): string {
  const low = (title || "").trim().toLowerCase();
  if (type === "voice" && (low === "оригинал" || low === "original")) {
    return "original";
  }
  return type;
}

function seasonTrackText(season: Season): string {
  const counts: Record<string, number> = {};
  for (const ep of season.episodes ?? []) {
    for (const type of ep.types ?? []) {
      counts[type] = (counts[type] ?? 0) + 1;
    }
  }
  return ["voice", "subtitles", "auto_subtitles"]
    .filter((type) => counts[type])
    .map((type) => `${TRACK_LABELS[type]}: ${counts[type]}`)
    .join(" · ");
}

export default function TitlePage({ id }: { id: string }) {
  const toast = useToast();
  const { bump, titleDownloads } = useApp();
  const dlInfo = titleDownloads[id];
  const details = useAsync(() => Catalog.Title(id), [id, bump]);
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
  const [overviews, setOverviews] = useState<Record<number, SeasonOverview>>(
    {},
  );
  const [seasonLoading, setSeasonLoading] = useState<number | null>(null);
  const [downloadTarget, setDownloadTarget] = useState<{
    season: number;
    episode: number;
  } | null>(null);
  const [seriesSeason, setSeriesSeason] = useState<number | null>(null);
  const [allSeasonsOpen, setAllSeasonsOpen] = useState(false);
  const [posterOpen, setPosterOpen] = useState(false);
  const [galleryOpen, setGalleryOpen] = useState<number | null>(null);

  // После завершённой загрузки бэкенд объявляет library:changed: файлы
  // тайтла нужно перечитать, иначе новая серия не появится в списке.
  useEffect(
    () =>
      on<{ titleId?: string }>("library:changed", (p) => {
        if (!p?.titleId || p.titleId === id) files.reload();
      }),
    [id, files.reload],
  );
  useEffect(
    () =>
      on("player:return", (p) => {
        void applyPlayerReturn(p).finally(() => files.reload());
      }),
    [files.reload],
  );

  const openUrl = (url: string) =>
    Player.OpenURL(url).catch((err) =>
      toast(`Не удалось открыть ссылку: ${errorText(err)}`, "error"),
    );

  const d = details.data;
  const trackTypeCounts = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const t of d?.translations ?? []) {
      const kind = trackKind(t.title, t.type);
      counts[kind] = (counts[kind] ?? 0) + 1;
    }
    return counts;
  }, [d]);
  const episodesBadge = useMemo(() => {
    const total = d?.episodes ?? 0;
    if (total <= 0) return "";
    const today = localToday();
    const aired = (d?.schedule ?? []).filter(
      (e) => e.date && e.date < today,
    ).length;
    if (aired > 0 && aired < total) return `вышло ${aired} из ${total}`;
    if (aired > 0) return `${total} сер. · все вышли`;
    return total === 1 ? "1 серия" : `${total} серий`;
  }, [d]);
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
  // Последняя скачанная серия каждого сезона: серии после неё считаются
  // новыми и выделяются рамкой.
  const lastDownloaded = useMemo(() => {
    const m: Record<number, number> = {};
    for (const f of files.data ?? []) {
      if (f.season > 0 && f.episode > 0)
        m[f.season] = Math.max(m[f.season] ?? 0, f.episode);
    }
    return m;
  }, [files.data]);

  /** Переводы (кто и какой тип), доступные для конкретной серии. */
  const episodeTracks = (
    ov: SeasonOverview | undefined,
    number: number,
  ): TranslationStat[] =>
    (ov?.translations ?? []).filter((t) => (t.numbers ?? []).includes(number));

  const seriesEpisodes = useMemo(() => {
    if (seriesSeason === null) return [];
    return (seasons[seriesSeason]?.episodes ?? []).map((ep) => ({
      number: ep.number,
      name: ep.name,
    }));
  }, [seasons, seriesSeason]);

  const downloadEpisodes = useMemo(() => {
    if (!downloadTarget) return [];
    return [
      {
        number: downloadTarget.episode,
        name:
          seasons[downloadTarget.season]?.episodes?.find(
            (e) => e.number === downloadTarget.episode,
          )?.name ?? `Серия ${downloadTarget.episode}`,
      },
    ];
  }, [downloadTarget, seasons]);

  useEffect(() => {
    if (!d) return;
    const list = d.seasonList ?? [];
    const preferred = list.find((s) => s.season >= 1) ?? list[0];
    if (preferred && openSeason === null) setOpenSeason(preferred.season);
  }, [d]);

  // Подпись живых данных: меняется, когда вышла новая серия или добавилась
  // новая озвучка/субтитры. По ней перезапрашиваем список серий сезона.
  const liveSig = useMemo(() => {
    const list = (d?.seasonList ?? [])
      .map((s) => `${s.season}:${s.episodeCount}`)
      .join(",");
    const tracks = (d?.translations ?? []).map((t) => t.id).join(",");
    return `${list}|${tracks}`;
  }, [d]);

  const seasonReq = useRef("");
  useEffect(() => {
    if (openSeason === null || !d) return;
    const key = `${id}:${openSeason}:${liveSig}`;
    if (seasonReq.current === key) return;
    seasonReq.current = key;
    setSeasonLoading(openSeason);
    Catalog.Season(id, openSeason)
      .then((season) => {
        if (season) setSeasons((prev) => ({ ...prev, [openSeason]: season }));
      })
      .catch((err) => toast(errorText(err), "error"))
      .finally(() => {
        if (seasonReq.current === key) setSeasonLoading(null);
      });
    // Кто и какими переводами озвучен каждый эпизод: сканирование стоит
    // запрос на серию, поэтому грузим в фоне и не мешаем списку.
    Episodes.Overview(id, openSeason)
      .then((ov) => {
        if (ov) setOverviews((prev) => ({ ...prev, [openSeason]: ov }));
      })
      .catch(() => {});
  }, [openSeason, id, liveSig, d, toast]);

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

  const cast = d.cast ?? [];
  const hasCastPhotos = cast.some((person) => !!person.profilePath);
  const siteUrl =
    d.provider === "adrama"
      ? "https://adrama.tv/"
      : d.provider === "serialy"
        ? "https://serialy-novinki.vip/"
        : "";
  const catalogPath = d.provider === "serialy" ? "/series" : "/doramas";
  const catalogLabel = d.provider === "serialy" ? "Сериалы" : "Дорамы";
  const seasonList = [...(d.seasonList ?? [])].sort(
    (a, b) => a.season - b.season,
  );
  const downloadSeasons = seasonList
    .filter((s) => s.season > 0)
    .map((s) => s.season);
  // Счётчики берём из живого списка сезонов: он обновляется при каждом
  // заходе в карточку, а метаданные остаются из кэша.
  const totalEpisodes =
    seasonList.reduce((acc, s) => acc + (s.episodeCount || 0), 0) ||
    d.episodes ||
    0;
  // Кольцо на кнопке показывает, сколько серий тайтла уже поставлено в очередь.
  const queueTotal =
    totalEpisodes > 0 ? totalEpisodes : Math.max(dlInfo?.active ?? 0, 1);
  const queueRatio =
    dlInfo && dlInfo.active > 0 ? Math.min(1, dlInfo.active / queueTotal) : 0;

  const toggleWatched = async (season: number, episode: number) => {
    try {
      await Library.MarkEpisode(
        id,
        season,
        episode,
        !watched.has(`${season}:${episode}`),
      );
      watchedList.reload();
    } catch (err) {
      toast(errorText(err), "error");
    }
  };

  const openPlayer = async (file: LocalFile) => {
    try {
      await playNative(files.data ?? [file], file);
    } catch (err) {
      toast(errorText(err), "error");
    }
  };

  return (
    <div className="page">
      <div className="detail-hero">
        <button
          className="btn ghost small hero-back"
          title={`Вернуться в каталог «${catalogLabel}»`}
          onClick={() => navigate(catalogPath)}
        >
          <span style={{ display: "inline-flex", transform: "scaleX(-1)" }}>
            <Icon name="chevronRight" size={14} />
          </span>{" "}
          {catalogLabel}
        </button>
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
            <button
              type="button"
              className="detail-poster"
              title="Открыть постер"
              onClick={() => setPosterOpen(true)}
            >
              <img src={imageUrl(d.posterPath, "w500")} alt="" />
            </button>
          ) : null}
          <div className="detail-info">
            <div className="detail-head">
              <div className="hero-eyebrow">
                {d.countries?.length ? d.countries.join(" · ") : "Дорама"}
                {d.status ? ` · ${STATUS_RU[d.status] || d.status}` : ""}
              </div>
              <h1 className="detail-title">{d.name}</h1>
              {d.originalName && d.originalName !== d.name ? (
                <div className="detail-original">{d.originalName}</div>
              ) : null}
            </div>
            {d.adult || isBL(d.genres) ? (
              <div className="detail-meta">
                {d.adult ? <span className="badge adult">18+</span> : null}
                {isBL(d.genres) ? <span className="badge bl">BL</span> : null}
              </div>
            ) : null}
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
              ) : null}
              <button
                className={`btn${fileMap.size > 0 ? "" : " primary"}`}
                title={
                  dlInfo && dlInfo.active > 0
                    ? `В очереди: ${dlInfo.active}${
                        totalEpisodes > 0 ? ` из ${totalEpisodes}` : ""
                      } серий`
                    : undefined
                }
                onClick={() => setSeriesSeason(openSeason ?? 1)}
              >
                {dlInfo && dlInfo.active > 0 ? (
                  <span className="btn-ring">
                    <svg
                      viewBox="0 0 24 24"
                      width={21}
                      height={21}
                      aria-hidden="true"
                    >
                      <circle
                        className="btn-ring-track"
                        cx="12"
                        cy="12"
                        r="9"
                        fill="none"
                        strokeWidth="3.5"
                        style={{ opacity: 0.5 }}
                      />
                      <circle
                        className="btn-ring-fill"
                        cx="12"
                        cy="12"
                        r="9"
                        fill="none"
                        strokeWidth="3.5"
                        strokeLinecap="round"
                        strokeDasharray={2 * Math.PI * 9}
                        strokeDashoffset={2 * Math.PI * 9 * (1 - queueRatio)}
                        transform="rotate(-90 12 12)"
                      />
                    </svg>
                  </span>
                ) : (
                  <>
                    <Icon name="download" size={15} /> Скачать серии
                  </>
                )}
              </button>
              {downloadSeasons.length > 1 ? (
                <button className="btn" onClick={() => setAllSeasonsOpen(true)}>
                  <Icon name="download" size={15} /> Все сезоны
                </button>
              ) : null}
              {d.trailerUrl ? (
                <button className="btn" onClick={() => openUrl(d.trailerUrl)}>
                  Трейлер
                </button>
              ) : null}
            </div>
          </div>
        </div>
      </div>

      <div className="detail-content">
        {(d.gallery ?? []).length > 0 ? (
          <div className="gallery-block">
            <div className="section-head">
              <h2 className="section-title">Кадры</h2>
              <span className="section-sub">{d.gallery?.length}</span>
            </div>
            <div className="gallery-row">
              {(d.gallery ?? []).map((src, i) => (
                <button
                  key={i}
                  type="button"
                  className="gallery-shot"
                  title="Открыть кадр"
                  onClick={() => setGalleryOpen(i)}
                >
                  <img src={imageUrl(src, "w342")} alt="" loading="lazy" />
                </button>
              ))}
            </div>
          </div>
        ) : null}
        <div className="detail-columns" style={{ marginTop: 26 }}>
          <div>
            <div className="section">
              <div className="section-head">
                <h2 className="section-title">Сезоны и серии</h2>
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
                      <div className="season-tools">
                        <button
                          className="btn ghost small"
                          onClick={() => setSeriesSeason(summary.season)}
                        >
                          <Icon name="download" size={14} /> Выбрать серии
                        </button>
                        {season ? (
                          <span className="season-availability">
                            {seasonTrackText(season)}
                          </span>
                        ) : null}
                      </div>
                    ) : null}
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
                          // Новая серия: после последней скачанной в сезоне
                          // и ещё без файла в библиотеке.
                          const isNew =
                            !file &&
                            (lastDownloaded[ep.season] ?? 0) > 0 &&
                            ep.number > lastDownloaded[ep.season];
                          const tracks = episodeTracks(
                            overviews[summary.season],
                            ep.number,
                          );
                          return (
                            <div
                              key={key}
                              className={`episode${isWatched ? " watched" : ""}${isNew ? " fresh" : ""}`}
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
                                {tracks.length > 0 ? (
                                  <div className="episode-tracks">
                                    {tracks.map((tr) => (
                                      <span
                                        key={tr.id}
                                        className="track-chip"
                                        title={`${TRACK_LABELS[tr.type] || tr.type}: ${tr.title}`}
                                      >
                                        <span className="track-kind">
                                          {TRACK_SHORT[tr.type] || tr.type}
                                        </span>
                                        {tr.title}
                                      </span>
                                    ))}
                                  </div>
                                ) : null}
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
                    // карточки без id открывать нельзя — сервер отвечает
                    // ошибкой «release_id должно быть ≥ 1»
                    .filter((t) => t.id && t.id !== "0")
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

            {cast.length > 0 ? (
              <div className="section">
                <div className="section-head">
                  <h2 className="section-title">В ролях</h2>
                </div>
                {hasCastPhotos ? (
                  <div className="cast-row">
                    {cast.map((person) => (
                      <button
                        key={person.id}
                        className="person"
                        onClick={() => {
                          if (!person.id) return;
                          navigate(
                            `/person/${encodeURIComponent(`${d.provider || "adrama"}:${person.id}`)}`,
                          );
                        }}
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
                ) : (
                  <p className="cast-plain">
                    {cast
                      .map((person) => person.name)
                      .filter(Boolean)
                      .join(", ")}
                  </p>
                )}
              </div>
            ) : null}
          </div>

          <aside className="aside-panel">
            {(d.schedule ?? []).length > 0 &&
            (d.status === "ongoing" || d.status === "upcoming") ? (
              <SchedulePanel schedule={d.schedule ?? []} />
            ) : null}

            <div className="panel">
              <div className="panel-title" style={{ fontSize: 16 }}>
                Детали
              </div>
              {(d.genres ?? []).length > 0 ? (
                <div className="kv">
                  <span>Жанры</span>
                  <span>{(d.genres ?? []).map((g) => g.name).join(", ")}</span>
                </div>
              ) : null}
              {TRACK_ORDER.filter((type) => trackTypeCounts[type]).map(
                (type) => (
                  <div className="kv" key={type}>
                    <span>{TRACK_LABELS[type]}</span>
                    <span>{trackTypeCounts[type]}</span>
                  </div>
                ),
              )}
              {episodesBadge ? (
                <div className="kv">
                  <span>Серий</span>
                  <span>{episodesBadge}</span>
                </div>
              ) : null}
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
                <span>Год</span>
                <span>
                  {d.firstAirDate ? d.firstAirDate.slice(0, 4) : d.year || "—"}
                </span>
              </div>
              <div className="kv">
                <span>Длительность серии</span>
                <span>{d.runtime > 0 ? `~${d.runtime} мин` : "—"}</span>
              </div>
              <div className="kv">
                <span>Статус</span>
                <span>{d.status ? STATUS_RU[d.status] || d.status : "—"}</span>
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
                  {d.voteAverage > 0
                    ? `${d.voteAverage.toFixed(1)} / 10${
                        d.voteCount > 0 ? ` (${d.voteCount})` : ""
                      }`
                    : "—"}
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
                        openUrl(
                          `https://www.imdb.com/title/${d.externalIds?.imdb_id}/`,
                        );
                      }}
                    >
                      Открыть
                    </a>
                  </span>
                </div>
              ) : null}
              {siteUrl ? (
                <div className="kv">
                  <span>ADrama</span>
                  <span>
                    <a
                      href="#"
                      onClick={(e) => {
                        e.preventDefault();
                        openUrl(siteUrl);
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
                                openUrl(p.url);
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
          </aside>
        </div>
      </div>

      {seriesSeason !== null ? (
        <SeriesDownloadDialog
          titleId={id}
          titleName={d.name}
          season={seriesSeason}
          episodes={seriesEpisodes}
          onClose={() => setSeriesSeason(null)}
        />
      ) : null}

      {downloadTarget ? (
        <SeriesDownloadDialog
          titleId={id}
          titleName={d.name}
          season={downloadTarget.season}
          episodeNumber={downloadTarget.episode}
          episodes={downloadEpisodes}
          onClose={() => setDownloadTarget(null)}
        />
      ) : null}

      {allSeasonsOpen ? (
        <AllSeasonsDialog
          titleId={id}
          titleName={d.name}
          seasons={downloadSeasons}
          onClose={() => setAllSeasonsOpen(false)}
        />
      ) : null}

      {posterOpen ? (
        <Lightbox
          src={imageUrl(d.posterLarge || d.posterPath, "original")}
          preview={imageUrl(d.posterPath, "w780")}
          alt={d.name}
          onClose={() => setPosterOpen(false)}
        />
      ) : null}

      {galleryOpen !== null && d.gallery?.[galleryOpen] ? (
        <Lightbox
          src={d.galleryLarge?.[galleryOpen] || d.gallery[galleryOpen]}
          preview={imageUrl(d.gallery[galleryOpen], "w780")}
          alt={`${d.name} — кадр ${galleryOpen + 1}`}
          index={galleryOpen + 1}
          total={d.gallery?.length}
          onPrev={() =>
            setGalleryOpen((cur) => {
              const n = d.gallery?.length ?? 0;
              return cur === null || n === 0 ? cur : (cur - 1 + n) % n;
            })
          }
          onNext={() =>
            setGalleryOpen((cur) => {
              const n = d.gallery?.length ?? 0;
              return cur === null || n === 0 ? cur : (cur + 1) % n;
            })
          }
          onClose={() => setGalleryOpen(null)}
        />
      ) : null}
    </div>
  );
}

// График выхода серий: прошедшие — приглушённо, ближайшая серия подсвечена.
function SchedulePanel({ schedule }: { schedule: EpisodeAir[] }) {
  const today = localToday();
  const sorted = [...schedule]
    .filter((e) => e.date)
    .sort((a, b) =>
      a.season !== b.season ? a.season - b.season : a.episode - b.episode,
    );
  const nextIdx = sorted.findIndex((e) => e.date >= today);
  return (
    <div className="panel">
      <div className="panel-title" style={{ fontSize: 16 }}>
        График выхода
      </div>
      <div style={{ display: "flex", flexWrap: "wrap", gap: 6 }}>
        {sorted.map((e, i) => {
          const aired = e.date < today;
          const isNext = i === nextIdx;
          return (
            <span
              key={`${e.season}-${e.episode}`}
              className="badge"
              style={
                isNext
                  ? {
                      borderColor: "var(--accent)",
                      color: "var(--accent-strong)",
                    }
                  : aired
                    ? { opacity: 0.55 }
                    : undefined
              }
              title={aired ? "Серия вышла" : "Запланировано"}
            >
              S{String(e.season).padStart(2, "0")}E
              {String(e.episode).padStart(2, "0")} · {formatDate(e.date)}
              {isNext ? " · следующая" : ""}
            </span>
          );
        })}
      </div>
    </div>
  );
}
