import { useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiError, buildWsUrl } from './api';

export function useLocalStorage<T>(key: string, initial: T): [T, (value: T) => void] {
  const [value, setValue] = useState<T>(() => {
    try {
      const raw = localStorage.getItem(key);
      if (raw !== null) return JSON.parse(raw) as T;
    } catch {
      // ignore
    }
    return initial;
  });
  const set = useCallback(
    (next: T) => {
      setValue(next);
      try {
        localStorage.setItem(key, JSON.stringify(next));
      } catch {
        // ignore
      }
    },
    [key],
  );
  return [value, set];
}

export interface PollState<T> {
  data: T | undefined;
  error: Error | null;
  loading: boolean;
  refreshing: boolean;
  refresh: () => void;
  setData: React.Dispatch<React.SetStateAction<T | undefined>>;
}

export function usePoll<T>(
  fetcher: () => Promise<T>,
  intervalMs?: number | null | false,
  deps: unknown[] = [],
): PollState<T> {
  const [data, setData] = useState<T | undefined>(undefined);
  const [error, setError] = useState<Error | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const fetcherRef = useRef(fetcher);
  fetcherRef.current = fetcher;
  const triggerRef = useRef<() => void>(() => {});

  const depsKey = JSON.stringify(deps);

  useEffect(() => {
    if (intervalMs === false) {
      triggerRef.current = () => {};
      setLoading(false);
      setRefreshing(false);
      return;
    }
    let cancelled = false;
    let running = false;
    let queued = false;

    const run = async (silent: boolean) => {
      if (running) {
        queued = true;
        return;
      }
      running = true;
      if (!silent) setRefreshing(true);
      try {
        const result = await fetcherRef.current();
        if (!cancelled) {
          setData(result);
          setError(null);
        }
      } catch (err) {
        if (!cancelled) setError(err as Error);
      } finally {
        running = false;
        if (!cancelled) {
          setLoading(false);
          setRefreshing(false);
        }
        if (queued && !cancelled) {
          queued = false;
          void run(true);
        }
      }
    };

    triggerRef.current = () => {
      void run(true);
    };

    void run(false);
    const timer = intervalMs && intervalMs > 0 ? window.setInterval(() => void run(true), intervalMs) : undefined;

    return () => {
      cancelled = true;
      if (timer) window.clearInterval(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [intervalMs, depsKey]);

  const refresh = useCallback(() => {
    triggerRef.current();
  }, []);

  return { data, error, loading, refreshing, refresh, setData };
}

export type WsStatus = 'connecting' | 'open' | 'closed';

export function useWebSocket<T>(
  path: string | null,
  onData: (data: T) => void,
  enabled = true,
): WsStatus {
  const [status, setStatus] = useState<WsStatus>('closed');
  const onDataRef = useRef(onData);
  onDataRef.current = onData;
  const secretKey = typeof localStorage !== 'undefined' ? localStorage.getItem('mihomo.secret') ?? '' : '';

  useEffect(() => {
    if (!enabled || !path) {
      setStatus('closed');
      return;
    }
    let closed = false;
    let socket: WebSocket | null = null;
    let retryTimer: number | undefined;
    let attempt = 0;

    const probeAndReconnect = async () => {
      if (closed) return;
      try {
        await api.get('/version');
      } catch (err) {
        if (closed) return;
        if (err instanceof ApiError && err.status === 401) {
          setStatus('closed');
          return;
        }
      }
      if (!closed) connect();
    };

    const scheduleReconnect = () => {
      const delay = Math.min(10000, 1000 * Math.pow(2, attempt++));
      retryTimer = window.setTimeout(() => {
        void probeAndReconnect();
      }, delay);
    };

    const connect = () => {
      if (closed) return;
      setStatus('connecting');
      try {
        socket = new WebSocket(buildWsUrl(path));
      } catch {
        setStatus('closed');
        return;
      }
      socket.onopen = () => {
        attempt = 0;
        setStatus('open');
      };
      socket.onmessage = (event) => {
        try {
          const parsed = JSON.parse(String(event.data));
          onDataRef.current(parsed);
        } catch {
          // ignore malformed message
        }
      };
      socket.onerror = () => {
        // onclose handles reconnect
      };
      socket.onclose = () => {
        if (closed) return;
        setStatus('closed');
        scheduleReconnect();
      };
    };

    connect();

    return () => {
      closed = true;
      if (retryTimer) window.clearTimeout(retryTimer);
      if (socket) {
        socket.onclose = null;
        socket.onmessage = null;
        socket.close();
      }
    };
  }, [path, enabled, secretKey]);

  return status;
}

export function useNow(intervalMs = 1000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(timer);
  }, [intervalMs]);
  return now;
}
