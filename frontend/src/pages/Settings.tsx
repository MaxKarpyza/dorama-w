import { useEffect, useState } from "react";
import type { Settings } from "../../bindings/doramaw/internal/models/models.js";
import { Downloads, Player, Settings as SettingsApi, errorText } from "../api";
import { useApp } from "../context";
import { Icon, useToast } from "../components";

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
  const [form, setForm] = useState<Settings | null>(null);
  const [dirty, setDirty] = useState(false);
  const [token, setToken] = useState("");
  const [tokenBusy, setTokenBusy] = useState(false);
  const [testResult, setTestResult] = useState("");
  const [saving, setSaving] = useState(false);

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

  const saveToken = async () => {
    if (!token.trim()) return;
    setTokenBusy(true);
    setTestResult("");
    try {
      const saved = await SettingsApi.SetTMDBToken(token.trim());
      setForm({ ...saved, libraryFolders: saved.libraryFolders ?? [] });
      setDirty(false);
      setToken("");
      await refresh();
      toast("Токен TMDB сохранён", "ok");
    } catch (err) {
      toast(errorText(err), "error");
    } finally {
      setTokenBusy(false);
    }
  };

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1 className="page-title">Настройки</h1>
          <p className="page-sub">Каталог, загрузки, библиотека и плеер.</p>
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

      <div className="panel" style={{ marginBottom: 14 }}>
        <div className="panel-title">Каталог</div>
        <p className="panel-hint">
          Данные приходят из TMDB. Без токена работает демо-каталог.
          Региональных фильтров нет; скрывать 18+ можно вручную.
        </p>
        <div className="rows">
          <div className="form-row">
            <div className="form-row-label">
              <b>Токен TMDB</b>
              <span>«API Read Access Token» из настроек аккаунта TMDB</span>
            </div>
            <div>
              <div className="inline">
                <input
                  className="input"
                  style={{ maxWidth: 420 }}
                  type="password"
                  placeholder={
                    form.tmdbTokenSet ? form.tmdbTokenMasked : "вставьте токен"
                  }
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                />
                <button
                  className="btn"
                  onClick={saveToken}
                  disabled={tokenBusy || !token.trim()}
                >
                  {tokenBusy ? "Проверяем…" : "Сохранить токен"}
                </button>
                {form.tmdbTokenSet ? (
                  <button
                    className="btn danger"
                    onClick={async () => {
                      try {
                        const saved = await SettingsApi.ClearTMDBToken();
                        setForm({
                          ...saved,
                          libraryFolders: saved.libraryFolders ?? [],
                        });
                        await refresh();
                        setTestResult("");
                        toast("Токен удалён, включён демо-каталог", "ok");
                      } catch (err) {
                        toast(errorText(err), "error");
                      }
                    }}
                  >
                    Удалить
                  </button>
                ) : null}
              </div>
              <div className="inline" style={{ marginTop: 10 }}>
                <button
                  className="btn small"
                  onClick={async () => {
                    try {
                      setTestResult(await SettingsApi.TestTMDB());
                    } catch (err) {
                      setTestResult(errorText(err));
                    }
                  }}
                >
                  Проверить соединение
                </button>
                <button
                  className="btn small ghost"
                  onClick={() =>
                    Player.OpenURL(
                      "https://www.themoviedb.org/settings/api",
                    ).catch(() => {})
                  }
                >
                  <Icon name="external" size={13} /> Где взять токен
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
                document.documentElement.dataset.theme =
                  e.target.value === "system"
                    ? window.matchMedia("(prefers-color-scheme: dark)").matches
                      ? "dark"
                      : "light"
                    : e.target.value;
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
                    const dir = await Downloads.PickDownloadDir();
                    if (dir) {
                      const saved = await SettingsApi.Get();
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
            </div>
          </div>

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
                    const dir = await SettingsApi.PickFolder("Папка с видео");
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
            <span className="mono">v{version || "0.1.0"}</span>
          </div>
          <div className="form-row">
            <div className="form-row-label">
              <b>Каталог</b>
              <span>Активный провайдер</span>
            </div>
            <span>
              {provider?.name ?? "—"}
              {provider?.hasToken ? " · токен задан" : " · демо"}
            </span>
          </div>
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
          <div className="form-row">
            <div className="form-row-label">
              <b>Атрибуция</b>
              <span>Обязательна по условиям TMDB</span>
            </div>
            <div className="subtle">
              This product uses the TMDB API but is not endorsed or certified by
              TMDB.{" "}
              <a
                href="#"
                onClick={(e) => {
                  e.preventDefault();
                  Player.OpenURL("https://www.themoviedb.org").catch(() => {});
                }}
              >
                themoviedb.org
              </a>
            </div>
          </div>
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
