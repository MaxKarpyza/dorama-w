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
  Title,
} from "../bindings/doramaw/internal/models/models.js";
import { imageUrl } from "./api";
import { isAndroid } from "./platform";

type IconName =
  | "home"
  | "compass"
  | "search"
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
  | "chevronDown"
  | "chevronRight"
  | "chevronLeft"
  | "arrowUp"
  | "external"
  | "refresh"
  | "plus"
  | "info"
  | "clock"
  | "film"
  | "voice"
  | "user"
  | "list"
  | "more"
  | "scissors"
  | "expand"
  | "collapse";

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
  chevronDown: <path d="m6 9.5 6 6 6-6" />,
  chevronRight: <path d="m9.5 6 6 6-6 6" />,
  chevronLeft: <path d="m14.5 6-6 6 6 6" />,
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
  voice: (
    <>
      <rect x="9" y="3" width="6" height="11" rx="3" />
      <path d="M5.5 11a6.5 6.5 0 0 0 13 0" />
      <path d="M12 17.5V21" />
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
  expand: (
    <>
      <path d="M9 4H4v5" />
      <path d="M15 4h5v5" />
      <path d="M9 20H4v-5" />
      <path d="M15 20h5v-5" />
    </>
  ),
  collapse: (
    <>
      <path d="M4 9h5V4" />
      <path d="M20 9h-5V4" />
      <path d="M4 15h5v5" />
      <path d="M20 15h-5v5" />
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

export function Badges({ title, dubbed }: { title: Title; dubbed?: number }) {
  return (
    <>
      <div className="poster-badges">
        {title.adult ? <span className="badge adult">18+</span> : null}
        {isBL(title.genres) ? <span className="badge bl">BL</span> : null}
        {title.voteAverage > 0 ? (
          <span className="badge rating">★ {title.voteAverage.toFixed(1)}</span>
        ) : null}
      </div>
      {dubbed && dubbed > 0 ? (
        <div className="poster-badges poster-badges-right">
          <span className="badge voice" title={`Серий с озвучкой: ${dubbed}`}>
            <Icon name="voice" size={12} />
            {dubbed}
          </span>
        </div>
      ) : null}
    </>
  );
}

export function Poster({
  title,
  onClick,
  progress,
  dubbed,
}: {
  title: Title;
  onClick: () => void;
  progress?: number;
  dubbed?: number;
}) {
  const poster = imageUrl(title.posterPath, "w342");
  const meta: string[] = [];
  const year =
    title.firstAirDate?.slice(0, 4) || (title.year ? String(title.year) : "");
  if (year) meta.push(year);
  if (title.seasons > 0)
    meta.push(title.seasons === 1 ? "1 сезон" : `${title.seasons} сез.`);
  else if (title.kind === "movie") meta.push("Фильм");
  if (title.kind !== "movie" && title.episodes > 0) {
    const aired = Math.min(title.airedEpisodes ?? 0, title.episodes);
    meta.push(
      aired > 0
        ? `вышло ${aired} из ${title.episodes} сер.`
        : `${title.episodes} сер.`,
    );
  }
  return (
    <button className="poster" onClick={onClick} title={title.name}>
      <div className="poster-art">
        {poster ? (
          <img src={poster} alt="" loading="lazy" />
        ) : (
          <div className="poster-fallback">{title.name.slice(0, 1)}</div>
        )}
        <Badges title={title} dubbed={dubbed} />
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

/* ---------- misc ---------- */

// Одна skeleton-карточка сетки: пропорции как у .poster (арт 2/3 + две строки
// под ней), чтобы заглушки не отличались от реальных карточек по высоте.
export function SkeletonCard() {
  return (
    <>
      <div className="skeleton" style={{ aspectRatio: "2 / 3" }} />
      <div
        className="skeleton"
        style={{ height: 12, marginTop: 10, width: "70%" }}
      />
    </>
  );
}

// Сколько колонок сейчас у .grid: на мобильных (≤900px) сетка фиксирована в 2
// колонки, на десктопе — auto-fill minmax(158px, 1fr) с gap 16px.
export function gridColumns(width: number): number {
  if (width <= 900) return 2;
  return Math.max(2, Math.floor((width + 16) / (158 + 16)));
}

// Число skeleton-карточек, заполняющих видимую область: колонки считаем от
// ширины .content, строки — от его же высоты минус отступ сверху. Без этого
// фиксированные 12 заглушек на широком экране оставляли пустое место под
// сеткой при первоначальной загрузке.
export function useGridFillCount(topOffset = 200): number {
  const [count, setCount] = useState(12);
  useEffect(() => {
    const update = () => {
      const content = document.querySelector<HTMLElement>(".content");
      const w = content?.clientWidth ?? window.innerWidth;
      const cols = gridColumns(w);
      const viewH = content?.clientHeight ?? window.innerHeight;
      const colW = w / cols;
      // Высота карточки: арт 2/3 + название/метаданные (~70px) + gap строки.
      const cardH = colW * 1.5 + 70 + 20;
      const rows = Math.max(2, Math.ceil((viewH - topOffset) / cardH));
      setCount(cols * rows);
    };
    update();
    window.addEventListener("resize", update);
    const t = setTimeout(update, 300);
    return () => {
      window.removeEventListener("resize", update);
      clearTimeout(t);
    };
  }, [topOffset]);
  return count;
}

export function SkeletonGrid() {
  const count = useGridFillCount();
  return (
    <div className="grid">
      {Array.from({ length: count }, (_, i) => (
        <SkeletonCard key={i} />
      ))}
    </div>
  );
}

/* ---------- lightbox ---------- */

// Просмотр картинки в полном размере. Закрывается крестиком, кликом по
// самой картинке или Escape. Для набора картинок умеет листать: стрелками
// (кнопки по бокам и клавиши ←/→) и колесом мыши (прокрутка вниз — следующий
// кадр, вверх — предыдущий).
export function Lightbox({
  src,
  preview,
  alt,
  index,
  total,
  onPrev,
  onNext,
  onClose,
}: {
  src: string;
  /** Маленькая версия того же изображения: показывается сразу, пока грузится полная. */
  preview?: string;
  alt?: string;
  /** Номер текущей картинки (с 1) и их общее число — для счётчика. */
  index?: number;
  total?: number;
  onPrev?: () => void;
  onNext?: () => void;
  onClose: () => void;
}) {
  const [loaded, setLoaded] = useState(false);
  const prevSrc = useRef(src);
  const rootRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    // Новая картинка в том же лайтбоксе — снова показываем превью. На первом
    // монтировании состояние не трогаем: кэшированная картинка могла уже
    // отметиться загруженной в ref-колбэке.
    if (prevSrc.current !== src) {
      prevSrc.current = src;
      setLoaded(false);
    }
  }, [src]);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
      else if (e.key === "ArrowLeft" && onPrev) onPrev();
      else if (e.key === "ArrowRight" && onNext) onNext();
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
    };
  }, [onClose, onPrev, onNext]);
  // Листание колесом мыши. Работает нативным слушателем в non-passive режиме:
  // React по умолчанию ставит wheel в passive, и preventDefault в нём не
  // срабатывает. События колеса приходят сериями, поэтому движение накапливаем
  // и переключаем кадр только после порога — одно движение колёсика = один
  // кадр, а не пролив через весь набор. Ctrl + прокрутка на тачпаде — это
  // зум, кадры по нему не листаем. Обработчики читаются через ref, чтобы
  // слушатель не пересоздавался на каждый рендер.
  const prevHandler = useRef(onPrev);
  const nextHandler = useRef(onNext);
  prevHandler.current = onPrev;
  nextHandler.current = onNext;
  useEffect(() => {
    const el = rootRef.current;
    if (!el) return;
    let acc = 0;
    let lastDir = 0;
    const onWheel = (e: WheelEvent) => {
      if (e.ctrlKey) return;
      const prev = prevHandler.current;
      const next = nextHandler.current;
      if (!prev && !next) return;
      e.preventDefault();
      // deltaY приходит в разных единицах (пиксели, строки, страницы) —
      // приводим к пикслям, чтобы порог был одинаковым во всех браузерах.
      const d =
        e.deltaMode === 1
          ? e.deltaY * 33
          : e.deltaMode === 2
            ? e.deltaY * window.innerHeight
            : e.deltaY;
      if (!d) return;
      const dir = d > 0 ? 1 : -1;
      if (dir !== lastDir) acc = 0;
      lastDir = dir;
      acc += d;
      if (Math.abs(acc) >= 50) {
        acc = 0;
        if (dir > 0) next?.();
        else prev?.();
      }
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, []);

  const layered = !!preview && preview !== src;
  const navigate = (fn: () => void) => (e: React.MouseEvent) => {
    e.stopPropagation();
    fn();
  };

  const body = layered ? (
    <div
      className={`lightbox-stage${loaded ? " loaded" : ""}`}
      onClick={onClose}
    >
      <img
        className="lightbox-img lightbox-preview"
        src={preview}
        alt={alt ?? ""}
      />
      <img
        className={`lightbox-img lightbox-full${loaded ? " loaded" : ""}`}
        src={src}
        alt={alt ?? ""}
        ref={(el) => {
          // Картинка из кэша может догрузиться раньше, чем повесится onLoad.
          if (el?.complete && el.naturalWidth > 0) setLoaded(true);
        }}
        onLoad={() => setLoaded(true)}
      />
    </div>
  ) : (
    <img className="lightbox-img" src={src} alt={alt ?? ""} onClick={onClose} />
  );

  return (
    <div ref={rootRef} className="lightbox" onClick={onClose}>
      {body}
      {onPrev ? (
        <button
          type="button"
          className="lightbox-nav prev"
          onClick={navigate(onPrev)}
          aria-label="Предыдущий кадр"
          title="Предыдущий кадр (← или колесо вверх)"
        >
          <span style={{ display: "inline-flex", transform: "scaleX(-1)" }}>
            <Icon name="chevronRight" size={18} />
          </span>
        </button>
      ) : null}
      {onNext ? (
        <button
          type="button"
          className="lightbox-nav next"
          onClick={navigate(onNext)}
          aria-label="Следующий кадр"
          title="Следующий кадр (→ или колесо вниз)"
        >
          <Icon name="chevronRight" size={18} />
        </button>
      ) : null}
      {index && total && total > 1 ? (
        <div className="lightbox-counter">
          {index} / {total}
        </div>
      ) : null}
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
