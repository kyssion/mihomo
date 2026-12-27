const SECRET_KEY = 'mihomo.secret';

let secret = typeof localStorage !== 'undefined' ? localStorage.getItem(SECRET_KEY) ?? '' : '';

interface ApiRuntime {
  apiBase: string;
  wsBase: string;
  desktop: boolean;
}

const runtime: ApiRuntime = {
  apiBase: '',
  wsBase: '',
  desktop: false,
};

export interface RuntimeConfig {
  apiBase?: string;
  wsBase?: string;
  secret?: string;
  desktop?: boolean;
}

export function configureRuntime(config: RuntimeConfig) {
  if (config.apiBase !== undefined) {
    runtime.apiBase = config.apiBase.replace(/\/$/, '');
  }
  if (config.wsBase !== undefined) {
    runtime.wsBase = config.wsBase.replace(/\/$/, '');
  }
  if (config.desktop !== undefined) {
    runtime.desktop = config.desktop;
  }
  if (config.secret !== undefined) {
    setSecret(config.secret);
  }
}

export function isDesktopRuntime(): boolean {
  return runtime.desktop;
}

export function resolveApiUrl(path: string): string {
  if (!runtime.apiBase) return path;
  return `${runtime.apiBase}${path.startsWith('/') ? path : `/${path}`}`;
}

export function getSecret(): string {
  return secret;
}

export function setSecret(value: string) {
  secret = value;
  try {
    if (value) {
      localStorage.setItem(SECRET_KEY, value);
    } else {
      localStorage.removeItem(SECRET_KEY);
    }
  } catch {
    // ignore storage errors
  }
}

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

function notifyUnauthorized() {
  window.dispatchEvent(new Event('mihomo-unauthorized'));
}

async function readErrorMessage(res: Response): Promise<string> {
  try {
    const text = await res.text();
    if (!text) return `${res.status} ${res.statusText}`;
    try {
      const json = JSON.parse(text);
      if (typeof json?.message === 'string') return json.message;
      if (typeof json?.error === 'string') return json.error;
      return text.slice(0, 300);
    } catch {
      return text.slice(0, 300);
    }
  } catch {
    return `${res.status} ${res.statusText}`;
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const method = (init.method ?? 'GET').toUpperCase();
  if (runtime.desktop && method === 'POST' && path === '/restart') {
    const desktopRestart = (window as unknown as { __mihomoDesktopRestart?: () => Promise<void> })
      .__mihomoDesktopRestart;
    if (typeof desktopRestart === 'function') {
      await desktopRestart();
      return undefined as T;
    }
  }

  const headers = new Headers(init.headers);
  if (secret) {
    headers.set('Authorization', `Bearer ${secret}`);
  }
  if (init.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  let res: Response;
  try {
    res = await fetch(resolveApiUrl(path), { ...init, headers });
  } catch (err) {
    throw new ApiError(`无法连接到内核 API: ${(err as Error).message}`, 0);
  }

  if (res.status === 401) {
    notifyUnauthorized();
    throw new ApiError('Unauthorized', 401);
  }

  if (!res.ok) {
    const message = await readErrorMessage(res);
    throw new ApiError(message || `${res.status} ${res.statusText}`, res.status);
  }

  if (res.status === 204) {
    return undefined as T;
  }

  const contentType = res.headers.get('content-type') || '';
  if (contentType.includes('application/json')) {
    const text = await res.text();
    if (!text) return undefined as T;
    return JSON.parse(text) as T;
  }
  return (await res.text()) as unknown as T;
}

function withBody(method: string) {
  return <T>(path: string, body?: unknown) =>
    request<T>(path, {
      method,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
}

export const api = {
  get: <T>(path: string) => request<T>(path),
  post: withBody('POST'),
  put: withBody('PUT'),
  patch: withBody('PATCH'),
  delete: withBody('DELETE'),
};

export async function downloadFile(path: string, fallbackName: string): Promise<string> {
  const headers = new Headers();
  if (secret) {
    headers.set('Authorization', `Bearer ${secret}`);
  }
  let res: Response;
  try {
    res = await fetch(resolveApiUrl(path), { headers });
  } catch (err) {
    throw new ApiError(`无法连接到内核 API: ${(err as Error).message}`, 0);
  }
  if (res.status === 401) {
    notifyUnauthorized();
    throw new ApiError('Unauthorized', 401);
  }
  if (!res.ok) {
    throw new ApiError((await readErrorMessage(res)) || `${res.status} ${res.statusText}`, res.status);
  }
  const blob = await res.blob();
  let filename = fallbackName;
  const disposition = res.headers.get('content-disposition') || '';
  const match = /filename="?([^";]+)"?/i.exec(disposition);
  if (match?.[1]) filename = match[1];
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  return filename;
}

export function buildWsUrl(path: string): string {
  const scheme = location.protocol === 'https:' ? 'wss:' : 'ws:';
  const base = runtime.wsBase ? `${runtime.wsBase}/` : `${scheme}//${location.host}`;
  const url = new URL(path, base);
  if (secret) {
    url.searchParams.set('token', secret);
  }
  return url.toString();
}

export function proxyPath(name: string, prefix = '/proxies'): string {
  return `${prefix}/${encodeURIComponent(name)}`;
}
