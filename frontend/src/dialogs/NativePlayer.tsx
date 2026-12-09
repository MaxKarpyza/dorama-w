import { useCallback, useEffect, useRef, useState } from "react";
import type { NativePlayerState } from "../../bindings/doramaw/internal/models/models.js";
import { Player, errorText, formatDuration } from "../api";
import { Icon } from "../components";
import { isAndroid } from "../platform";
import { setDesktopPlayerHost, type NativePlaylist } from "../player";

const RATES = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];

const EMPTY: NativePlayerState = {
  open: false,
  index: 0,
  title: "",
  positionMs: 0,
  durationMs: 0,
  paused: true,
  ended: false,
  rate: 1,
  volume: 100,
  subtitle: "",
  audio: "",
  subtitles: [],
  audios: [],
};

/**
 * Встроенный LibVLC на десктопе: нативное окно с видео лежит поверх WebView
 * внутри области `.np-stage`, контролы рисует React. На Android плеер
 * открывается отдельным Activity, поэтому компонент ничего не делает.
 */
export default function NativePlayer() {
  const [session, setSession] = useState<NativePlaylist | null>(null);
  const [state, setState] = useState<NativePlayerState>(EMPTY);
  const [error, setError] = useState("");
  const [fullscreen, setFullscreen] = useState(false);
  const [seek, setSeek] = useState<number | null>(null);
  const [volume, setVolume] = useState<number | null>(null);

  const stageRef = useRef<HTMLDivElement | null>(null);
  const seekTimer = useRef<number | null>(null);
  const openedRef = useRef(false);
  const volumeRef = useRef<number | null>(null);
  const sessionRef = useRef<NativePlaylist | null>(null);
  sessionRef.current = session;

  const syncRect = useCallback(() => {
    const el = stageRef.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) return;
    Player.SetNativeRect(
      Math.round(r.left),
      Math.round(r.top),
      Math.round(r.width),
      Math.round(r.height),
    ).catch(() => {});
  }, []);

  const close = useCallback(() => {
    setSession(null);
    setState(EMPTY);
    setError("");
    setSeek(null);
    setFullscreen(false);
    openedRef.current = false;
    Player.CloseNative().catch(() => {});
  }, []);

  // Хост для playNative: открывает плейлист и показывает оверлей.
  useEffect(() => {
    if (isAndroid()) return;
    setDesktopPlayerHost((playlist) => {
      setError("");
      setSeek(null);
      setState(EMPTY);
      openedRef.current = false;
      setSession(playlist);
      Player.OpenNative(JSON.stringify(playlist)).catch((err) => {
        setError(errorText(err));
      });
    });
    return () => setDesktopPlayerHost(null);
  }, []);

  // Позиция нативного окна: после открытия и при любом изменении раскладки.
  useEffect(() => {
    if (!session) return;
    const raf = requestAnimationFrame(syncRect);
    const el = stageRef.current;
    const ro = new ResizeObserver(syncRect);
    if (el) ro.observe(el);
    window.addEventListener("resize", syncRect);
    document.body.style.overflow = "hidden";
    return () => {
      cancelAnimationFrame(raf);
      ro.disconnect();
      window.removeEventListener("resize", syncRect);
      document.body.style.overflow = "";
    };
  }, [session, syncRect]);

  // Опрос состояния плеера.
  useEffect(() => {
    if (!session) return;
    let alive = true;
    const tick = () => {
      Player.NativeState()
        .then((next) => {
          if (!alive) return;
          setState(next);
          // Громкость уже применилась: локальное значение больше не нужно.
          if (volumeRef.current !== null && next.volume === volumeRef.current) {
            volumeRef.current = null;
            setVolume(null);
          }
          if (next.open) openedRef.current = true;
          // Плеер закрылся сам (конец очереди или ошибка).
          else if (openedRef.current) setSession(null);
        })
        .catch(() => {});
    };
    tick();
    const id = window.setInterval(tick, 500);
    return () => {
      alive = false;
      window.clearInterval(id);
    };
  }, [session]);

  const command = useCallback((action: string, value = 0) => {
    Player.NativeCommand(action, value).catch(() => {});
  }, []);

  // Слайдер громкости отзывается сразу, не дожидаясь опроса состояния.
  const changeVolume = useCallback(
    (value: number) => {
      volumeRef.current = value;
      setVolume(value);
      command("volume", value);
    },
    [command],
  );

  const toggle = useCallback(() => {
    if (!sessionRef.current) return;
    command("toggle");
  }, [command]);

  const toggleFullscreen = useCallback(() => {
    const next = !fullscreen;
    setFullscreen(next);
    Player.SetNativeFullscreen(next).catch(() => {});
    window.setTimeout(syncRect, 250);
  }, [fullscreen, syncRect]);

  const go = useCallback(
    (delta: number) => {
      const s = sessionRef.current;
      if (!s) return;
      const index = state.index + delta;
      if (index < 0 || index >= s.items.length) return;
      command(delta > 0 ? "next" : "prev");
    },
    [command, state.index],
  );

  // Клавиши: пробел, стрелки, F, Esc.
  useEffect(() => {
    if (!session) return;
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === "INPUT" || tag === "SELECT" || tag === "TEXTAREA") return;
      switch (e.key) {
        case " ":
        case "k":
          e.preventDefault();
          toggle();
          break;
        case "ArrowLeft":
          e.preventDefault();
          command("seek", Math.max(0, state.positionMs / 1000 - 10));
          break;
        case "ArrowRight":
          e.preventDefault();
          command("seek", state.positionMs / 1000 + 10);
          break;
        case "ArrowUp":
          e.preventDefault();
          command("volume", Math.min(100, state.volume + 5));
          break;
        case "ArrowDown":
          e.preventDefault();
          command("volume", Math.max(0, state.volume - 5));
          break;
        case "f":
          toggleFullscreen();
          break;
        case "Escape":
          if (fullscreen) toggleFullscreen();
          else close();
          break;
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [session, state, command, close, toggle, toggleFullscreen, fullscreen]);

  if (isAndroid() || !session) return null;

  const item = session.items[Math.min(state.index, session.items.length - 1)];
  const position = seek ?? state.positionMs;
  const duration = state.durationMs;
  const subtitle = state.subtitle || "выкл";
  const audio = state.audio || "—";
  const rate = RATES.includes(state.rate) ? state.rate : 1;
  const volumeValue = volume ?? state.volume;

  const commitSeek = (value: number) => {
    if (seekTimer.current !== null) window.clearTimeout(seekTimer.current);
    seekTimer.current = window.setTimeout(() => {
      command("seek", value / 1000);
      setSeek(null);
    }, 180);
  };

  return (
    <div
      className={`np-backdrop${fullscreen ? " np-full" : ""}`}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) close();
      }}
    >
      <div className="np">
        <div className="np-head">
          <div className="np-titles">
            <div className="np-title">{item?.title || "Просмотр"}</div>
            <div className="np-sub">
              {item && item.season > 0
                ? `Сезон ${item.season} · Серия ${item.episode}`
                : "Серия"}{" "}
              · {state.index + 1} из {session.items.length}
            </div>
          </div>
          <button
            className="np-icon"
            title={fullscreen ? "Выйти из полного экрана" : "На весь экран"}
            onClick={toggleFullscreen}
          >
            <Icon name={fullscreen ? "collapse" : "expand"} size={18} />
          </button>
          <button className="np-icon" title="Закрыть плеер" onClick={close}>
            <Icon name="close" size={20} />
          </button>
        </div>

        <div
          className="np-stage"
          ref={stageRef}
          onClick={toggle}
          onDoubleClick={toggleFullscreen}
        >
          {error ? <div className="np-error">{error}</div> : null}
        </div>

        <div className="np-bar">
          <div className="np-progress">
            <input
              type="range"
              min={0}
              max={Math.max(1, duration)}
              step={100}
              value={Math.min(position, Math.max(1, duration))}
              disabled={!duration}
              onChange={(e) => {
                const value = Number(e.target.value);
                setSeek(value);
                commitSeek(value);
              }}
            />
            <div className="np-time">
              <span>{formatDuration(position) || "0:00"}</span>
              <span>{formatDuration(duration) || "—"}</span>
            </div>
          </div>

          <div className="np-controls">
            <button
              className="np-btn"
              title="Предыдущая серия"
              disabled={state.index <= 0}
              onClick={() => go(-1)}
            >
              <Icon name="chevronLeft" size={20} />
            </button>
            <button
              className="np-btn primary"
              title="Пауза / играть"
              onClick={toggle}
            >
              <Icon
                name={state.paused || state.ended ? "play" : "pause"}
                size={24}
              />
            </button>
            <button
              className="np-btn"
              title="Следующая серия"
              disabled={state.index >= session.items.length - 1}
              onClick={() => go(1)}
            >
              <Icon name="chevronRight" size={20} />
            </button>

            <div className="np-volume">
              <Icon name="voice" size={16} />
              <input
                type="range"
                min={0}
                max={100}
                step={1}
                value={volumeValue}
                onChange={(e) => changeVolume(Number(e.target.value))}
                title={`Громкость ${volumeValue}%`}
              />
            </div>

            <select
              className="np-select"
              value={rate}
              onChange={(e) => command("rate", Number(e.target.value))}
              title="Скорость"
            >
              {RATES.map((r) => (
                <option key={r} value={r}>
                  {r}×
                </option>
              ))}
            </select>

            <button
              className="np-btn wide"
              title="Переключить дорожку субтитров"
              disabled={!state.subtitles || state.subtitles.length === 0}
              onClick={() => command("subtitle_next")}
            >
              Субтитры: {subtitle}
            </button>
            <button
              className="np-btn wide"
              title="Переключить аудиодорожку"
              disabled={!state.audios || state.audios.length === 0}
              onClick={() => command("audio_next")}
            >
              Аудио: {audio}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
