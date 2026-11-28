import { useEffect, useMemo, useState } from "react";
import type {
  DownloadProgress,
  DownloadState,
  Job,
} from "../../bindings/doramaw/internal/models/models.js";
import {
  Downloads,
  JOB_LABELS,
  errorText,
  formatBytes,
  formatEta,
  formatSpeed,
  on,
} from "../api";
import { useApp } from "../context";
import { Empty, ErrorBox, Icon, PageLoader } from "../components";
import DownloadDialog from "../dialogs/DownloadDialog";

const ACTIVE = new Set(["queued", "probing", "downloading", "muxing"]);

export default function DownloadsPage({
  toast,
}: {
  toast: (text: string, kind?: "info" | "ok" | "error") => void;
}) {
  const { bump, settings } = useApp();
  const [jobs, setJobs] = useState<Job[] | null>(null);
  const [progress, setProgress] = useState<Record<string, DownloadProgress>>(
    {},
  );
  const [error, setError] = useState<string | undefined>();
  const [addOpen, setAddOpen] = useState(false);

  const load = async () => {
    try {
      const list = await Downloads.Jobs();
      setJobs(list ?? []);
      setError(undefined);
    } catch (err) {
      setError(errorText(err));
    }
  };

  useEffect(() => {
    load();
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

  const activeCount = useMemo(
    () => (jobs ?? []).filter((j) => ACTIVE.has(j.status)).length,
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
        <div>
          <h1 className="page-title">Загрузки</h1>
          <p className="page-sub">
            {activeCount > 0 ? `${activeCount} в работе` : "Очередь пуста"} ·
            папка: {settings?.downloadDir || "—"}
          </p>
        </div>
        <div className="inline">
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
          <button className="btn primary" onClick={() => setAddOpen(true)}>
            <Icon name="plus" size={15} /> Добавить ссылку
          </button>
        </div>
      </div>

      {error ? <ErrorBox text={error} /> : null}

      {(jobs ?? []).length === 0 ? (
        <Empty
          title="Загрузок пока нет"
          hint="Вставьте прямую ссылку на HLS, DASH или видеофайл. Парсеры сайтов не поддерживаются."
        />
      ) : (
        <div>
          {(jobs ?? []).map((job) => {
            const p = progress[job.id];
            const percent =
              p?.percent ??
              (job.bytesTotal > 0 ? (job.bytesDone / job.bytesTotal) * 100 : 0);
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
                    {job.bytesTotal > 0 ? (
                      <span>
                        {formatBytes(job.bytesDone)} /{" "}
                        {formatBytes(job.bytesTotal)}
                      </span>
                    ) : job.bytesDone > 0 ? (
                      <span>{formatBytes(job.bytesDone)}</span>
                    ) : null}
                    {p?.speedBps ? (
                      <span>{formatSpeed(p.speedBps)}</span>
                    ) : null}
                    {p?.etaSec ? (
                      <span>осталось {formatEta(p.etaSec)}</span>
                    ) : null}
                    {p && p.segmentsTotal > 0 ? (
                      <span>
                        сегменты {p.segmentsDone}/{p.segmentsTotal}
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
                    <button
                      className="btn icon small"
                      title="Показать в папке"
                      onClick={() => act(() => Downloads.Reveal(job.id))}
                    >
                      <Icon name="external" size={14} />
                    </button>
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
