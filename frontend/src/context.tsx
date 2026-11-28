import { createContext, useContext } from "react";
import type {
  ProviderInfo,
  Settings,
} from "../bindings/doramaw/internal/models/models.js";

export interface AppContextValue {
  settings: Settings | null;
  provider: ProviderInfo | null;
  version: string;
  bump: number;
  refresh: () => Promise<void>;
}

export const AppCtx = createContext<AppContextValue>({
  settings: null,
  provider: null,
  version: "",
  bump: 0,
  refresh: async () => {},
});

export function useApp(): AppContextValue {
  return useContext(AppCtx);
}
