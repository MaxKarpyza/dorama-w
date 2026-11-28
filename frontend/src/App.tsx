import { useCallback, useEffect, useState } from "react";
import type {
  DownloadState,
  Job,
  ProviderInfo,
  Settings,
} from "../bindings/doramaw/internal/models/models.js";
import { Downloads, Settings as SettingsApi, errorText, on } from "./api";
import { AppCtx } from "./context";
import { Icon, Spinner, useToast } from "./components";
import { navigate, useRoute } from "./router";
import HomePage from "./pages/Home";
import CatalogPage from "./pages/Catalog";
import SearchPage from "./pages/Search";
import TitlePage from "./pages/Title";
import PersonPage from "./pages/Person";
import ListsPage from "./pages/Lists";
import LibraryPage from "./pages/Library";
import DownloadsPage from "./pages/Downloads";
import SettingsPage from "./pages/Settings";

function applyTheme(theme: string) {
  const dark = window.matchMedia("(prefers-color-scheme: dark)").matches;
  const value = theme === "system" ? (dark ? "dark" : "light") : theme;
  document.documentElement.dataset.theme = value;
}

const NAV = [
  { path: "/home", label: "Главная", icon: "home" as const },
  { path: "/catalog", label: "Каталог", icon: "compass" as const },
  { path: "/search", label: "Поиск", icon: "search" as const },
  { path: "/lists", label: "Мои списки", icon: "bookmark" as const },
  { path: "/library", label: "Библиотека", icon: "library" as const },
  { path: "/downloads", label: "Загрузки", icon: "download" as const },
  { path: "/settings", label: "Настройки", icon: "settings" as const },
];

const ACTIVE = new Set(["queued", "probing", "downloading", "muxing"]);

export default function App() {
  const route = useRoute();
  const toast = useToast();
  const [settings, setSettings] = useState<Settings | null>(null);
  const [provider, setProvider] = useState<ProviderInfo | null>(null);
  const [version, setVersion] = useState("");
  const [bump, setBump] = useState(0);
  const [activeJobs, setActiveJobs] = useState(0);
  const [failed, setFailed] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    const [nextSettings, nextProvider] = await Promise.all([
      SettingsApi.Get(),
      SettingsApi.Provider(),
    ]);
    setSettings(nextSettings);
    setProvider(nextProvider);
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
    const statuses = new Map<string, string>();
    const recompute = () =>
      setActiveJobs([...statuses.values()].filter((s) => ACTIVE.has(s)).length);
    Downloads.Jobs()
      .then((jobs) => {
        (jobs ?? []).forEach((j: Job) => statuses.set(j.id, j.status));
        recompute();
      })
      .catch(() => {});
    const off = on<DownloadState>("download:state", (state) => {
      statuses.set(state.id, state.status);
      recompute();
    });
    return off;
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
      <div className="center-loader" style={{ height: "100vh" }}>
        <div
          style={{
            display: "flex",
            flexDirection: "column",
            alignItems: "center",
            gap: 14,
          }}
        >
          <Spinner big />
          <div className="subtle">Загрузка DoramaW…</div>
        </div>
      </div>
    );
  }

  return (
    <AppCtx.Provider value={{ settings, provider, version, bump, refresh }}>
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
                  onClick={() => navigate(item.path)}
                >
                  <Icon name={item.icon} />
                  <span>{item.label}</span>
                  {item.path === "/downloads" && activeJobs > 0 ? (
                    <span className="nav-badge">{activeJobs}</span>
                  ) : null}
                </button>
              );
            })}
          </nav>
          <div className="sidebar-foot">
            <span className="provider-pill">
              <span className="provider-dot" />
              {provider?.name ?? "—"}
            </span>
            {provider?.hasToken ? null : (
              <span>Демо-режим: добавьте токен TMDB</span>
            )}
            <span>v{version || "0.1.0"}</span>
          </div>
        </aside>
        <main className="content">
          <Routes path={route.path} query={route.query} toast={toast} />
        </main>
      </div>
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
  if (titleMatch) return <TitlePage id={decodeURIComponent(titleMatch[1])} />;
  const personMatch = /^\/person\/(.+)$/.exec(path);
  if (personMatch)
    return <PersonPage id={decodeURIComponent(personMatch[1])} />;
  switch (path) {
    case "/catalog":
      return <CatalogPage />;
    case "/search":
      return <SearchPage initialQuery={query.get("q") ?? ""} />;
    case "/lists":
      return <ListsPage />;
    case "/library":
      return <LibraryPage toast={toast} />;
    case "/downloads":
      return <DownloadsPage toast={toast} />;
    case "/settings":
      return <SettingsPage />;
    default:
      return <HomePage />;
  }
}
