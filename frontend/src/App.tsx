import { useCallback, useEffect, useState } from "react";
import type { ComponentProps } from "react";
import type {
  DownloadState,
  Job,
  ProviderInfo,
  Settings,
} from "../bindings/doramaw/internal/models/models.js";
import { Downloads, Settings as SettingsApi, errorText, on } from "./api";
import { AppCtx, type TitleDownloadInfo } from "./context";
import { BrandGlyph, Icon, useToast } from "./components";
import { useMediaQuery } from "./hooks";
import { applyTheme } from "./platform";
import { navigate, useRoute } from "./router";
import CatalogPage from "./pages/Catalog";
import TitlePage from "./pages/Title";
import PersonPage from "./pages/Person";
import LibraryPage from "./pages/Library";
import DownloadsPage from "./pages/Downloads";
import SettingsPage from "./pages/Settings";
import FolderPicker from "./dialogs/FolderPicker";
import NativePlayer from "./dialogs/NativePlayer";

interface NavItem {
  path: string;
  label: string;
  /** Короткая подпись для нижней навигации на узком экране. */
  short?: string;
  icon: ComponentProps<typeof Icon>["name"];
  hint: string;
}

const NAV: NavItem[] = [
  {
    path: "/doramas",
    label: "Дорамы",
    icon: "compass",
    hint: "Дорамы Азии: 11 стран, все жанры и теги (включая BL). Без региональных фильтров.",
  },
  {
    path: "/series",
    label: "Сериалы",
    short: "Сериалы",
    icon: "film",
    hint: "Сериалы serialy-novinki.vip: каталог, поиск, страны и жанры.",
  },
  {
    path: "/library",
    label: "Библиотека",
    icon: "library",
    hint: "Карточки скачанных тайтлов и папок. Скачанные серии попадают сюда автоматически.",
  },
  {
    path: "/downloads",
    label: "Загрузки",
    icon: "download",
    hint: "Очередь загрузок и папка, в которую сохраняются файлы.",
  },
  {
    path: "/settings",
    label: "Настройки",
    icon: "settings",
    hint: "Каталог, загрузки, библиотека и плеер.",
  },
];

const ACTIVE = new Set(["queued", "probing", "downloading", "muxing"]);

export default function App() {
  const route = useRoute();
  const toast = useToast();
  const narrow = useMediaQuery("(max-width: 900px)");
  const [settings, setSettings] = useState<Settings | null>(null);
  const [provider, setProvider] = useState<ProviderInfo | null>(null);
  const [providers, setProviders] = useState<ProviderInfo[]>([]);
  const [version, setVersion] = useState("");
  const [bump, setBump] = useState(0);
  const [activeJobs, setActiveJobs] = useState(0);
  const [failed, setFailed] = useState<string | null>(null);
  const [titleDownloads, setTitleDownloads] = useState<
    Record<string, TitleDownloadInfo>
  >({});

  const refresh = useCallback(async () => {
    const [nextSettings, nextProvider, nextProviders] = await Promise.all([
      SettingsApi.Get(),
      SettingsApi.Provider(),
      SettingsApi.Providers(),
    ]);
    setSettings(nextSettings);
    setProvider(nextProvider);
    setProviders(nextProviders ?? []);
    setBump((n) => n + 1);
  }, []);

  useEffect(() => {
    refresh()
      .then(() => setFailed(null))
      .catch((err) => setFailed(errorText(err)));
    SettingsApi.Version()
      .then(setVersion)
      .catch(() => {});
  }, [refresh]);

  useEffect(() => {
    if (settings) applyTheme(settings.theme);
  }, [settings?.theme]);

  useEffect(() => {
    // По тайтлу считаем, сколько его серий сейчас стоит в очереди.
    const jobs = new Map<string, { titleId: string; status: string }>();
    const recompute = () => {
      let active = 0;
      const byTitle = new Map<string, { active: number }>();
      for (const j of jobs.values()) {
        if (!ACTIVE.has(j.status)) continue;
        active += 1;
        if (!j.titleId) continue;
        const info = byTitle.get(j.titleId) ?? { active: 0 };
        info.active += 1;
        byTitle.set(j.titleId, info);
      }
      setActiveJobs(active);
      setTitleDownloads(Object.fromEntries(byTitle));
    };
    Downloads.Jobs()
      .then((list) => {
        (list ?? []).forEach((j: Job) =>
          jobs.set(j.id, { titleId: j.titleId, status: j.status }),
        );
        recompute();
      })
      .catch(() => {});
    const offState = on<DownloadState>("download:state", (state) => {
      const cur = jobs.get(state.id);
      if (cur) {
        cur.status = state.status;
        jobs.set(state.id, cur);
        recompute();
        return;
      }
      // Новая задача: список подтягиваем, чтобы узнать её тайтл.
      Downloads.Jobs()
        .then((list) => {
          (list ?? []).forEach((j: Job) =>
            jobs.set(j.id, { titleId: j.titleId, status: j.status }),
          );
          recompute();
        })
        .catch(() => {});
    });
    return () => {
      offState();
    };
  }, []);

  if (failed) {
    return (
      <div className="page">
        <h1 className="page-title">DoramaW</h1>
        <div className="error-box" style={{ marginTop: 16 }}>
          Не удалось запустить приложение: {failed}
        </div>
        <button
          className="btn primary"
          style={{ marginTop: 16 }}
          onClick={() => location.reload()}
        >
          Повторить
        </button>
      </div>
    );
  }

  if (!settings) {
    return (
      <div className="app-loader">
        <div className="splash">
          <BrandGlyph className="splash-glyph" />
          <div className="splash-title">DoramaW</div>
          <div className="splash-sub">каталог дорам</div>
          <div className="splash-bar" />
        </div>
      </div>
    );
  }

  const activeProvider =
    route.path === "/series" || route.path.startsWith("/series/")
      ? "serialy"
      : "adrama";
  const providerHosts = providers
    .map((p) => p.apiHost)
    .filter((h): h is string => !!h);

  return (
    <AppCtx.Provider
      value={{ settings, provider, version, bump, refresh, titleDownloads }}
    >
      <div className="shell">
        <aside className="sidebar">
          <div className="brand">
            <div className="brand-mark">D</div>
            <div>
              <div className="brand-name">DoramaW</div>
              <span className="brand-sub">каталог дорам</span>
            </div>
          </div>
          <nav className="nav">
            {NAV.map((item) => {
              const active =
                route.path === item.path ||
                route.path.startsWith(item.path + "/");
              return (
                <button
                  key={item.path}
                  className={`nav-item${active ? " active" : ""}`}
                  title={item.hint}
                  onClick={() => navigate(item.path)}
                >
                  <Icon name={item.icon} />
                  <span className="nav-label">
                    {(narrow && item.short) || item.label}
                  </span>
                  {item.path === "/downloads" && activeJobs > 0 ? (
                    <span className="nav-badge">{activeJobs}</span>
                  ) : null}
                </button>
              );
            })}
          </nav>
          <div className="sidebar-foot">
            <div className="provider-list">
              {providers.length > 0 ? (
                providers.map((p) => (
                  <span
                    key={p.id}
                    className={`provider-pill${activeProvider === p.id ? " on" : ""}`}
                    title={
                      p.notice ||
                      (p.apiHost ? `Сервер каталога: ${p.apiHost}` : "")
                    }
                  >
                    <span className="provider-dot" />
                    {p.name}
                  </span>
                ))
              ) : (
                <span
                  className="provider-pill"
                  title="Сервер каталога ещё не найден"
                >
                  <span className="provider-dot" />—
                </span>
              )}
            </div>
            {providerHosts.length > 0 ? (
              <span className="provider-host" title={providerHosts.join(" · ")}>
                {providerHosts.join(" · ")}
              </span>
            ) : null}
            <span>v{version || "0.2.0"}</span>
          </div>
        </aside>
        <main className="content">
          <Routes path={route.path} query={route.query} toast={toast} />
        </main>
      </div>
      <FolderPicker />
      <NativePlayer />
    </AppCtx.Provider>
  );
}

function Routes({
  path,
  query,
  toast,
}: {
  path: string;
  query: URLSearchParams;
  toast: (text: string, kind?: "info" | "ok" | "error") => void;
}) {
  const titleMatch = /^\/title\/(.+)$/.exec(path);
  // key заставляет пересоздавать карточку при переходе на другой тайтл:
  // так список серий и выбранный сезон не остаются от прошлой дорамы.
  if (titleMatch)
    return (
      <TitlePage key={titleMatch[1]} id={decodeURIComponent(titleMatch[1])} />
    );
  const personMatch = /^\/person\/(.+)$/.exec(path);
  if (personMatch)
    return <PersonPage id={decodeURIComponent(personMatch[1])} />;
  switch (path) {
    case "/doramas":
      return <CatalogPage key="adrama" />;
    case "/catalog":
      return <CatalogPage key="adrama" />;
    case "/library":
      return <LibraryPage toast={toast} />;
    case "/downloads":
      return <DownloadsPage toast={toast} />;
    case "/settings":
      return <SettingsPage />;
    case "/series":
      return <CatalogPage key="serialy" provider="serialy" />;
    default:
      return <CatalogPage key="adrama" />;
  }
}
