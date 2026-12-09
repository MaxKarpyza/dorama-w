import { Events } from "@wailsio/runtime";
import * as Catalog from "../bindings/doramaw/internal/app/catalogservice.js";
import * as Downloads from "../bindings/doramaw/internal/app/downloadservice.js";
import * as Episodes from "../bindings/doramaw/internal/app/episodeservice.js";
import * as Library from "../bindings/doramaw/internal/app/libraryservice.js";
import * as Player from "../bindings/doramaw/internal/app/playerservice.js";
import * as Settings from "../bindings/doramaw/internal/app/settingsservice.js";

export { Catalog, Downloads, Episodes, Library, Player, Settings };
export type * as Models from "../bindings/doramaw/internal/models/models.js";

const callPrefixes = ["Binding call failed: ", "failed to call binding: "];

export function errorText(err: unknown): string {
  if (err instanceof Error) {
    let msg = err.message;
    for (const p of callPrefixes) {
      if (msg.startsWith(p)) msg = msg.slice(p.length);
    }
    return msg;
  }
  return String(err ?? "Неизвестная ошибка");
}

export function on<T>(name: string, cb: (data: T) => void): () => void {
  return Events.On(name, (event: any) => cb(event.data as T));
}

/** Base64url (без выравнивания) — безопасный набор символов для пути URL. */
function base64Url(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary)
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/, "");
}

export function imageUrl(
  path: string | null | undefined,
  size = "w342",
): string {
  if (!path) return "";
  if (path.startsWith("http")) {
    // Миниатюры со сторонних CDN идут через локальный кэш, полную версию
    // при просмотре тянем напрямую — её на диск не складываем.
    // Адрес уходит в пути, а не в query: Android-мост ассетов
    // (WebViewAssetLoader) отбрасывает query-строку, и /rimg/{size}?u=…
    // до бэкенда не доезжает — картинки на телефоне ломаются.
    if (size === "original") return path;
    return `/rimg/${size}/${base64Url(path)}`;
  }
  return `/img/${size}${path.startsWith("/") ? "" : "/"}${path}`;
}

export function formatDate(value: string | null | undefined): string {
  if (!value) return "";
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(value);
  if (!m) return value;
  return `${m[3]}.${m[2]}.${m[1]}`;
}

/** Сегодняшняя дата в формате YYYY-MM-DD по локальному времени, а не UTC. */
export function localToday(): string {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes < 0) return "0 Б";
  const units = ["Б", "КБ", "МБ", "ГБ", "ТБ"];
  let v = bytes;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v >= 10 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}

export function formatDuration(ms: number): string {
  if (!ms || ms < 0) return "";
  const total = Math.round(ms / 1000);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0)
    return `${h}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
  return `${m}:${String(s).padStart(2, "0")}`;
}

export function formatSpeed(bps: number): string {
  if (!bps) return "";
  return `${formatBytes(bps)}/с`;
}

export function formatEta(sec: number): string {
  if (!sec || sec <= 0) return "";
  if (sec < 60) return `${sec} с`;
  const m = Math.round(sec / 60);
  if (m < 60) return `${m} мин`;
  const h = Math.floor(m / 60);
  return `${h} ч ${m % 60} мин`;
}

export const JOB_LABELS: Record<string, string> = {
  queued: "В очереди",
  probing: "Проверка",
  downloading: "Скачивание",
  muxing: "Склейка",
  done: "Готово",
  paused: "Пауза",
  failed: "Ошибка",
  cancelled: "Отменено",
};

export const COUNTRIES: { code: string; name: string }[] = [
  { code: "KR", name: "Корея" },
  { code: "CN", name: "Китай" },
  { code: "JP", name: "Япония" },
  { code: "TW", name: "Тайвань" },
  { code: "TH", name: "Таиланд" },
  { code: "PH", name: "Филиппины" },
  { code: "VN", name: "Вьетнам" },
  { code: "ID", name: "Индонезия" },
  { code: "IN", name: "Индия" },
  { code: "TR", name: "Турция" },
];
