import { Player, Settings as SettingsApi } from "./api";

/** Применяет тему к <html>: «system» следует за настройкой ОС. */
export function applyTheme(theme: string) {
  const dark = window.matchMedia("(prefers-color-scheme: dark)").matches;
  const value = theme === "system" ? (dark ? "dark" : "light") : theme;
  document.documentElement.dataset.theme = value;
}

/** Android WebView: системных диалогов выбора папки нет — нужен свой. */
export function isAndroid(): boolean {
  return /android/i.test(navigator.userAgent);
}

declare global {
  interface Window {
    /** Java-мост Android WebView; на десктопе отсутствует. */
    wails?: {
      hasAllFilesAccess?: () => boolean;
      requestAllFilesAccess?: () => boolean;
      openVideoExternal?: (path: string) => boolean;
      /** Нативный плеер LibVLC на Android. */
      openNativePlayer?: (playlistJson: string) => boolean;
    };
  }
}

/* ---------- встроенный браузер папок (Android) ---------- */

interface FolderRequest {
  title: string;
  resolve: (path: string) => void;
}

let folderRequest: FolderRequest | null = null;
const folderListeners = new Set<() => void>();

function notifyFolder() {
  for (const fn of folderListeners) fn();
}

/** Подписка на открытие и закрытие браузера папок. */
export function onFolderPicker(fn: () => void): () => void {
  folderListeners.add(fn);
  return () => {
    folderListeners.delete(fn);
  };
}

/** Текущий запрос на выбор папки (null — браузер закрыт). */
export function folderPickerRequest(): FolderRequest | null {
  return folderRequest;
}

/** Закрывает браузер папок: выбранный путь или "" при отмене. */
export function closeFolderPicker(path: string) {
  const request = folderRequest;
  folderRequest = null;
  notifyFolder();
  request?.resolve(path);
}

/**
 * Выбор папки: на Android — встроенный браузер папок, на десктопе —
 * системный диалог. Возвращает выбранный путь или "" при отмене.
 */
export function pickFolder(title: string): Promise<string> {
  if (!isAndroid()) return SettingsApi.PickFolder(title);
  return new Promise<string>((resolve) => {
    folderRequest = { title, resolve };
    notifyFolder();
  });
}

/* ---------- внешний плеер ---------- */

/**
 * Открывает видео во внешнем плеере: на Android — через Java-мост по пути
 * файла, на десктопе — через сервис по id файла.
 */
export async function playExternal(
  fileId: number | null,
  path: string,
): Promise<void> {
  if (isAndroid()) {
    const bridge = window.wails;
    if (!bridge?.openVideoExternal) throw new Error("Внешний плеер недоступен");
    if (!bridge.openVideoExternal(path)) {
      throw new Error("Не удалось открыть файл во внешнем плеере");
    }
    return;
  }
  if (fileId === null) throw new Error("Файл не найден");
  await Player.PlayExternal(fileId);
}
