import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import type {
  Genre,
  HomeSection,
  Title,
} from "../bindings/doramaw/internal/models/models.js";
import { imageUrl } from "./api";
import { isAndroid } from "./platform";

type IconName =
  | "home"
  | "compass"
  | "search"
  | "bookmark"
  | "library"
  | "download"
  | "settings"
  | "play"
  | "pause"
  | "close"
  | "trash"
  | "folder"
  | "link"
  | "check"
  | "star"
  | "chevronDown"
  | "chevronRight"
  | "arrowUp"
  | "external"
  | "refresh"
  | "plus"
  | "info"
  | "heart"
  | "clock"
  | "film"
  | "user"
  | "list"
  | "more"
  | "scissors";

const ICONS: Record<IconName, React.ReactNode> = {
  home: (
    <>
      <path d="M3 10.7 12 3l9 7.7" />
      <path d="M5.5 9.4V21h13V9.4" />
    </>
  ),
  compass: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="m15.6 8.4-2.1 5.1-5.1 2.1 2.1-5.1z" />
    </>
  ),
  search: (
    <>
      <circle cx="11" cy="11" r="7" />
      <path d="m20.2 20.2-3.7-3.7" />
    </>
  ),
  bookmark: <path d="M6.5 3.5h11v17l-5.5-3.7-5.5 3.7z" />,
  library: (
    <>
      <rect x="3.5" y="4.5" width="7" height="15" rx="1" />
      <rect x="13.5" y="4.5" width="7" height="7" rx="1" />
      <rect x="13.5" y="14" width="7" height="5.5" rx="1" />
    </>
  ),
  download: (
    <>
      <path d="M12 3.5v11" />
      <path d="m7.5 10.5 4.5 4.5 4.5-4.5" />
      <path d="M4 20.5h16" />
    </>
  ),
  settings: (
    <>
      <circle cx="12" cy="12" r="3" />
      <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1-1.6 1.7 1.7 0 0 0-1.9.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.6-1 1.7 1.7 0 0 0-.3-1.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.9.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.9-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.9V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z" />
    </>
  ),
  play: <path d="M8 5.5v13l11-6.5z" fill="currentColor" stroke="none" />,
  pause: (
    <>
      <rect
        x="7"
        y="5"
        width="3.5"
        height="14"
        rx="1"
        fill="currentColor"
        stroke="none"
      />
      <rect
        x="13.5"
        y="5"
        width="3.5"
        height="14"
        rx="1"
        fill="currentColor"
        stroke="none"
      />
    </>
  ),
  close: (
    <>
      <path d="m5 5 14 14" />
      <path d="M19 5 5 19" />
    </>
  ),
  trash: (
    <>
      <path d="M4 7h16" />
      <path d="M9 7V4.5h6V7" />
      <path d="M6 7l1 13h10l1-13" />
    </>
  ),
  folder: <path d="M3 6.5h6l2 2.5h10v10.5H3z" />,
  link: (
    <>
      <path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1.7 1.7" />
      <path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1.7-1.7" />
    </>
  ),
  check: <path d="m4.5 12.5 5 5 10-10" />,
  star: (
    <path d="m12 3.7 2.6 5.3 5.8.8-4.2 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8L3.6 9.8l5.8-.8z" />
  ),
  chevronDown: <path d="m6 9.5 6 6 6-6" />,
  chevronRight: <path d="m9.5 6 6 6-6 6" />,
  arrowUp: (
    <>
      <path d="M12 20V5" />
      <path d="m5.5 11.5 6.5-6.5 6.5 6.5" />
    </>
  ),
  external: (
    <>
      <path d="M14 4h6v6" />
      <path d="M20 4 10 14" />
      <path d="M18 14v6H4V6h6" />
    </>
  ),
  refresh: (
    <>
      <path d="M20 11a8 8 0 1 0-2.3 6.3" />
      <path d="M20 4v7h-7" />
    </>
  ),
  plus: (
    <>
      <path d="M12 5v14" />
      <path d="M5 12h14" />
    </>
  ),
  info: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 11v6" />
      <path d="M12 7.5v.5" />
    </>
  ),
  heart: (
    <path d="M12 20.2S4 15.2 4 9.6A4.4 4.4 0 0 1 12 6.8a4.4 4.4 0 0 1 8 2.8c0 5.6-8 10.6-8 10.6z" />
  ),
  clock: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5.3l3.5 2" />
    </>
  ),
  film: (
    <>
      <rect x="3" y="4.5" width="18" height="15" rx="2" />
      <path d="M7 4.5v15M17 4.5v15M3 9h4M3 15h4M17 9h4M17 15h4" />
    </>
  ),
  user: (
    <>
      <circle cx="12" cy="8" r="4" />
      <path d="M4.5 20.5a7.5 7.5 0 0 1 15 0" />
    </>
  ),
  list: (
    <>
      <path d="M4 6h16M4 12h16M4 18h16" />
    </>
  ),
  more: (
    <>
      <circle cx="5" cy="12" r="1.4" fill="currentColor" stroke="none" />
      <circle cx="12" cy="12" r="1.4" fill="currentColor" stroke="none" />
      <circle cx="19" cy="12" r="1.4" fill="currentColor" stroke="none" />
    </>
  ),
  scissors: (
    <>
      <circle cx="6" cy="6" r="2.5" />
      <circle cx="6" cy="18" r="2.5" />
      <path d="M8 8l11 8M8 16 19 8" />
    </>
  ),
};

export function Icon({ name, size = 18 }: { name: IconName; size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {ICONS[name]}
    </svg>
  );
}

export function Spinner({ big = false }: { big?: boolean }) {
  return (
    <div className={big ? "spinner big" : "spinner"} aria-label="Загрузка" />
  );
}

/**
 * Глиф бренда (киноплёнка + play) — тот же контур, что на иконке приложения.
 * Пути заданы в сетке 1024×1024 из build/android/appicon-glyph.svg.
 */
export function BrandGlyph({ className }: { className?: string }) {
  return (
    <svg
      className={className}
      viewBox="0 0 1024 1024"
      fill="currentColor"
      aria-hidden="true"
    >
      <path
        fillRule="evenodd"
        d="M 186,200 H 302 A 34,34 0 0 1 336,234 V 786 A 34,34 0 0 1 302,820 H 186 A 34,34 0 0 1 152,786 V 234 A 34,34 0 0 1 186,200 Z M 220,268 H 264 A 24,24 0 0 1 288,292 V 340 A 24,24 0 0 1 264,364 H 220 A 24,24 0 0 1 196,340 V 292 A 24,24 0 0 1 220,268 Z M 220,424 H 264 A 24,24 0 0 1 288,448 V 496 A 24,24 0 0 1 264,520 H 220 A 24,24 0 0 1 196,496 V 448 A 24,24 0 0 1 220,424 Z M 220,580 H 264 A 24,24 0 0 1 288,604 V 652 A 24,24 0 0 1 264,676 H 220 A 24,24 0 0 1 196,652 V 604 A 24,24 0 0 1 220,580 Z M 196,820 V 760 A 24,24 0 0 1 220,736 H 264 A 24,24 0 0 1 288,760 V 820 Z"
      />
      <path
        d="M 432,356 L 740,510 L 432,664 Z"
        stroke="currentColor"
        strokeWidth={48}
        strokeLinejoin="round"
      />
    </svg>
  );
}

export function PageLoader() {
  return (
    <div className="center-loader">
      <Spinner big />
    </div>
  );
}

export function ErrorBox({ text }: { text: string }) {
  return <div className="error-box">{text}</div>;
}

export function Empty({ title, hint }: { title: string; hint?: string }) {
  return (
    <div className="empty">
      <Icon name="film" size={26} />
      <div className="empty-title">{title}</div>
      {hint ? <div>{hint}</div> : null}
    </div>
  );
}

/* ---------- toasts ---------- */

type ToastKind = "info" | "ok" | "error";
interface ToastItem {
  id: number;
  text: string;
  kind: ToastKind;
}

const ToastCtx = createContext<(text: string, kind?: ToastKind) => void>(
  () => {},
);

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const push = useCallback((text: string, kind: ToastKind = "info") => {
    const id = Date.now() + Math.random();
    setItems((list) => [...list, { id, text, kind }]);
    setTimeout(() => setItems((list) => list.filter((t) => t.id !== id)), 4500);
  }, []);
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div className="toasts">
        {items.map((t) => (
          <div key={t.id} className={`toast ${t.kind}`}>
            {t.text}
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  );
}

export function useToast() {
  return useContext(ToastCtx);
}

/* ---------- modal ---------- */

export function Modal({
  title,
  onClose,
  children,
  wide,
  footer,
  className,
}: {
  title: string;
  onClose: () => void;
  children: React.ReactNode;
  wide?: boolean;
  footer?: React.ReactNode;
  className?: string;
}) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  // Кнопка «Назад» в Android закрывает верхний модал: добавляем запись в
  // историю и снимаем её, если модал закрыли кнопкой. Хеш-роутер слушает
  // только hashchange, поэтому навигация не затрагивается.
  const closeRef = useRef(onClose);
  closeRef.current = onClose;
  useEffect(() => {
    if (!isAndroid()) return;
    history.pushState({ doramawDialog: true }, "");
    const onPop = () => closeRef.current();
    window.addEventListener("popstate", onPop);
    return () => {
      window.removeEventListener("popstate", onPop);
      // Запись наша только если после модала не было перехода по маршруту.
      if (history.state?.doramawDialog) history.back();
    };
  }, []);

  return (
    <div
      className="overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        className={`modal${wide ? " wide" : ""}${className ? " " + className : ""}`}
        role="dialog"
        aria-modal="true"
        aria-label={title}
      >
        <div className="modal-head">
          <h2 className="modal-title">{title}</h2>
          <button
            className="btn icon ghost"
            onClick={onClose}
            aria-label="Закрыть"
          >
            <Icon name="close" size={16} />
          </button>
        </div>
        {children}
        {footer ? <div className="modal-actions">{footer}</div> : null}
      </div>
    </div>
  );
}

/* ---------- poster ---------- */

export function isBL(genres: Genre[] | null | undefined): boolean {
  return (genres ?? []).some(
    (g) => /^bl$/i.test(g.name) || /boys.?love/i.test(g.name),
  );
}

export function Badges({ title }: { title: Title }) {
  return (
    <div className="poster-badges">
      {title.adult ? <span className="badge adult">18+</span> : null}
      {isBL(title.genres) ? <span className="badge bl">BL</span> : null}
      {title.voteAverage > 0 ? (
        <span className="badge rating">★ {title.voteAverage.toFixed(1)}</span>
      ) : null}
    </div>
  );
}

export function Poster({
  title,
  onClick,
  progress,
}: {
  title: Title;
  onClick: () => void;
  progress?: number;
}) {
  const poster = imageUrl(title.posterPath, "w342");
  const meta: string[] = [];
  const year =
    title.firstAirDate?.slice(0, 4) || (title.year ? String(title.year) : "");
  if (year) meta.push(year);
  if (title.seasons > 0)
    meta.push(title.seasons === 1 ? "1 сезон" : `${title.seasons} сез.`);
  else if (title.kind === "movie") meta.push("Фильм");
  else if (title.episodes > 0) meta.push(`${title.episodes} сер.`);
  return (
    <button className="poster" onClick={onClick} title={title.name}>
      <div className="poster-art">
        {poster ? (
          <img src={poster} alt="" loading="lazy" />
        ) : (
          <div className="poster-fallback">{title.name.slice(0, 1)}</div>
        )}
        <Badges title={title} />
        {progress !== undefined && progress > 0 ? (
          <div className="poster-progress">
            <span style={{ width: `${Math.min(100, progress)}%` }} />
          </div>
        ) : null}
      </div>
      <div className="poster-title">{title.name}</div>
      <div className="poster-meta">{meta.join(" · ")}</div>
    </button>
  );
}

export function PosterGrid({
  items,
  onOpen,
  progressFor,
}: {
  items: Title[];
  onOpen: (title: Title) => void;
  progressFor?: (title: Title) => number | undefined;
}) {
  return (
    <div className="grid">
      {items.map((title) => (
        <Poster
          key={title.id}
          title={title}
          onClick={() => onOpen(title)}
          progress={progressFor?.(title)}
        />
      ))}
    </div>
  );
}

export function SectionRow({
  section,
  onOpen,
}: {
  section: HomeSection;
  onOpen: (t: Title) => void;
}) {
  const items = section.items ?? [];
  if (items.length === 0) return null;
  return (
    <section className="section">
      <div className="section-head">
        <h2 className="section-title">{section.title}</h2>
        {section.subtitle ? (
          <span className="section-sub">{section.subtitle}</span>
        ) : null}
      </div>
      <div className="row">
        {items.map((title) => (
          <Poster key={title.id} title={title} onClick={() => onOpen(title)} />
        ))}
      </div>
    </section>
  );
}

/* ---------- misc ---------- */

export function Stars({
  value,
  onSet,
}: {
  value: number;
  onSet?: (v: number) => void;
}) {
  return (
    <div className="stars" aria-label={`Оценка ${value} из 10`}>
      {Array.from({ length: 10 }, (_, i) => (
        <button
          key={i}
          className={`star${i < value ? " on" : ""}`}
          onClick={() => onSet?.(i + 1 === value ? 0 : i + 1)}
          disabled={!onSet}
          aria-label={`Оценка ${i + 1}`}
        >
          <Icon name="star" size={15} />
        </button>
      ))}
    </div>
  );
}

export function SkeletonGrid({ count = 12 }: { count?: number }) {
  return (
    <div className="grid">
      {Array.from({ length: count }, (_, i) => (
        <div key={i}>
          <div className="skeleton" style={{ aspectRatio: "2 / 3" }} />
          <div
            className="skeleton"
            style={{ height: 12, marginTop: 10, width: "70%" }}
          />
        </div>
      ))}
    </div>
  );
}

/* ---------- lightbox ---------- */

// Просмотр картинки в полном размере. Закрывается крестиком, кликом по
// самой картинке или Escape.
export function Lightbox({
  src,
  preview,
  alt,
  onClose,
}: {
  src: string;
  /** Маленькая версия того же изображения: показывается сразу, пока грузится полная. */
  preview?: string;
  alt?: string;
  onClose: () => void;
}) {
  const [loaded, setLoaded] = useState(false);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
    };
  }, [onClose]);

  const layered = !!preview && preview !== src;

  const body = layered ? (
    <div className="lightbox-stage" onClick={onClose}>
      <img
        className="lightbox-img lightbox-preview"
        src={preview}
        alt={alt ?? ""}
      />
      <img
        className={`lightbox-img lightbox-full${loaded ? " loaded" : ""}`}
        src={src}
        alt={alt ?? ""}
        onLoad={() => setLoaded(true)}
      />
    </div>
  ) : (
    <img className="lightbox-img" src={src} alt={alt ?? ""} onClick={onClose} />
  );

  return (
    <div className="lightbox" onClick={onClose}>
      {body}
      <button
        type="button"
        className="lightbox-close"
        onClick={onClose}
        aria-label="Закрыть"
        title="Закрыть"
      >
        <Icon name="close" size={16} />
      </button>
    </div>
  );
}

/* ---------- scroll to top ---------- */

// Кнопка «наверх» для длинных списков. Показывается, когда список прокручен
// больше чем на pages экранов, и висит по центру списка у нижнего края.
export function ScrollToTop({
  pages = 2,
  target,
}: {
  pages?: number;
  target?: () => HTMLElement | null;
}) {
  const [visible, setVisible] = useState(false);
  const [center, setCenter] = useState<number | null>(null);

  useEffect(() => {
    const pick = () =>
      target?.() ?? document.querySelector<HTMLElement>(".content");
    const el = pick();
    if (!el) return;

    const isFar = () => el.scrollTop > el.clientHeight * pages;
    const measure = () => {
      const rect = el.getBoundingClientRect();
      setCenter(rect.left + rect.width / 2);
      setVisible(isFar());
    };

    measure();
    const onScroll = () => setVisible(isFar());
    el.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", measure);
    return () => {
      el.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", measure);
    };
  }, [pages, target]);

  if (!visible) return null;

  return (
    <button
      type="button"
      className="scroll-top"
      style={center === null ? undefined : { left: center }}
      aria-label="Наверх"
      title="Наверх"
      onClick={() => {
        const el =
          target?.() ?? document.querySelector<HTMLElement>(".content");
        if (!el) {
          window.scrollTo({ top: 0, behavior: "smooth" });
          return;
        }
        el.scrollTo({ top: 0, behavior: "smooth" });
      }}
    >
      <Icon name="arrowUp" size={16} />
    </button>
  );
}
