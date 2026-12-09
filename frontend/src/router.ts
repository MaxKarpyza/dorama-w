import { useEffect, useState } from "react";

export function navigate(to: string) {
  if (window.location.hash === "#" + to) return;
  window.location.hash = to;
}

export interface Route {
  path: string;
  query: URLSearchParams;
}

function readRoute(): Route {
  const raw = window.location.hash.replace(/^#/, "") || "/doramas";
  const [path, qs] = raw.split("?");
  return { path: path || "/doramas", query: new URLSearchParams(qs ?? "") };
}

export function useRoute(): Route {
  const [route, setRoute] = useState<Route>(readRoute);
  useEffect(() => {
    const onChange = () => setRoute(readRoute());
    window.addEventListener("hashchange", onChange);
    return () => window.removeEventListener("hashchange", onChange);
  }, []);
  return route;
}
