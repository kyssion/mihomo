export function getHashQuery(): URLSearchParams {
  if (typeof window === 'undefined') return new URLSearchParams();
  const hash = window.location.hash.replace(/^#\/?/, '');
  const index = hash.indexOf('?');
  return new URLSearchParams(index >= 0 ? hash.slice(index + 1) : '');
}

export function getHashQueryParam(key: string): string {
  return getHashQuery().get(key) ?? '';
}
