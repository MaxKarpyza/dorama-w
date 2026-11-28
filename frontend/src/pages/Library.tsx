import { useEffect, useMemo, useState } from "react";
import type {
  LocalFile,
  ScanProgress,
  ScanResult,
} from "../../bindings/doramaw/internal/models/models.js";
import {
  Library,
  Player,
  errorText,
  formatBytes,
  formatDuration,
  on,
} from "../api";
import { useApp } from "../context";
import { Empty, ErrorBox, Icon, PageLoader } from "../components";
import { useAsync } from "../hooks";
import AttachDialog from "../dialogs/AttachDialog";
import PlayerModal from "../dialogs/PlayerModal";

export default function LibraryPage({
  toast,
}: {
  toast: (text: string, kind?: "info" | "ok" | "error") => void;
}) {
  const { bump } = useApp();
  const files = useAsync(async () => (await Library.Files()) ?? [], [bump]);
  const folders = useAsync(async () => (await Library.Folders()) ?? [], [bump]);
  const [tab, setTab] = useState("all");
  const [scan, setScan] = useState<ScanProgress | null>(null);
  const [scanning, setScanning] = useState(false);
  const [attach, setAttach] = useState<LocalFile | null>(null);
  const [player, setPlayer] = useState<LocalFile | null>(null);

  useEffect(() => {
    const offProgress = on<ScanProgress>("scan:progress", (p) => setScan(p));
    const offDone = on<ScanResult>("scan:done", (r) => {
      setScanning(false);
      setScan(null);
      files.reload();
      toast(
        `Сканирование: добавлено ${r.added}, обновлено ${r.updated}, без привязки ${r.unmatched}`,
        "ok",
      );
    });
    return () => {
      offProgress();
      offDone();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const list = useMemo(() => {
    const all = files.data ?? [];
    return tab === "unmatched" ? all.filter((f) => !f.titleId) : all;
  }, [files.data, tab]);

  const startScan = async () => {
    setScanning(true);
    try {
      await Library.Scan();
    } catch (err) {
      setScanning(false);
      toast(errorText(err), "error");
    }
  };

  const removeFile = async (file: LocalFile) => {
    if (
      !window.confirm(`Удалить запись «${file.path}»${file.titleId ? "" : ""}?`)
    )
      return;
    try {
      await Library.DeleteFile(file.id, false);
      files.reload();
    } catch (err) {
      toast(errorText(err), "error");
    }
  };

  if (files.loading || folders.loading)
    return (
      <div className="page">
        <PageLoader />
      </div>
    );

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1 className="page-title">Библиотека</h1>
          <p className="page-sub">
            Файлы на диске, привязанные к каталогу. Скачанные серии попадают
            сюда автоматически.
          </p>
        </div>
        <div className="inline">
          <button className="btn" onClick={startScan} disabled={scanning}>
            <Icon name="refresh" size={15} />{" "}
            {scanning ? "Сканируем…" : "Сканировать"}
          </button>
          <button
            className="btn primary"
            onClick={async () => {
              try {
                await Library.AddFolder();
                folders.reload();
              } catch (err) {
                toast(errorText(err), "error");
              }
            }}
          >
            <Icon name="plus" size={15} /> Папка
          </button>
        </div>
      </div>

      {scan || scanning ? (
        <div className="panel" style={{ marginBottom: 18 }}>
          <div className="job-title" style={{ fontSize: 13 }}>
            <Icon name="refresh" size={14} /> Сканирование{" "}
            {scan ? `${scan.done} / ${scan.total}` : "…"}
          </div>
          {scan ? (
            <div
              className="list-sub"
              style={{
                overflow: "hidden",
                textOverflow: "ellipsis",
                whiteSpace: "nowrap",
              }}
            >
              {scan.file}
            </div>
          ) : null}
          <div className="bar" style={{ marginTop: 10 }}>
            <span
              style={{
                width:
                  scan && scan.total > 0
                    ? `${(scan.done / scan.total) * 100}%`
                    : "10%",
              }}
            />
          </div>
        </div>
      ) : null}

      <div className="panel" style={{ marginBottom: 20 }}>
        <div className="label" style={{ marginBottom: 8 }}>
          Папки наблюдения
        </div>
        {(folders.data ?? []).length === 0 ? (
          <div className="subtle">
            Добавьте папку с видео — файлы сопоставятся с каталогом по имени.
          </div>
        ) : (
          <div className="chips">
            {(folders.data ?? []).map((folder) => (
              <span
                key={folder}
                className="chip active"
                style={{ display: "inline-flex", gap: 8, alignItems: "center" }}
              >
                <Icon name="folder" size={13} /> {folder}
                <button
                  className="btn icon ghost small"
                  style={{ width: 20, height: 20 }}
                  onClick={async () => {
                    try {
                      await Library.RemoveFolder(folder);
                      folders.reload();
                    } catch (err) {
                      toast(errorText(err), "error");
                    }
                  }}
                  aria-label="Убрать папку"
                >
                  <Icon name="close" size={11} />
                </button>
              </span>
            ))}
          </div>
        )}
      </div>

      <div className="tabs">
        <button
          className={`tab${tab === "all" ? " active" : ""}`}
          onClick={() => setTab("all")}
        >
          Все файлы
        </button>
        <button
          className={`tab${tab === "unmatched" ? " active" : ""}`}
          onClick={() => setTab("unmatched")}
        >
          Без привязки
        </button>
      </div>

      {files.error ? <ErrorBox text={files.error} /> : null}

      {list.length === 0 ? (
        <Empty
          title="Файлов нет"
          hint="Скачайте серию или добавьте папку и запустите сканирование."
        />
      ) : (
        <div className="rows">
          {list.map((file) => (
            <div
              key={file.id}
              className="list-row"
              style={{
                gridTemplateColumns: "62px minmax(0,1fr) auto",
                padding: "10px 12px",
                borderBottom: "1px solid var(--line-soft)",
                borderRadius: 0,
              }}
            >
              <div className="list-thumb" style={{ width: 54 }}>
                {file.titleId ? (
                  <img
                    src={`/thumb/${file.id}`}
                    alt=""
                    loading="lazy"
                    onError={(e) => {
                      (e.target as HTMLImageElement).style.display = "none";
                    }}
                  />
                ) : (
                  <div className="poster-fallback" style={{ fontSize: 18 }}>
                    <Icon name="film" size={18} />
                  </div>
                )}
              </div>
              <div style={{ minWidth: 0 }}>
                <div className="list-title">
                  {file.titleName || file.path.split(/[\\/]/).pop()}
                </div>
                <div className="list-sub">
                  {[
                    file.season > 0
                      ? `S${String(file.season).padStart(2, "0")}E${String(file.episode).padStart(2, "0")}`
                      : "",
                    file.durationMs ? formatDuration(file.durationMs) : "",
                    file.size ? formatBytes(file.size) : "",
                    file.width > 0 ? `${file.width}×${file.height}` : "",
                    file.vcodec,
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </div>
                {!file.titleId ? (
                  <div className="list-sub" style={{ color: "var(--accent)" }}>
                    Не привязан
                  </div>
                ) : null}
              </div>
              <div className="inline" style={{ gap: 6 }}>
                <button
                  className="btn small"
                  onClick={() => setPlayer(file)}
                  disabled={!file.titleId && false}
                >
                  <Icon name="play" size={13} /> Смотреть
                </button>
                <button
                  className="btn icon ghost small"
                  title="Внешний плеер"
                  onClick={async () => {
                    try {
                      await Player.PlayExternal(file.id);
                    } catch (err) {
                      toast(errorText(err), "error");
                    }
                  }}
                >
                  <Icon name="external" size={14} />
                </button>
                <button
                  className="btn icon ghost small"
                  title={file.titleId ? "Перепривязать" : "Привязать"}
                  onClick={() => setAttach(file)}
                >
                  <Icon name="link" size={14} />
                </button>
                {file.titleId ? (
                  <button
                    className="btn icon ghost small"
                    title="Отвязать"
                    onClick={async () => {
                      try {
                        await Library.DetachFile(file.id);
                        files.reload();
                      } catch (err) {
                        toast(errorText(err), "error");
                      }
                    }}
                  >
                    <Icon name="scissors" size={14} />
                  </button>
                ) : null}
                <button
                  className="btn icon ghost small"
                  title="Удалить из библиотеки"
                  onClick={() => removeFile(file)}
                >
                  <Icon name="trash" size={14} />
                </button>
              </div>
            </div>
          ))}
        </div>
      )}

      {attach ? (
        <AttachDialog
          file={attach}
          onClose={() => setAttach(null)}
          onDone={() => {
            files.reload();
            setAttach(null);
          }}
        />
      ) : null}
      {player ? (
        <PlayerModal file={player} onClose={() => setPlayer(null)} />
      ) : null}
    </div>
  );
}
