import { useEffect, useRef, useState } from "react";
import type { Settings } from "../../bindings/doramaw/internal/models/models.js";
import { Downloads, Settings as SettingsApi, errorText, on } from "../api";
type DirMoveProgress = {
  phase: "preparing" | "moving" | "done" | "error";
  done: number;
  total: number;
  error?: string;
};
import { useApp } from "../context";
import { Icon, useToast } from "../components";
import { applyTheme, isAndroid, pickFolder } from "../platform";

const THEMES = [
  { value: "system", label: "Как в системе" },
  { value: "dark", label: "Тёмная" },
  { value: "light", label: "Светлая" },
];

const HEIGHTS = [
  { value: 0, label: "Без ограничения" },
  { value: 720, label: "720p" },
  { value: 1080, label: "1080p" },
  { value: 1440, label: "1440p" },
  { value: 2160, label: "2160p" },
];

export default function SettingsPage() {
  const { settings, provider, version, refresh } = useApp();
  const toast = useToast();
  const android = isAndroid();
  const [form, setForm] = useState<Settings | null>(null);
  const [dirty, setDirty] = useState(false);
  const [testResult, setTestResult] = useState("");
  const [testBusy, setTestBusy] = useState(false);
  const [saving, setSaving] = useState(false);
  const [moving, setMoving] = useState(false);
  const [moveProgress, setMoveProgress] = useState("");
  const [allFiles, setAllFiles] = useState(false);
  // Папка, из которой переносим: после успешного переноса спрашиваем,
  // удалить ли её.
  const movedFrom = useRef("");

  // Доступ ко всем файлам выдаётся в системных настройках: статус узнаём
  // при возврате в приложение.
  useEffect(() => {
    if (!android) return;
    const check = () => setAllFiles(!!window.wails?.hasAllFilesAccess?.());
    const onVisible = () => {
      if (document.visibilityState === "visible") check();
    };
    check();
    document.addEventListener("visibilitychange", onVisible);
    window.addEventListener("focus", check);
    return () => {
      document.removeEventListener("visibilitychange", onVisible);
      window.removeEventListener("focus", check);
    };
  }, [android]);

  useEffect(
    () =>
      on<DirMoveProgress>("download:move", (p) => {
        if (p.phase === "moving") {
          setMoving(true);
          setMoveProgress(`Перенос файлов ${p.done} из ${p.total}…`);
        } else if (p.phase === "preparing") {
          setMoving(true);
          setMoveProgress("Останавливаем загрузки…");
        } else if (p.phase === "done" || p.phase === "error") {
          setMoving(false);
          setMoveProgress("");
          if (p.phase === "error") {
            toast(`Ошибка переноса: ${p.error}`, "error");
          } else if (p.error) {
            toast(`Папка изменена, но ${p.error}`, "error");
          } else {
            toast(`Файлы перенесены: ${p.total}`, "ok");
            const oldDir = movedFrom.current;
            movedFrom.current = "";
            if (oldDir && p.total > 0) {
              if (
                window.confirm(
                  `Удалить старую папку?\n\n${oldDir}\n\nФайлы уже перенесены в новую папку.`,
                )
              ) {
                Downloads.DeleteOldFolder(oldDir)
                  .then(() => toast("Старая папка удалена", "ok"))
                  .catch((err) =>
                    toast(
                      `Старая папка не удалена: ${errorText(err)}`,
                      "error",
                    ),
                  );
              }
            }
          }
          refresh();
        }
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );

  useEffect(() => {
    if (settings && (!form || !dirty)) {
      setForm({ ...settings, libraryFolders: settings.libraryFolders ?? [] });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [settings, dirty]);

  const patch = (part: Partial<Settings>) => {
    setForm((prev) => (prev ? { ...prev, ...part } : prev));
    setDirty(true);
  };

  if (!form) return null;

  const save = async () => {
    setSaving(true);
    try {
      const saved = await SettingsApi.Save(form);
      setForm({ ...saved, libraryFolders: saved.libraryFolders ?? [] });
      setDirty(false);
      await refresh();
      toast("Настройки сохранены", "ok");
    } catch (err) {
      toast(errorText(err), "error");
    } finally {
      setSaving(false);
    }
  };

  const testProvider = async () => {
    setTestBusy(true);
    try {
      setTestResult(await SettingsApi.TestProvider());
    } catch (err) {
      setTestResult(errorText(err));
    } finally {
      setTestBusy(false);
    }
  };

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1 className="page-title">Настройки</h1>
        </div>
        <div className="inline">
          {dirty ? (
            <span className="subtle">Есть несохранённые изменения</span>
          ) : null}
          <button
            className="btn primary"
            onClick={save}
            disabled={!dirty || saving}
          >
            <Icon name="check" size={15} />{" "}
            {saving ? "Сохраняем…" : "Сохранить"}
          </button>
        </div>
      </div>

      {android ? (
        <div className="panel" style={{ marginBottom: 14 }}>
          <div className="panel-title">Доступ ко всем файлам</div>
          <p className="panel-hint">
            Без этого разрешения приложение видит только свою папку. С
            разрешением можно выбирать папки с видео и складывать загрузки в
            любой каталог памяти устройства.
          </p>
          <div className="rows">
            <div className="form-row">
              <div className="form-row-label">
                <b>Статус</b>
                <span>Чтение файлов вне папки приложения</span>
              </div>
              <div className="inline">
                <span className={allFiles ? "" : "subtle"}>
                  {allFiles ? "Доступ разрешён" : "Доступ не выдан"}
                </span>
                <button
                  className="btn small"
                  onClick={() => window.wails?.requestAllFilesAccess?.()}
                >
                  Разрешить
                </button>
              </div>
            </div>
          </div>
        </div>
      ) : null}

      <div className="panel" style={{ marginBottom: 14 }}>
        <div className="panel-title">Каталог</div>
        <p className="panel-hint">
          Метаданные, серии и источники видео приходят с сервера ADrama.
          Региональных фильтров нет; скрывать 18+ можно вручную.
        </p>
        <div className="rows">
          <div className="form-row">
            <div className="form-row-label">
              <b>Провайдер</b>
              <span>Активный каталог</span>
            </div>
            <div>
              <div className="inline">
                <span>{provider?.name ?? "—"}</span>
                <button
                  className="btn small"
                  onClick={testProvider}
                  disabled={testBusy}
                >
                  {testBusy ? "Проверяем…" : "Проверить связь"}
                </button>
              </div>
              {testResult ? (
                <div className="subtle" style={{ marginTop: 8 }}>
                  {testResult}
                </div>
              ) : null}
            </div>
          </div>

          <div className="form-row">
            <div className="form-row-label">
              <b>Язык метаданных</b>
              <span>Названия и описания</span>
            </div>
            <select
              className="select"
              style={{ maxWidth: 260 }}
              value={form.language}
              onChange={(e) => patch({ language: e.target.value })}
            >
              <option value="ru-RU">Русский</option>
              <option value="en-US">English</option>
            </select>
          </div>

          <div className="form-row">
            <div className="form-row-label">
              <b>Показывать 18+</b>
              <span>
                Ничего не скрывается по региону; это единственный фильтр
              </span>
            </div>
            <label className="toggle">
              <input
                type="checkbox"
                checked={form.includeAdult}
                onChange={(e) => patch({ includeAdult: e.target.checked })}
              />
              <span className="toggle-track" />
              <span>{form.includeAdult ? "Показывать" : "Скрывать"}</span>
            </label>
          </div>
        </div>
      </div>

      <div className="panel" style={{ marginBottom: 14 }}>
        <div className="panel-title">Внешний вид</div>
        <div className="rows">
          <div className="form-row">
            <div className="form-row-label">
              <b>Тема</b>
              <span>Интерфейс приложения</span>
            </div>
            <select
              className="select"
              style={{ maxWidth: 260 }}
              value={form.theme}
              onChange={(e) => {
                patch({ theme: e.target.value });
                applyTheme(e.target.value);
              }}
            >
              {THEMES.map((t) => (
                <option key={t.value} value={t.value}>
                  {t.label}
                </option>
              ))}
            </select>
          </div>
        </div>
      </div>

      <div className="panel" style={{ marginBottom: 14 }}>
        <div className="panel-title">Загрузки</div>
        <p className="panel-hint">
          Прямые ссылки: HLS, DASH и файлы. Парсеры сайтов, обход защиты и DRM
          не поддерживаются.
        </p>
        <div className="rows">
          <div className="form-row">
            <div className="form-row-label">
              <b>Папка загрузок</b>
              <span>Куда складывать готовые MP4</span>
            </div>
            <div className="inline">
              <input
                className="input"
                style={{ maxWidth: 520 }}
                value={form.downloadDir}
                onChange={(e) => patch({ downloadDir: e.target.value })}
              />
              <button
                className="btn"
                onClick={async () => {
                  try {
                    const dir = android
                      ? await pickFolder("Папка загрузок")
                      : await Downloads.PickDownloadDir();
                    if (!dir) return;
                    // Меняется только папка загрузок: несохранённые правки
                    // остальных полей формы не теряются.
                    patch({ downloadDir: dir });
                    if (android) {
                      // На Android папку нужно записать сразу — иначе
                      // загрузки пойдут в старую.
                      const saved = await SettingsApi.Save({
                        ...form,
                        libraryFolders: form.libraryFolders ?? [],
                        downloadDir: dir,
                      });
                      setForm({
                        ...saved,
                        libraryFolders: saved.libraryFolders ?? [],
                      });
                      setDirty(false);
                      await refresh();
                    }
                  } catch (err) {
                    toast(errorText(err), "error");
                  }
                }}
              >
                Выбрать…
              </button>
              <button
                className="btn"
                disabled={moving}
                title="Сменить папку и перенести скачанные файлы"
                onClick={async () => {
                  try {
                    const dir = await pickFolder("Новая папка загрузок");
                    if (!dir) return;
                    movedFrom.current =
                      settings?.downloadDir ?? form.downloadDir;
                    setMoving(true);
                    setMoveProgress("Готовим перенос…");
                    await Downloads.MoveDownloadDir(dir);
                  } catch (err) {
                    setMoving(false);
                    setMoveProgress("");
                    toast(errorText(err), "error");
                  }
                }}
              >
                Перенести…
              </button>
            </div>
          </div>

          {moving ? (
            <div className="form-row">
              <div className="form-row-label">
                <b>Перенос папки</b>
                <span>Загрузки приостановлены до конца переноса</span>
              </div>
              <span className="subtle">{moveProgress}</span>
            </div>
          ) : null}

          <div className="form-row">
            <div className="form-row-label">
              <b>Одновременных задач</b>
              <span>1–6</span>
            </div>
            <input
              className="input"
              type="number"
              min={1}
              max={6}
              style={{ maxWidth: 120 }}
              value={form.maxJobs}
              onChange={(e) => patch({ maxJobs: Number(e.target.value) })}
            />
          </div>

          <div className="form-row">
            <div className="form-row-label">
              <b>Потоков на задачу</b>
              <span>Сегментов параллельно, 1–16</span>
            </div>
            <input
              className="input"
              type="number"
              min={1}
              max={16}
              style={{ maxWidth: 120 }}
              value={form.segmentsPerJob}
              onChange={(e) =>
                patch({ segmentsPerJob: Number(e.target.value) })
              }
            />
          </div>

          <div className="form-row">
            <div className="form-row-label">
              <b>Лимит скорости</b>
              <span>КБ/с, 0 — без ограничения</span>
            </div>
            <input
              className="input"
              type="number"
              min={0}
              style={{ maxWidth: 160 }}
              value={form.speedLimitKBps}
              onChange={(e) =>
                patch({ speedLimitKBps: Number(e.target.value) })
              }
            />
          </div>

          <div className="form-row">
            <div className="form-row-label">
              <b>Максимальное качество</b>
              <span>Вариант выше не выбирается автоматически</span>
            </div>
            <select
              className="select"
              style={{ maxWidth: 220 }}
              value={form.maxHeight}
              onChange={(e) => patch({ maxHeight: Number(e.target.value) })}
            >
              {HEIGHTS.map((h) => (
                <option key={h.value} value={h.value}>
                  {h.label}
                </option>
              ))}
            </select>
          </div>

          <div className="form-row">
            <div className="form-row-label">
              <b>Продолжать при запуске</b>
              <span>Незавершённые задачи возобновляются</span>
            </div>
            <label className="toggle">
              <input
                type="checkbox"
                checked={form.autoResume}
                onChange={(e) => patch({ autoResume: e.target.checked })}
              />
              <span className="toggle-track" />
              <span>{form.autoResume ? "Да" : "Нет"}</span>
            </label>
          </div>

          {android ? null : (
            <>
              <div className="form-row">
                <div className="form-row-label">
                  <b>ffmpeg</b>
                  <span>Склейка и ремукс; путь или имя в PATH</span>
                </div>
                <input
                  className="input"
                  style={{ maxWidth: 420 }}
                  value={form.ffmpegPath}
                  onChange={(e) => patch({ ffmpegPath: e.target.value })}
                />
              </div>

              <div className="form-row">
                <div className="form-row-label">
                  <b>ffprobe</b>
                  <span>Метаданные файлов</span>
                </div>
                <input
                  className="input"
                  style={{ maxWidth: 420 }}
                  value={form.ffprobePath}
                  onChange={(e) => patch({ ffprobePath: e.target.value })}
                />
              </div>

              <div className="form-row">
                <div className="form-row-label">
                  <b>Браузер для резолва</b>
                  <span>
                    Chrome или Edge для источников Alloha/Obrut; пусто —
                    автопоиск
                  </span>
                </div>
                <div
                  style={{
                    display: "flex",
                    gap: 8,
                    maxWidth: 420,
                    width: "100%",
                  }}
                >
                  <input
                    className="input"
                    value={form.browserPath ?? ""}
                    onChange={(e) => patch({ browserPath: e.target.value })}
                    placeholder="Автопоиск"
                  />
                  <button
                    type="button"
                    className="btn ghost small"
                    onClick={async () => {
                      try {
                        const path = await SettingsApi.PickBrowser();
                        if (path) patch({ browserPath: path });
                      } catch (err) {
                        toast(errorText(err), "error");
                      }
                    }}
                  >
                    Выбрать…
                  </button>
                </div>
              </div>
            </>
          )}
        </div>
      </div>

      <div className="panel" style={{ marginBottom: 14 }}>
        <div className="panel-title">Библиотека</div>
        <p className="panel-hint">
          Папки с видео для сканирования и сопоставления с каталогом.
        </p>
        <div className="rows">
          <div className="form-row">
            <div className="form-row-label">
              <b>Папки</b>
              <span>Глубина сканирования — 6 уровней</span>
            </div>
            <div>
              <div className="chips" style={{ marginBottom: 10 }}>
                {(form.libraryFolders ?? []).map((folder) => (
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
                      onClick={() =>
                        patch({
                          libraryFolders: (form.libraryFolders ?? []).filter(
                            (f) => f !== folder,
                          ),
                        })
                      }
                      aria-label="Удалить"
                    >
                      <Icon name="close" size={11} />
                    </button>
                  </span>
                ))}
                {(form.libraryFolders ?? []).length === 0 ? (
                  <span className="subtle">Пока пусто</span>
                ) : null}
              </div>
              <button
                className="btn small"
                onClick={async () => {
                  try {
                    const dir = await pickFolder("Папка с видео");
                    if (dir && !(form.libraryFolders ?? []).includes(dir)) {
                      patch({
                        libraryFolders: [...(form.libraryFolders ?? []), dir],
                      });
                    }
                  } catch (err) {
                    toast(errorText(err), "error");
                  }
                }}
              >
                <Icon name="plus" size={13} /> Добавить папку
              </button>
            </div>
          </div>

          <div className="form-row">
            <div className="form-row-label">
              <b>Кэш постеров</b>
              <span>МБ, 64–8192</span>
            </div>
            <input
              className="input"
              type="number"
              min={64}
              max={8192}
              style={{ maxWidth: 140 }}
              value={form.imageCacheMB}
              onChange={(e) => patch({ imageCacheMB: Number(e.target.value) })}
            />
          </div>
          <div className="form-row">
            <div className="form-row-label">
              <b>Кэш каталога</b>
              <span>Ответы API, 6 часов</span>
            </div>
            <button
              className="btn small"
              onClick={async () => {
                try {
                  await SettingsApi.ClearCache();
                  toast("Кэш каталога очищен", "ok");
                } catch (err) {
                  toast(errorText(err), "error");
                }
              }}
            >
              <Icon name="refresh" size={13} /> Очистить кэш каталога
            </button>
          </div>
        </div>
      </div>

      <div className="panel">
        <div className="panel-title">О программе</div>
        <div className="rows">
          <div className="form-row">
            <div className="form-row-label">
              <b>Версия</b>
              <span>DoramaW</span>
            </div>
            <span className="mono">v{version || "0.2.0"}</span>
          </div>
          {android ? null : (
            <div className="form-row">
              <div className="form-row-label">
                <b>Данные</b>
                <span>База, кэш и логи</span>
              </div>
              <button
                className="btn small"
                onClick={() =>
                  SettingsApi.OpenDataDir().catch((err) =>
                    toast(errorText(err), "error"),
                  )
                }
              >
                <Icon name="folder" size={13} /> Открыть папку данных
              </button>
            </div>
          )}
          <div className="form-row">
            <div className="form-row-label">
              <b>Загрузки</b>
              <span>Правовая заметка</span>
            </div>
            <div className="subtle">
              Приложение скачивает только по ссылке, которую вы указали, и не
              обходит защиту источников. Убедитесь, что у вас есть право на
              загрузку.
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
