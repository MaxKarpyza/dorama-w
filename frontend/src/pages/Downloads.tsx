import { useEffect, useMemo, useState } from "react";
import type {
  DownloadProgress,
  DownloadState,
  Job,
} from "../../bindings/doramaw/internal/models/models.js";
import type { Subscription } from "../../bindings/doramaw/internal/models/models.js";
import {
  Downloads,
  Episodes,
  JOB_LABELS,
  errorText,
  formatBytes,
  formatEta,
  formatSpeed,
  imageUrl,
  on,
} from "../api";
import { useApp } from "../context";
import { Empty, ErrorBox, Icon, PageLoader } from "../components";
import { isAndroid, playExternal } from "../platform";
import DownloadDialog from "../dialogs/DownloadDialog";

const ACTIVE = new Set(["queued", "probing", "downloading", "muxing"]);
const CLEARABLE = new Set(["done", "failed", "cancelled"]);

// Расчётный размер для потоковых загрузок, где точный размер неизвестен:
// средний размер уже скачанного сегмента × всего сегментов в плейлисте.
function estimatedTotal(
  bytesDone: number,
  segmentsDone: number,
  segmentsTotal: number,
): number {
  if (segmentsDone <= 0 || segmentsTotal <= 0 || bytesDone <= 0) return 0;
  return Math.round((bytesDone / segmentsDone) * segmentsTotal);
}

export default function DownloadsPage({
  toast,
}: {
  toast: (text: string, kind?: "info" | "ok" | "error") => void;
}) {
  const { bump } = useApp();
  const [jobs, setJobs] = useState<Job[] | null>(null);
  const [progress, setProgress] = useState<Record<string, DownloadProgress>>(
    {},
  );
  const [error, setError] = useState<string | undefined>();
  const [addOpen, setAddOpen] = useState(false);
  const [subs, setSubs] = useState<Subscription[]>([]);

  const load = async () => {
    try {
      const list = await Downloads.Jobs();
      setJobs(list ?? []);
      setError(undefined);
    } catch (err) {
      setError(errorText(err));
    }
  };

  const loadSubs = async () => {
    try {
      setSubs((await Episodes.Subscriptions()) ?? []);
    } catch {
      /* подписки не критичны для страницы */
    }
  };

  useEffect(() => {
    load();
    loadSubs();
  }, [bump]);

  useEffect(() => {
    const offProgress = on<DownloadProgress>("download:progress", (p) => {
      setProgress((prev) => ({ ...prev, [p.id]: p }));
    });
    const offState = on<DownloadState>("download:state", (s) => {
      setJobs((prev) => {
        if (!prev) return prev;
        let found = false;
        const next = prev.map((job) => {
          if (job.id !== s.id) return job;
          found = true;
          return { ...job, status: s.status, error: s.error };
        });
        if (!found) {
          load();
        }
        return next;
      });
      if (s.status === "done") {
        toast("Загрузка завершена", "ok");
        load();
      }
      if (s.status === "failed" && s.error)
        toast(`Ошибка: ${s.error}`, "error");
    });
    return () => {
      offProgress();
      offState();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const clearableCount = useMemo(
    () => (jobs ?? []).filter((j) => CLEARABLE.has(j.status)).length,
    [jobs],
  );

  const act = async (fn: () => Promise<unknown>) => {
    try {
      await fn();
      await load();
    } catch (err) {
      toast(errorText(err), "error");
    }
  };

  if (jobs === null && !error)
    return (
      <div className="page">
        <PageLoader />
      </div>
    );

  return (
    <div className="page">
      <div className="page-head">
        <h1 className="page-title">Загрузки</h1>
        <div className="inline">
          {clearableCount > 0 && (
            <button
              className="btn danger"
              onClick={() => {
                if (
                  !window.confirm(
                    "Очистить список? Активные и поставленные на паузу задачи останутся, остальные записи будут удалены. Файлы останутся на диске и в библиотеке.",
                  )
                )
                  return;
                act(() => Downloads.Clear());
              }}
            >
              <Icon name="close" size={15} /> Очистить список
            </button>
          )}
          {isAndroid() ? null : (
            <button
              className="btn"
              onClick={() =>
                Downloads.OpenDownloadsFolder().catch((err) =>
                  toast(errorText(err), "error"),
                )
              }
            >
              <Icon name="folder" size={15} /> Открыть папку
            </button>
          )}
          <button className="btn primary" onClick={() => setAddOpen(true)}>
            <Icon name="plus" size={15} /> Добавить ссылку
          </button>
        </div>
      </div>

      {subs.length > 0 ? (
        <div className="section">
          <div className="section-head">
            <h2 className="section-title" style={{ fontSize: 17 }}>
              Автозагрузка
            </h2>
            <button
              className="btn ghost small"
              onClick={() =>
                Episodes.CheckNow()
                  .then(() => toast("Проверка запущена", "ok"))
                  .catch((err) => toast(errorText(err), "error"))
              }
            >
              Проверить сейчас
            </button>
          </div>
          <div className="rows">
            {subs.map((sub) => (
              <div className="kv" key={sub.titleId}>
                <span style={{ display: "flex", alignItems: "center", gap: 9 }}>
                  {sub.posterPath ? (
                    <img
                      src={imageUrl(sub.posterPath, "w92")}
                      alt=""
                      style={{ width: 34, height: 48, borderRadius: 6 }}
                    />
                  ) : null}
                  <span>
                    <b>{sub.titleName}</b>
                    <br />
                    <span className="subtle">
                      с {sub.season}×{sub.fromEpisode} · последняя{" "}
                      {sub.lastEpisode}
                      {sub.lastError ? ` · ${sub.lastError}` : ""}
                    </span>
                  </span>
                </span>
                <span className="inline">
                  <button
                    className="btn small"
                    onClick={() =>
                      Episodes.SetEnabled(sub.titleId, !sub.enabled)
                        .then(loadSubs)
                        .catch((err) => toast(errorText(err), "error"))
                    }
                  >
                    {sub.enabled ? "Пауза" : "Включить"}
                  </button>
                  <button
                    className="btn small danger"
                    onClick={() =>
                      Episodes.Unsubscribe(sub.titleId)
                        .then(loadSubs)
                        .catch((err) => toast(errorText(err), "error"))
                    }
                  >
                    Убрать
                  </button>
                </span>
              </div>
            ))}
          </div>
        </div>
      ) : null}

      {error ? <ErrorBox text={error} /> : null}

      {(jobs ?? []).length === 0 ? (
        <Empty
          title="Загрузок пока нет"
          hint="Выберите серии в карточке дорамы или вставьте прямую ссылку на поток."
        />
      ) : (
        <div>
          {(jobs ?? []).map((job) => {
            const p = progress[job.id];
            // Свежее событие о прогрессе вместо значения из хранилища,
            // чтобы размер и скорость обновлялись без задержки.
            const bytesDone = p?.bytesDone ?? job.bytesDone;
            const bytesTotal = p?.bytesTotal ?? job.bytesTotal;
            const segmentsDone = p?.segmentsDone ?? job.segmentsDone;
            const segmentsTotal = p?.segmentsTotal ?? job.segmentsTotal;
            const speed = p?.speedBps ?? job.speedBps;
            const estimated =
              bytesTotal > 0
                ? 0
                : estimatedTotal(bytesDone, segmentsDone, segmentsTotal);
            const total = bytesTotal > 0 ? bytesTotal : estimated;
            const isActive = ACTIVE.has(job.status) || job.status === "paused";
            const percent =
              p?.percent ??
              (total > 0 ? (bytesDone / total) * 100 : 0);
            const statusClass =
              job.status === "downloading" || job.status === "muxing"
                ? "downloading"
                : job.status;
            return (
              <div className="job" key={job.id}>
                <div style={{ minWidth: 0 }}>
                  <div className="job-title">
                    <span className={`status-dot ${statusClass}`} />
                    {job.label || job.titleName || job.url}
                    {job.titleId ? (
                      <span className="badge">
                        {job.season > 0
                          ? `S${String(job.season).padStart(2, "0")}E${String(job.episode).padStart(2, "0")}`
                          : "тайтл"}
                      </span>
                    ) : null}
                  </div>
                  <div className="job-meta">
                    <span>{JOB_LABELS[job.status] ?? job.status}</span>
                    <span>{job.kind}</span>
                    {isActive || bytesDone > 0 ? (
                      <span
                        title={
                          bytesTotal > 0
                            ? "Загружено / размер файла"
                            : estimated > 0
                              ? "Загружено / расчётный размер (средний размер сегмента × всего сегментов)"
                              : "Загружено"
                        }
                      >
                        {formatBytes(bytesDone)}
                        {total > 0 ? (
                          <>
                            {" / "}
                            {bytesTotal > 0 ? "" : "≈"}
                            {formatBytes(total)}
                          </>
                        ) : null}
                      </span>
                    ) : null}
                    {isActive ? (
                      <span>
                        {speed > 0 ? formatSpeed(speed) : "0 КБ/с"}
                      </span>
                    ) : null}
                    {p?.etaSec ? (
                      <span>осталось {formatEta(p.etaSec)}</span>
                    ) : null}
                    {segmentsTotal > 0 ? (
                      <span>
                        сегменты {segmentsDone}/{segmentsTotal}
                      </span>
                    ) : null}
                  </div>
                  {job.error ? (
                    <div
                      className="job-meta"
                      style={{ color: "var(--danger)" }}
                    >
                      {job.error}
                    </div>
                  ) : null}
                  {ACTIVE.has(job.status) || job.status === "paused" ? (
                    <div
                      className={`bar${job.status === "done" ? " done" : job.status === "failed" ? " fail" : ""}`}
                    >
                      <span
                        style={{
                          width: `${Math.min(100, Math.max(0, percent))}%`,
                        }}
                      />
                    </div>
                  ) : null}
                  {job.outputPath ? (
                    <div
                      className="job-meta"
                      style={{
                        overflow: "hidden",
                        textOverflow: "ellipsis",
                        whiteSpace: "nowrap",
                      }}
                    >
                      {job.outputPath}
                    </div>
                  ) : null}
                </div>
                <div className="job-actions">
                  {ACTIVE.has(job.status) ? (
                    <button
                      className="btn icon small"
                      title="Пауза"
                      onClick={() => act(() => Downloads.Pause(job.id))}
                    >
                      <Icon name="pause" size={14} />
                    </button>
                  ) : null}
                  {job.status === "paused" || job.status === "failed" ? (
                    <button
                      className="btn icon small"
                      title="Продолжить"
                      onClick={() => act(() => Downloads.Resume(job.id))}
                    >
                      <Icon name="play" size={14} />
                    </button>
                  ) : null}
                  {job.status === "done" ? (
                    isAndroid() ? (
                      job.outputPath ? (
                        <button
                          className="btn icon small"
                          title="Внешний плеер"
                          onClick={async () => {
                            try {
                              await playExternal(null, job.outputPath);
                            } catch (err) {
                              toast(errorText(err), "error");
                            }
                          }}
                        >
                          <Icon name="play" size={14} />
                        </button>
                      ) : null
                    ) : (
                      <button
                        className="btn icon small"
                        title="Показать в папке"
                        onClick={() => act(() => Downloads.Reveal(job.id))}
                      >
                        <Icon name="external" size={14} />
                      </button>
                    )
                  ) : null}
                  {ACTIVE.has(job.status) ? (
                    <button
                      className="btn icon small danger"
                      title="Отменить"
                      onClick={() => act(() => Downloads.Cancel(job.id))}
                    >
                      <Icon name="close" size={14} />
                    </button>
                  ) : null}
                  <button
                    className="btn icon small danger"
                    title="Удалить"
                    onClick={() => {
                      if (
                        !window.confirm(
                          "Удалить задачу? Готовый файл тоже будет удалён.",
                        )
                      )
                        return;
                      act(() => Downloads.Remove(job.id, true));
                    }}
                  >
                    <Icon name="trash" size={14} />
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {addOpen ? (
        <DownloadDialog
          titleId=""
          titleName=""
          season={0}
          episode={0}
          onClose={() => {
            setAddOpen(false);
            load();
          }}
        />
      ) : null}
    </div>
  );
}
