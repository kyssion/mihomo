export function formatBytes(bytes: number | null | undefined, decimals = 2): string {
  if (bytes === null || bytes === undefined || Number.isNaN(bytes)) return '0 B';
  if (bytes === 0) return '0 B';
  const negative = bytes < 0;
  const value = Math.abs(bytes);
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  const num = value / Math.pow(1024, index);
  const precision = index === 0 ? 0 : decimals;
  return `${negative ? '-' : ''}${num.toFixed(precision)} ${units[index]}`;
}

export function formatRate(bytesPerSecond: number | null | undefined): string {
  return `${formatBytes(bytesPerSecond ?? 0, 1)}/s`;
}

export function maskURL(raw: string | undefined): string {
  if (!raw) return '';
  try {
    const url = new URL(raw);
    if (url.search) url.search = '?***';
    if (url.username || url.password) {
      url.username = '';
      url.password = '';
    }
    return url.toString();
  } catch {
    return '<无效 URL>';
  }
}

export function formatUnixTimestamp(seconds: number | null | undefined): string {
  if (!seconds || !Number.isFinite(seconds) || seconds <= 0) return '-';
  const date = new Date(seconds * 1000);
  if (Number.isNaN(date.getTime())) return '-';
  return formatDateTime(date.toISOString());
}

export function formatDurationFrom(startIso: string | undefined, now = Date.now()): string {
  if (!startIso) return '-';
  const start = new Date(startIso).getTime();
  if (Number.isNaN(start)) return '-';
  const total = Math.max(0, Math.floor((now - start) / 1000));
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  if (days > 0) return `${days}天 ${hours}时`;
  if (hours > 0) return `${hours}时 ${minutes}分`;
  if (minutes > 0) return `${minutes}分 ${seconds}秒`;
  return `${seconds}秒`;
}

export function hasRealTime(iso: string | undefined | null): boolean {
  if (!iso) return false;
  const date = new Date(iso);
  return !Number.isNaN(date.getTime()) && date.getUTCFullYear() > 1;
}

export function formatDateTime(iso: string | undefined | null): string {
  if (!hasRealTime(iso)) return '-';
  const date = new Date(iso as string);
  return date.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

export function formatTime(date: Date = new Date()): string {
  return date.toLocaleTimeString('zh-CN', { hour12: false });
}

export function formatRelative(iso: string | undefined | null): string {
  if (!hasRealTime(iso)) return '-';
  const time = new Date(iso as string).getTime();
  const diff = Math.max(0, Date.now() - time);
  const seconds = Math.floor(diff / 1000);
  if (seconds < 60) return `${seconds} 秒前`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} 分钟前`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} 小时前`;
  const days = Math.floor(hours / 24);
  return `${days} 天前`;
}

export function lastDelay(proxy: { history?: Array<{ time: string; delay: number }> } | undefined): number | null {
  if (!proxy?.history?.length) return null;
  return proxy.history[proxy.history.length - 1].delay;
}

export function delayLevel(delay: number | null | undefined): 'none' | 'good' | 'medium' | 'bad' {
  if (delay === null || delay === undefined) return 'none';
  if (delay <= 0) return 'bad';
  if (delay < 150) return 'good';
  if (delay < 500) return 'medium';
  return 'bad';
}

export function formatDelay(delay: number | null | undefined): string {
  if (delay === null || delay === undefined) return '--';
  if (delay <= 0) return '超时';
  return `${delay} ms`;
}

export function joinList(values: string[] | null | undefined): string {
  return values?.join(' → ') || '';
}

export function splitLines(value: string): string[] {
  return value
    .split(/[\n,]/)
    .map((item) => item.trim())
    .filter(Boolean);
}

export function classNames(...values: Array<string | false | null | undefined>): string {
  return values.filter(Boolean).join(' ');
}

export function isGroupType(type: string | undefined): boolean {
  return type === 'Selector' || type === 'URLTest' || type === 'Fallback' || type === 'LoadBalance';
}

export function isSelectableGroup(type: string | undefined): boolean {
  return type === 'Selector' || type === 'URLTest' || type === 'Fallback';
}

export const RR_TYPE_NAMES: Record<number, string> = {
  1: 'A',
  2: 'NS',
  5: 'CNAME',
  6: 'SOA',
  12: 'PTR',
  15: 'MX',
  16: 'TXT',
  28: 'AAAA',
  33: 'SRV',
  35: 'NAPTR',
  43: 'DS',
  46: 'RRSIG',
  47: 'NSEC',
  48: 'DNSKEY',
  52: 'TLSA',
  64: 'SVCB',
  65: 'HTTPS',
  99: 'SPF',
  255: 'ANY',
  257: 'CAA',
};

export const DNS_STATUS_NAMES: Record<number, string> = {
  0: 'NOERROR',
  1: 'FORMERR',
  2: 'SERVFAIL',
  3: 'NXDOMAIN',
  4: 'NOTIMP',
  5: 'REFUSED',
  6: 'YXDOMAIN',
  7: 'YXRRSET',
  8: 'NXRRSET',
  9: 'NOTAUTH',
  10: 'NOTZONE',
};

export const LOG_LEVEL_ORDER: Record<string, number> = {
  debug: 0,
  info: 1,
  warning: 2,
  error: 3,
  silent: 4,
};

export const LOG_LEVEL_LABELS: Record<string, string> = {
  debug: 'DEBUG',
  info: 'INFO',
  warning: 'WARN',
  error: 'ERROR',
  silent: 'SILENT',
};
