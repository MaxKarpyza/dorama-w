import { useEffect, useState } from "react";

const ROUTE_KEY = "last-route";
const DEFAULT_ROUTE = "/doramas";

function currentHash(): string {
  return window.location.hash.replace(/^#/, "");
}

function savedRoute(): string {
  try {
    return localStorage.getItem(ROUTE_KEY) ?? "";
  } catch {
    return "";
  }
}

function rememberRoute(raw: string) {
  if (!raw) return;
  try {
    localStorage.setItem(ROUTE_KEY, raw);
  } catch {
    // localStorage недоступен — просто не запоминаем
  }
}

export function navigate(to: string) {
  if (window.location.hash === "#" + to) return;
  window.location.hash = to;
}

export interface Route {
  path: string;
  query: URLSearchParams;
}

function readRoute(): Route {
  const raw = currentHash() || savedRoute() || DEFAULT_ROUTE;
  const [path, qs] = raw.split("?");
  return { path: path || DEFAULT_ROUTE, query: new URLSearchParams(qs ?? "") };
}

export function useRoute(): Route {
  const [route, setRoute] = useState<Route>(readRoute);
  useEffect(() => {
    const onChange = () => {
      rememberRoute(currentHash());
      setRoute(readRoute());
    };
    if (!currentHash()) {
      const saved = savedRoute();
      if (saved && saved !== DEFAULT_ROUTE) window.location.hash = saved;
    }
    window.addEventListener("hashchange", onChange);
    return () => window.removeEventListener("hashchange", onChange);
  }, []);
  return route;
}
