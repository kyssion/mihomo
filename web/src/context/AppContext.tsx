import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { api, ApiError } from '../lib/api';
import { useLocalStorage } from '../lib/hooks';
import type { GeneralConfig, VersionInfo } from '../types';

export type ToastTone = 'success' | 'error' | 'info';

export interface ToastItem {
  id: number;
  message: string;
  tone: ToastTone;
}

interface AppContextValue {
  version: VersionInfo | null;
  config: GeneralConfig | null;
  configLoading: boolean;
  refreshConfig: () => Promise<GeneralConfig | null>;
  patchConfig: (patch: Record<string, unknown>, successMessage?: string) => Promise<boolean>;
  unauthorized: boolean;
  theme: 'dark' | 'light';
  toggleTheme: () => void;
  toast: (message: string, tone?: ToastTone) => void;
  toasts: ToastItem[];
  dismissToast: (id: number) => void;
}

const AppContext = createContext<AppContextValue | null>(null);

export function useApp(): AppContextValue {
  const ctx = useContext(AppContext);
  if (!ctx) throw new Error('useApp must be used within AppProvider');
  return ctx;
}

export function AppProvider({ children }: { children: ReactNode }) {
  const [theme, setTheme] = useLocalStorage<'dark' | 'light'>('mihomo.theme', 'dark');
  const [version, setVersion] = useState<VersionInfo | null>(null);
  const [config, setConfig] = useState<GeneralConfig | null>(null);
  const [configLoading, setConfigLoading] = useState(true);
  const [unauthorized, setUnauthorized] = useState(false);
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const toastIdRef = useRef(1);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
  }, [theme]);

  const dismissToast = useCallback((id: number) => {
    setToasts((prev) => prev.filter((item) => item.id !== id));
  }, []);

  const toast = useCallback(
    (message: string, tone: ToastTone = 'info') => {
      const id = toastIdRef.current++;
      setToasts((prev) => [...prev.slice(-3), { id, message, tone }]);
      window.setTimeout(() => {
        setToasts((prev) => prev.filter((item) => item.id !== id));
      }, 4500);
    },
    [],
  );

  const refreshConfig = useCallback(async (): Promise<GeneralConfig | null> => {
    try {
      const cfg = await api.get<GeneralConfig>('/configs');
      setConfig(cfg);
      setUnauthorized(false);
      return cfg;
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setUnauthorized(true);
      }
      return null;
    } finally {
      setConfigLoading(false);
    }
  }, []);

  useEffect(() => {
    void refreshConfig();
    const onUnauthorized = () => setUnauthorized(true);
    window.addEventListener('mihomo-unauthorized', onUnauthorized);
    return () => window.removeEventListener('mihomo-unauthorized', onUnauthorized);
  }, [refreshConfig]);

  useEffect(() => {
    if (!config || version) return;
    api
      .get<VersionInfo>('/version')
      .then(setVersion)
      .catch(() => {});
  }, [config, version]);

  const patchConfig = useCallback(
    async (patch: Record<string, unknown>, successMessage = '已应用'): Promise<boolean> => {
      try {
        await api.patch('/configs', patch);
        await refreshConfig();
        toast(successMessage, 'success');
        return true;
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) return false;
        toast((err as Error).message || '操作失败', 'error');
        return false;
      }
    },
    [refreshConfig, toast],
  );

  const toggleTheme = useCallback(() => {
    setTheme(theme === 'dark' ? 'light' : 'dark');
  }, [setTheme, theme]);

  const value = useMemo<AppContextValue>(
    () => ({
      version,
      config,
      configLoading,
      refreshConfig,
      patchConfig,
      unauthorized,
      theme,
      toggleTheme,
      toast,
      toasts,
      dismissToast,
    }),
    [version, config, configLoading, refreshConfig, patchConfig, unauthorized, theme, toggleTheme, toast, toasts, dismissToast],
  );

  return <AppContext.Provider value={value}>{children}</AppContext.Provider>;
}
