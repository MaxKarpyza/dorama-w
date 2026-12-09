import type { LocalFile } from "../bindings/doramaw/internal/models/models.js";
import { Library } from "./api";
import { isAndroid } from "./platform";

/** Одна серия в плейлисте нативного плеера. */
export interface NativeItem {
  id: number;
  path: string;
  title: string;
  titleId: string;
  season: number;
  episode: number;
  positionMs: number;
  subtitlePath: string;
}

export interface NativePlaylist {
  items: NativeItem[];
  startIndex: number;
}

/** Хост встроенного плеера: компонент, который рисует контролы и окно VLC. */
type DesktopHost = (playlist: NativePlaylist) => void;

let desktopHost: DesktopHost | null = null;

/** Регистрирует компонент встроенного плеера (десктоп). */
export function setDesktopPlayerHost(host: DesktopHost | null) {
  desktopHost = host;
}

function subtitlePath(video: string): string {
  const dot = video.lastIndexOf(".");
  const slash = Math.max(video.lastIndexOf("/"), video.lastIndexOf("\\"));
  return dot > slash ? video.slice(0, dot) + ".vtt" : video + ".vtt";
}

function order(files: LocalFile[]): LocalFile[] {
  return [...files].sort(
    (a, b) =>
      a.season - b.season ||
      a.episode - b.episode ||
      a.path.localeCompare(b.path),
  );
}

interface ReturnedItem {
  titleId?: string;
  season?: number;
  episode?: number;
  positionMs?: number;
  durationMs?: number;
}

/** Сохраняет позиции, которые вернул нативный плеер (событие player:return). */
export async function applyPlayerReturn(payload: unknown): Promise<void> {
  const items = (payload as { items?: ReturnedItem[] } | null)?.items ?? [];
  for (const item of items) {
    if (!item.titleId) continue;
    await Library.SetPosition(
      item.titleId,
      item.season ?? 0,
      item.episode ?? 0,
      Math.max(0, Math.round(item.positionMs ?? 0)),
      Math.max(0, Math.round(item.durationMs ?? 0)),
    ).catch(() => {});
  }
}

/**
 * Запускает серию в нативном плеере: LibVLC в PlayerActivity на Android,
 * встроенный LibVLC в окне приложения на десктопе.
 * `files` — список серий тайтла, `positionMs` — позиция выбранной серии.
 */
export async function playNative(
  files: LocalFile[],
  file: LocalFile,
  positionMs = 0,
): Promise<void> {
  const list = order(
    files.some((f) => f.id === file.id) ? files : [...files, file],
  );
  const startIndex = Math.max(
    0,
    list.findIndex((f) => f.id === file.id),
  );
  const items: NativeItem[] = list.map((f) => ({
    id: f.id,
    path: f.path,
    title: f.titleName || f.path.split(/[\\/]/).pop() || "Серия",
    titleId: f.titleId,
    season: f.season,
    episode: f.episode,
    positionMs:
      f.id === file.id
        ? Math.max(0, positionMs)
        : Math.max(0, f.positionMs ?? 0),
    subtitlePath: subtitlePath(f.path),
  }));
  const payload: NativePlaylist = { items, startIndex };

  if (isAndroid()) {
    const ok = window.wails?.openNativePlayer?.(JSON.stringify(payload));
    if (!ok) throw new Error("Не удалось открыть нативный плеер");
    return;
  }
  if (!desktopHost) throw new Error("Плеер ещё не готов");
  desktopHost(payload);
}
