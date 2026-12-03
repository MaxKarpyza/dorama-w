import { createContext, useContext } from "react";
import type {
  ProviderInfo,
  Settings,
} from "../bindings/doramaw/internal/models/models.js";

/** Сколько серий тайтла сейчас стоит в очереди загрузок. */
export interface TitleDownloadInfo {
  active: number;
}

export interface AppContextValue {
  settings: Settings | null;
  provider: ProviderInfo | null;
  version: string;
  bump: number;
  refresh: () => Promise<void>;
  titleDownloads: Record<string, TitleDownloadInfo>;
}

export const AppCtx = createContext<AppContextValue>({
  settings: null,
  provider: null,
  version: "",
  bump: 0,
  refresh: async () => {},
  titleDownloads: {},
});

export function useApp(): AppContextValue {
  return useContext(AppCtx);
}
