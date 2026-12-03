import { useEffect, useMemo, useState } from "react";
import type {
  LocalFile,
  ScanProgress,
  ScanResult,
} from "../../bindings/doramaw/internal/models/models.js";
import {
  Library,
  Settings as SettingsApi,
  errorText,
  formatBytes,
  formatDuration,
  imageUrl,
  on,
} from "../api";
import { useApp } from "../context";
import { Empty, ErrorBox, Icon, PageLoader } from "../components";
import { useAsync } from "../hooks";
import { navigate } from "../router";
import { isAndroid, pickFolder, playExternal } from "../platform";
import AttachDialog from "../dialogs/AttachDialog";
import PlayerModal from "../dialogs/PlayerModal";

export default function LibraryPage({
  toast,
}: {
  toast: (text: string, kind?: "info" | "ok" | "error") => void;
}) {
  const { bump, refresh } = useApp();
  const files = useAsync(async () => (await Library.Files()) ?? [], [bump]);
  const folders = useAsync(async () => (await Library.Folders()) ?? [], [bump]);
  const [tab, setTab] = useState("all");
  const [scan, setScan] = useState<ScanProgress | null>(null);
  const [scanning, setScanning] = useState(false);
  const [attach, setAttach] = useState<LocalFile | null>(null);
  const [player, setPlayer] = useState<LocalFile | null>(null);
  const [open, setOpen] = useState<string | null>(null);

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

  const groups = useMemo(() => {
    const all = files.data ?? [];
    const shown = tab === "unmatched" ? all.filter((f) => !f.titleId) : all;
    const map = new Map<
      string,
      {
        key: string;
        name: string;
        titleId: string;
        posterPath: string;
        posterFileId: number;
        files: LocalFile[];
        size: number;
      }
    >();
    for (const f of shown) {
      const dir = f.path.slice(
        0,
        Math.max(f.path.lastIndexOf("/"), f.path.lastIndexOf("\\"), 0),
      );
      const key = f.titleId ? `title:${f.titleId}` : `folder:${dir}`;
      let g = map.get(key);
      if (!g) {
        g = {
          key,
          name: f.titleId
            ? f.titleName || "Без названия"
            : dir.split(/[\\/]/).pop() || dir,
          titleId: f.titleId,
          posterPath: "",
          posterFileId: 0,
          files: [],
          size: 0,
        };
        map.set(key, g);
      }
      g.files.push(f);
      g.size += f.size;
    }
    for (const g of map.values()) {
      g.files.sort((a, b) =>
        a.season !== b.season
          ? a.season - b.season
          : a.episode !== b.episode
            ? a.episode - b.episode
            : a.path.localeCompare(b.path),
      );
      const withPoster = g.files.find((f) => f.titleId && f.posterPath) ?? null;
      g.posterPath = withPoster?.posterPath ?? "";
      g.posterFileId = (g.files.find((f) => f.titleId) ?? g.files[0]).id;
    }
    return [...map.values()].sort((a, b) => a.name.localeCompare(b.name, "ru"));
  }, [files.data, tab]);

  const openGroup = groups.find((g) => g.key === open) ?? null;

  const posterSrc = (
    g: Pick<(typeof groups)[number], "titleId" | "posterPath" | "posterFileId">,
  ) =>
    g.titleId
      ? g.posterPath
        ? imageUrl(g.posterPath)
        : `/thumb/${g.posterFileId}`
      : "";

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
        <h1 className="page-title">Библиотека</h1>
        <div className="inline">
          <button className="btn" onClick={startScan} disabled={scanning}>
            <Icon name="refresh" size={15} />{" "}
            {scanning ? "Сканируем…" : "Сканировать"}
          </button>
          <button
            className="btn primary"
            onClick={async () => {
              try {
                if (isAndroid()) {
                  // Нативного диалога на Android нет: выбираем папку в
                  // приложении и сохраняем её в настройках.
                  const dir = await pickFolder("Папка с видео");
                  if (!dir) return;
                  const current = await SettingsApi.Get();
                  const folders = current.libraryFolders ?? [];
                  if (!folders.includes(dir)) {
                    await SettingsApi.Save({
                      ...current,
                      libraryFolders: [...folders, dir],
                    });
                    await refresh();
                  }
                } else {
                  await Library.AddFolder();
                }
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

      {openGroup ? null : (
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
                  style={{
                    display: "inline-flex",
                    gap: 8,
                    alignItems: "center",
                  }}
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
      )}

      {files.error ? <ErrorBox text={files.error} /> : null}

      {openGroup ? (
        <>
          <div className="inline" style={{ marginBottom: 14 }}>
            <button className="btn" onClick={() => setOpen(null)}>
              <Icon name="chevronRight" size={14} /> Назад к карточкам
            </button>
          </div>
          <div
            className="inline"
            style={{ gap: 16, alignItems: "center", marginBottom: 18 }}
          >
            <div
              className="poster-art"
              style={{ width: 96, aspectRatio: "2 / 3", flexShrink: 0 }}
            >
              {openGroup.titleId ? (
                <img
                  src={posterSrc(openGroup)}
                  alt=""
                  onError={(e) => {
                    (e.target as HTMLImageElement).style.display = "none";
                  }}
                />
              ) : (
                <div className="poster-fallback">
                  <Icon name="folder" size={28} />
                </div>
              )}
            </div>
            <div>
              <h2 style={{ margin: "0 0 6px", fontSize: 20 }}>
                {openGroup.name}
              </h2>
              <div className="subtle">
                {[
                  openGroup.titleId ? "Скачано" : "Папка без привязки",
                  `${openGroup.files.length} ${
                    openGroup.files.length === 1
                      ? "файл"
                      : openGroup.files.length < 5
                        ? "файла"
                        : "файлов"
                  }`,
                  formatBytes(openGroup.size),
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </div>
              {openGroup.titleId ? (
                <button
                  className="btn small"
                  style={{ marginTop: 10 }}
                  onClick={() =>
                    navigate(`/title/${encodeURIComponent(openGroup.titleId)}`)
                  }
                >
                  <Icon name="external" size={13} /> Открыть в каталоге
                </button>
              ) : null}
            </div>
          </div>
          <div className="rows">
            {openGroup.files.map((file) => (
              <div
                key={file.id}
                className="list-row file-row"
                style={{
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
                    <div
                      className="list-sub"
                      style={{ color: "var(--accent)" }}
                    >
                      Не привязан
                    </div>
                  ) : null}
                </div>
                <div className="inline file-actions" style={{ gap: 6 }}>
                  <button className="btn small" onClick={() => setPlayer(file)}>
                    <Icon name="play" size={13} /> Смотреть
                  </button>
                  <button
                    className="btn icon ghost small"
                    title="Внешний плеер"
                    onClick={async () => {
                      try {
                        await playExternal(file.id, file.path);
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
        </>
      ) : (
        <>
          <div className="tabs" style={{ marginBottom: 16 }}>
            <button
              className={`tab${tab === "all" ? " active" : ""}`}
              onClick={() => setTab("all")}
            >
              Все карточки
            </button>
            <button
              className={`tab${tab === "unmatched" ? " active" : ""}`}
              onClick={() => setTab("unmatched")}
            >
              Без привязки
            </button>
          </div>

          {groups.length === 0 ? (
            <Empty
              title="Файлов нет"
              hint="Скачайте серию или добавьте папку и запустите сканирование."
            />
          ) : (
            <div className="grid">
              {groups.map((g) => (
                <button
                  key={g.key}
                  className="poster"
                  onClick={() => setOpen(g.key)}
                  title={g.name}
                >
                  <div className="poster-art">
                    {g.titleId ? (
                      <img
                        src={posterSrc(g)}
                        alt=""
                        loading="lazy"
                        onError={(e) => {
                          (e.target as HTMLImageElement).style.display = "none";
                        }}
                      />
                    ) : (
                      <div className="poster-fallback">
                        <Icon name="folder" size={30} />
                      </div>
                    )}
                    <div className="poster-badges">
                      <span className="badge">
                        {g.files.length}{" "}
                        {g.files.length === 1
                          ? "файл"
                          : g.files.length < 5
                            ? "файла"
                            : "файлов"}
                      </span>
                    </div>
                  </div>
                  <div className="poster-title">{g.name}</div>
                  <div className="list-sub">
                    {formatBytes(g.size)}
                    {g.titleId ? "" : " · папка"}
                  </div>
                </button>
              ))}
            </div>
          )}
        </>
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
