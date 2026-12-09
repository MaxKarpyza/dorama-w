import { useEffect, useRef, useState } from "react";
import { Catalog, Episodes, errorText, on } from "../api";
import { Modal, useToast } from "../components";

const TYPE_LABELS: Record<string, string> = {
  original: "Оригинал",
  voice: "Озвучка",
  subtitles: "Субтитры",
  auto_subtitles: "Авто-субтитры",
};

// Событие "episodes:progress" в базе: по нему виден ход добавления серий всех
// сезонов, а событие с final = true подводит итог (queued/failed заполнены
// только в нём). События не генерируют биндинги, поэтому тип задан локально.
interface QueueProgress {
  titleId: string;
  season: number;
  done: number;
  total: number;
  episode: number;
  ok: boolean;
  error?: string;
  final: boolean;
  queued?: string[];
  failed?: { episode: number; error: string }[];
}

// AllSeasonsDialog ставит в очередь все серии перечисленных сезонов сразу.
export default function AllSeasonsDialog({
  titleId,
  titleName,
  seasons,
  onClose,
}: {
  titleId: string;
  titleName: string;
  seasons: number[];
  onClose: () => void;
}) {
  const toast = useToast();
  const [maxQuality, setMaxQuality] = useState(1080);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | undefined>();
  const [translationId, setTranslationId] = useState(0);
  const [tracks, setTracks] = useState<
    {
      id: number;
      title: string;
      type: string;
      episodes: number;
      total: number;
    }[]
  >([]);
  const [counts, setCounts] = useState<Record<number, number>>({});
  const [numbers, setNumbers] = useState<Record<number, number[]>>({});
  const [existing, setExisting] = useState<{ path: string }[] | null>(null);
  const [checked, setChecked] = useState(false);
  const [progress, setProgress] = useState<{
    done: number;
    total: number;
    failed: number;
    episode: number;
  } | null>(null);

  // DownloadEpisodes работает в фоне: факт запроса запоминается в pendingRef,
  // а финальное событие episodes:progress завершает его (тосты, закрытие).
  const pendingRef = useRef(false);
  const aliveRef = useRef(true);
  useEffect(() => {
    aliveRef.current = true;
    return () => {
      aliveRef.current = false;
      pendingRef.current = false;
    };
  }, []);
  // Обработчик финала пересобирается на каждом рендере и берётся через ref:
  // подписка на событие живёт одну, а замыкание всегда видит актуальные
  // onClose и toast.
  const finishRef = useRef<(p: QueueProgress) => void>(() => {});

  finishRef.current = (p: QueueProgress) => {
    if (!pendingRef.current) return;
    pendingRef.current = false;
    const queued = p.queued?.length ?? 0;
    const failed = p.failed ?? [];
    // Батч не стартовал целиком: серия не удалась ни одна.
    if (p.error && queued === 0 && failed.length === 0) {
      setError(p.error);
      setRunning(false);
      return;
    }
    if (queued > 0) toast(`В очередь добавлено: ${queued}`, "ok");
    if (failed.length > 0)
      toast(`Не удалось: ${failed.length}. ${failed[0].error}`, "error");
    onClose();
  };

  // Подписываемся один раз. Для батча по нескольким сезонам фильтруем только
  // по titleId: у рабочих событий season — сезон конкретной серии, у финального
  // он нулевой.
  useEffect(
    () =>
      on<QueueProgress>("episodes:progress", (p) => {
        if (!aliveRef.current) return;
        if (!pendingRef.current || p.titleId !== titleId) return;
        if (p.final) {
          finishRef.current(p);
          return;
        }
        setProgress((prev) => ({
          done: p.done,
          total: p.total,
          failed: (prev?.failed ?? 0) + (p.ok ? 0 : 1),
          episode: p.episode,
        }));
      }),
    [titleId],
  );

  // Список серий всех сезонов при маунте: нужен счётчики и для проверки
  // существующих файлов.
  useEffect(() => {
    let alive = true;
    setChecked(false);
    setError(undefined);
    Promise.all(seasons.map((s) => Catalog.Season(titleId, s)))
      .then(async (seasonList) => {
        if (!alive) return;
        const c: Record<number, number> = {};
        const n: Record<number, number[]> = {};
        seasonList.forEach((season, i) => {
          const s = seasons[i];
          const eps = (season?.episodes ?? [])
            .map((e) => e.number)
            .filter(Boolean);
          c[s] = eps.length;
          n[s] = eps;
        });
        setCounts(c);
        setNumbers(n);
        const overviews = await Promise.all(
          seasons.map((s) => Episodes.Overview(titleId, s).catch(() => null)),
        );
        if (!alive) return;
        const map = new Map<
          string,
          {
            id: number;
            title: string;
            type: string;
            episodes: number;
            total: number;
          }
        >();
        for (const ov of overviews) {
          for (const t of ov?.translations ?? []) {
            const key = `${t.type}\u0000${t.title.trim().toLowerCase()}`;
            const cur = map.get(key);
            if (cur) {
              cur.episodes += t.episodes;
              cur.total += t.total;
            } else {
              map.set(key, {
                id: t.id,
                title: t.title,
                type: t.type,
                episodes: t.episodes,
                total: t.total,
              });
            }
          }
        }
        const list = [...map.values()];
        setTracks(list);
        const rank = (t: { type: string }) =>
          t.type === "voice" ? 0 : t.type === "original" ? 1 : 2;
        const best = [...list].sort((a, b) => {
          const r = rank(a) - rank(b);
          if (r !== 0) return r;
          return b.episodes - a.episodes;
        })[0];
        if (best) setTranslationId(best.id);
      })
      .catch((err) => alive && setError(errorText(err)))
      .finally(() => alive && setChecked(true));
    return () => {
      alive = false;
    };
  }, [titleId, seasons.join(",")]);

  // Две фазы: сначала проверка существующих файлов во всех сезонах, затем
  // постановка в очередь.
  const start = async (conflict: string) => {
    if (running) return;
    setRunning(true);
    setError(undefined);
    if (existing === null) {
      let found: { path: string }[] = [];
      try {
        const pages = await Promise.all(
          seasons.map((s) =>
            Episodes.CheckExisting(titleId, s, numbers[s] ?? []),
          ),
        );
        found = pages.flat().filter(Boolean) as { path: string }[];
      } catch {
        found = [];
      }
      if (found.length > 0) {
        setExisting(found);
        setRunning(false);
        return;
      }
    }
    pendingRef.current = true;
    const total = Object.values(counts).reduce((a, b) => a + b, 0);
    setProgress({ done: 0, total, failed: 0, episode: 0 });
    try {
      // Фон: результат пуст, итог приходит событием с final = true.
      await Episodes.DownloadEpisodes({
        titleId,
        season: seasons[0] ?? 1,
        seasons,
        episodes: [],
        translationId,
        sourceId: 0,
        maxQuality,
        label: "",
        conflict,
      });
    } catch (err) {
      pendingRef.current = false;
      setRunning(false);
      setError(errorText(err));
    }
  };

  return (
    <Modal title={`Скачать все сезоны · ${titleName}`} onClose={onClose} wide>
      {error ? <div className="error-box">{error}</div> : null}
      {!checked ? (
        <div className="subtle">Загружаем список серий…</div>
      ) : (
        <>
          <div className="field">
            <span>Сезоны</span>
            <div className="available-row">
              {seasons.map((s) => (
                <span key={s} className="badge">
                  Сезон {s} · {counts[s] ?? 0} сер.
                </span>
              ))}
            </div>
          </div>
          <div className="field">
            <span>Перевод</span>
            <select
              className="select"
              value={translationId}
              onChange={(e) => setTranslationId(Number(e.target.value))}
            >
              <option value={0}>Автоматически (лучший источник)</option>
              {tracks.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.title} · {TYPE_LABELS[t.type] ?? t.type} · {t.episodes}/
                  {t.total} сер.
                </option>
              ))}
            </select>
          </div>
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
          {running ? (
            <div className="queue-panel" role="status" aria-live="polite">
              <div className="queue-panel-top">
                <div className="spinner big" />
                <div className="queue-panel-body">
                  <div className="queue-panel-title">
                    Добавляем серии в очередь
                  </div>
                  <div className="queue-panel-detail">
                    Сейчас: серия {progress?.episode} · ошибок:{" "}
                    {progress?.failed ?? 0}
                  </div>
                </div>
                <div className="queue-panel-count">
                  <b>{progress?.done ?? 0}</b>
                  <span>/{progress?.total ?? 0}</span>
                </div>
              </div>
              <div className="bar">
                <span
                  style={{
                    width: `${Math.round(
                      ((progress?.done ?? 0) /
                        Math.max(1, progress?.total ?? 0)) *
                        100,
                    )}%`,
                  }}
                />
              </div>
            </div>
          ) : null}
          {existing ? (
            <>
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
                      {f.path.split(/[\\/]/).pop()}
                    </div>
                  ))}
                </div>
              </div>
              <div className="modal-actions">
                <button
                  className="btn"
                  disabled={running}
                  onClick={() => start("overwrite")}
                >
                  Переписать
                </button>
                <button
                  className="btn ghost"
                  disabled={running}
                  onClick={() => start("number")}
                >
                  Сохранить рядом
                </button>
              </div>
            </>
          ) : (
            <div className="modal-actions">
              <button
                className="btn ghost"
                disabled={running}
                onClick={onClose}
              >
                Отмена
              </button>
              <button
                className="btn"
                disabled={running || !checked}
                onClick={() => start("")}
              >
                Скачать все сезоны
              </button>
            </div>
          )}
        </>
      )}
    </Modal>
  );
}
