import { useEffect, useMemo, useState } from "react";
import type {
  SeasonOverview,
  Subscription,
  Translation,
  TranslationStat,
} from "../../bindings/doramaw/internal/models/models.js";
import { Episodes, errorText } from "../api";
import { Icon, Modal, useToast } from "../components";

const TYPE_LABELS: Record<string, string> = {
  original: "Оригинал",
  voice: "Озвучка",
  subtitles: "Субтитры",
  auto_subtitles: "Авто-субтитры",
};
const TYPE_ORDER = ["original", "voice", "subtitles", "auto_subtitles"];

function kindOf(title: string, type: string): string {
  const low = (title || "").trim().toLowerCase();
  if (type === "voice" && (low === "оригинал" || low === "original")) {
    return "original";
  }
  return type;
}

function fileName(path: string): string {
  const i = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));
  return i >= 0 ? path.slice(i + 1) : path;
}

function pluralEpisodes(n: number): string {
  const mod10 = n % 10;
  const mod100 = n % 100;
  if (mod10 === 1 && mod100 !== 11) return `${n} серия`;
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) {
    return `${n} серии`;
  }
  return `${n} серий`;
}

// SeriesDownloadDialog downloads one episode or a range of episodes at once
// and can turn on automatic pickup of new ones.
export default function SeriesDownloadDialog({
  titleId,
  titleName,
  season,
  episodes,
  episodeNumber,
  onClose,
}: {
  titleId: string;
  titleName: string;
  season: number;
  episodes: { number: number; name: string }[];
  episodeNumber?: number;
  onClose: () => void;
}) {
  const toast = useToast();
  const single = episodeNumber !== undefined;
  const [tracks, setTracks] = useState<TranslationStat[]>([]);
  const [overview, setOverview] = useState<SeasonOverview | null>(null);
  const [translationId, setTranslationId] = useState(0);
  const [sourceId, setSourceId] = useState(0);
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [maxQuality, setMaxQuality] = useState(1080);
  const [subscribe, setSubscribe] = useState(false);
  const [subscription, setSubscription] = useState<Subscription | null>(null);
  const [loading, setLoading] = useState(true);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | undefined>();
  const [existing, setExisting] = useState<{ path: string }[] | null>(null);
  const episodesKey = useMemo(
    () => episodes.map((e) => e.number).join(","),
    [episodes],
  );

  useEffect(() => {
    let alive = true;
    setLoading(true);
    setError(undefined);
    setExisting(null);
    setTracks([]);
    setOverview(null);

    const loadTracks = single
      ? Episodes.EpisodeTranslations(titleId, season, episodeNumber).then(
          (list) =>
            (list ?? []).map((t: Translation): TranslationStat => ({
              id: t.id,
              title: t.title,
              type: kindOf(t.title, t.type),
              episodes: 1,
              total: 1,
              numbers: [episodeNumber ?? 0],
              sources: t.sources ?? [],
            })),
        )
      : Episodes.Overview(titleId, season).then((ov) => {
          if (alive && ov) setOverview(ov);
          return ov?.translations ?? [];
        });

    Promise.all([loadTracks, Episodes.Subscription(titleId)])
      .then(([list, sub]) => {
        if (!alive) return;
        setTracks(list);
        setSubscription(sub ?? null);
        if (list.length > 0) setTranslationId(list[0].id);
        if (sub && !single) {
          setSubscribe(true);
          setSelected(
            new Set(
              episodes
                .filter((e) => e.number > (sub.lastEpisode || 0))
                .map((e) => e.number),
            ),
          );
        } else {
          setSelected(
            new Set(single ? [episodeNumber] : episodes.map((e) => e.number)),
          );
        }
      })
      .catch((err) => alive && setError(errorText(err)))
      .finally(() => alive && setLoading(false));

    return () => {
      alive = false;
    };
  }, [titleId, season, episodesKey, episodeNumber, single]);

  const translation = useMemo(
    () => tracks.find((t) => t.id === translationId),
    [tracks, translationId],
  );
  const sources = translation?.sources ?? [];
  const sourceOptions = useMemo(() => {
    const map = new Map<number, (typeof sources)[number]>();
    for (const s of sources) {
      if (!map.has(s.sourceId)) map.set(s.sourceId, s);
    }
    return [...map.values()];
  }, [sources]);
  const showSources = sourceOptions.length > 1;

  const coveredNumbers = useMemo(() => {
    const nums = translation?.numbers ?? [];
    if (!single && nums.length > 0) return new Set(nums);
    return new Set(single ? [episodeNumber] : episodes.map((e) => e.number));
  }, [translation, single, episodeNumber, episodes]);

  useEffect(() => {
    if (single) return;
    setSelected((prev) => {
      let changed = false;
      const next = new Set<number>();
      for (const n of prev) {
        if (coveredNumbers.has(n)) next.add(n);
        else changed = true;
      }
      return changed ? next : prev;
    });
  }, [coveredNumbers, single]);

  useEffect(() => {
    if (sourceId !== 0 && !sourceOptions.some((s) => s.sourceId === sourceId)) {
      setSourceId(0);
    }
  }, [sourceOptions, sourceId]);

  const groups = useMemo(() => {
    const map = new Map<string, TranslationStat[]>();
    for (const t of tracks) {
      const list = map.get(t.type) ?? [];
      list.push(t);
      map.set(t.type, list);
    }
    return TYPE_ORDER.filter((type) => map.has(type)).map((type) => ({
      type,
      label: TYPE_LABELS[type] ?? type,
      items: map.get(type) ?? [],
    }));
  }, [tracks]);

  const typeCount = (type: string) => {
    const fromOverview = overview?.types?.find((t) => t.type === type);
    if (fromOverview) return fromOverview.episodes;
    const group = groups.find((g) => g.type === type);
    if (!group) return 0;
    return Math.max(...group.items.map((t) => t.episodes));
  };

  const toggle = (n: number) => {
    if (single || !coveredNumbers.has(n)) return;
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(n)) next.delete(n);
      else next.add(n);
      return next;
    });
  };

  const allSelected =
    selected.size === coveredNumbers.size && coveredNumbers.size > 0;
  const toggleAll = () =>
    setSelected(allSelected ? new Set() : new Set(coveredNumbers.values()));

  const queue = async (conflict: string) => {
    setRunning(true);
    setError(undefined);
    try {
      const numbers = [...selected].sort((a, b) => a - b);
      const result = await Episodes.DownloadEpisodes({
        titleId,
        season,
        episodes: numbers,
        translationId,
        sourceId,
        maxQuality,
        label: "",
        conflict,
      });
      if (subscribe && !single) {
        await Episodes.Subscribe({
          titleId,
          translationId,
          sourceId,
          season,
          fromEpisode: numbers[0],
          maxQuality,
        });
      }
      const queued = result?.queued?.length ?? 0;
      const failed = result?.failed ?? [];
      if (queued > 0) {
        toast(`В очередь добавлено: ${queued}`, "ok");
      }
      if (failed.length > 0) {
        const numbers = failed.map((f) => f.episode).join(", ");
        toast(
          `Не удалось: ${failed.length} (серии ${numbers}). ${failed[0].error}`,
          "error",
        );
      }
      if (queued > 0) onClose();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setRunning(false);
    }
  };

  const run = async () => {
    if (selected.size === 0) {
      setError("Выберите хотя бы одну серию");
      return;
    }
    setRunning(true);
    setError(undefined);
    setExisting(null);
    const numbers = [...selected].sort((a, b) => a - b);
    let found: { path: string }[] = [];
    try {
      found = (await Episodes.CheckExisting(titleId, season, numbers)) ?? [];
    } catch {
      found = [];
    }
    if (found.length > 0) {
      setExisting(found);
      setRunning(false);
      return;
    }
    await queue("");
  };

  const title = single
    ? `Скачать серию · ${titleName}`
    : `Скачать серии · ${titleName}`;

  return (
    <Modal title={title} onClose={onClose} wide>
      <>
        {loading ? (
          <div className="center-loader" style={{ padding: 26 }}>
            <div className="spinner" />
            <div className="subtle">
              {single ? "Загружаем дорожки…" : "Собираем озвучки и субтитры…"}
            </div>
          </div>
        ) : existing ? (
          <>
            {error ? <div className="error-box">{error}</div> : null}
            <div className="field">
              <span>Эти файлы уже есть в папке загрузок</span>
              <div
                style={{
                  maxHeight: 160,
                  overflow: "auto",
                  display: "grid",
                  gap: 4,
                  paddingRight: 4,
                }}
              >
                {existing.map((f) => (
                  <div key={f.path} className="subtle" title={f.path}>
                    {fileName(f.path)}
                  </div>
                ))}
              </div>
            </div>
            <div style={{ display: "grid", gap: 8 }}>
              <button
                className="btn"
                style={{
                  width: "100%",
                  justifyContent: "flex-start",
                  textAlign: "left",
                }}
                disabled={running}
                onClick={() => queue("overwrite")}
              >
                Переписать
              </button>
              <button
                className="btn"
                style={{
                  width: "100%",
                  justifyContent: "flex-start",
                  textAlign: "left",
                }}
                disabled={running}
                onClick={() => queue("number")}
              >
                Сохранить рядом с порядковым номером — „Название S01E01 (2).mp4"
              </button>
              <button
                className="btn"
                style={{
                  width: "100%",
                  justifyContent: "flex-start",
                  textAlign: "left",
                }}
                disabled={running}
                onClick={() => queue("translation")}
              >
                Добавить в название переводчика — „Название S01E01
                [MikaSalidle].mp4"
              </button>
            </div>
            <div className="modal-actions">
              <button
                className="btn ghost"
                disabled={running}
                onClick={() => setExisting(null)}
              >
                Отмена
              </button>
            </div>
          </>
        ) : (
          <>
            {error ? <div className="error-box">{error}</div> : null}
            {tracks.length === 0 ? (
              <div className="subtle">
                Для этой {single ? "серии" : "серии сезона"} нет доступных
                источников с возможностью скачивания.
              </div>
            ) : (
              <>
                <div className="available-row">
                  {groups.map((g) => (
                    <span key={g.type} className={`badge type-${g.type}`}>
                      {g.label}
                      {single ? "" : ` · ${typeCount(g.type)}`}
                    </span>
                  ))}
                  {!single && overview ? (
                    <span className="subtle">
                      из {pluralEpisodes(overview.episodes)}
                    </span>
                  ) : null}
                </div>

                <div className="field">
                  <span>Что скачиваем</span>
                  <div className="track-groups">
                    {groups.map((g) => (
                      <div key={g.type} className="track-group">
                        <div className="track-group-head">
                          <span className={`track-type type-${g.type}`}>
                            {g.label}
                          </span>
                          <span className="subtle">
                            {single
                              ? `${g.items.length} вар.`
                              : `${typeCount(g.type)} из ${overview?.episodes ?? episodes.length} серий`}
                          </span>
                        </div>
                        <div className="track-list">
                          {g.items.map((t) => (
                            <button
                              key={t.id}
                              type="button"
                              className={`track${t.id === translationId ? " on" : ""}`}
                              onClick={() => {
                                setTranslationId(t.id);
                                setSourceId(0);
                              }}
                            >
                              <span className="track-title">{t.title}</span>
                              <span className="track-meta">
                                {single
                                  ? `${t.sources?.length ?? 0} ист.`
                                  : `${t.episodes} из ${t.total} серий`}
                              </span>
                            </button>
                          ))}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>

                {showSources ? (
                  <div className="field">
                    <span>Источник</span>
                    <select
                      className="select"
                      value={sourceId}
                      onChange={(e) => setSourceId(Number(e.target.value))}
                    >
                      <option value={0}>Автоматически</option>
                      {sourceOptions.map((s) => (
                        <option key={s.sourceId} value={s.sourceId}>
                          {s.sourceName}
                        </option>
                      ))}
                    </select>
                  </div>
                ) : null}
                <div className="field">
                  <span>Максимальное качество</span>
                  <select
                    className="select"
                    value={maxQuality}
                    onChange={(e) => setMaxQuality(Number(e.target.value))}
                  >
                    <option value={0}>Любое</option>
                    <option value={480}>480p</option>
                    <option value={720}>720p</option>
                    <option value={1080}>1080p</option>
                  </select>
                </div>

                {single ? (
                  <div className="single-episode-box">
                    <Icon name="play" size={14} />
                    <span>{episodes[0]?.name || `Серия ${episodeNumber}`}</span>
                  </div>
                ) : (
                  <>
                    <div className="section-head" style={{ marginTop: 18 }}>
                      <span className="section-title" style={{ fontSize: 15 }}>
                        Серии · выбрано {selected.size} из {coveredNumbers.size}
                      </span>
                      <button className="btn ghost small" onClick={toggleAll}>
                        {allSelected ? "Снять все" : "Выбрать все"}
                      </button>
                    </div>
                    {coveredNumbers.size < episodes.length ? (
                      <div className="subtle" style={{ marginBottom: 8 }}>
                        {episodes.length - coveredNumbers.size} сер. нет в
                        выбранной дорожке — они недоступны для скачивания.
                      </div>
                    ) : null}
                    <div className="episode-picker">
                      {episodes.map((ep) => {
                        const on = selected.has(ep.number);
                        const available = coveredNumbers.has(ep.number);
                        return (
                          <label
                            key={ep.number}
                            className={`episode-pick${on ? " on" : ""}${
                              available ? "" : " off"
                            }`}
                            title={available ? undefined : "Нет в этой дорожке"}
                          >
                            <input
                              type="checkbox"
                              checked={on}
                              disabled={!available}
                              onChange={() => toggle(ep.number)}
                            />
                            <span>{ep.name || `Серия ${ep.number}`}</span>
                          </label>
                        );
                      })}
                    </div>

                    <label className="checkbox-row" style={{ marginTop: 16 }}>
                      <input
                        type="checkbox"
                        checked={subscribe}
                        onChange={(e) => setSubscribe(e.target.checked)}
                      />
                      <span>
                        Следить за новыми сериями и скачивать их автоматически
                        {subscription?.enabled ? " (уже включено)" : ""}
                      </span>
                    </label>
                  </>
                )}

                <div className="modal-actions">
                  <button className="btn ghost" onClick={onClose}>
                    Отмена
                  </button>
                  <button
                    className="btn primary"
                    disabled={running || selected.size === 0}
                    onClick={run}
                  >
                    {running ? (
                      <>
                        <div className="spinner small" /> Запускаем…
                      </>
                    ) : (
                      <>
                        <Icon name="download" size={15} /> В очередь (
                        {selected.size})
                      </>
                    )}
                  </button>
                </div>
              </>
            )}
          </>
        )}
      </>
    </Modal>
  );
}
