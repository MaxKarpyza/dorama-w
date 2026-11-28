import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useState,
} from "react";
import type {
  Genre,
  HomeSection,
  Title,
} from "../bindings/doramaw/internal/models/models.js";
import { imageUrl } from "./api";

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
}: {
  title: string;
  onClose: () => void;
  children: React.ReactNode;
  wide?: boolean;
  footer?: React.ReactNode;
}) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  return (
    <div
      className="overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        className={`modal${wide ? " wide" : ""}`}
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
  if (title.firstAirDate) meta.push(title.firstAirDate.slice(0, 4));
  if (title.seasons > 0)
    meta.push(title.seasons === 1 ? "1 сезон" : `${title.seasons} сез.`);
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
