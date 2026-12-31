// Accept paths from either platform, including a dot in a parent directory.
export function localCopyPath(original: string, used: (string | undefined)[]): string {
  const slash = Math.max(original.lastIndexOf('/'), original.lastIndexOf('\\'));
  const dot = original.lastIndexOf('.');
  const split = dot > slash + 1 ? dot : original.length;
  const base = original.slice(0, split);
  const extension = original.slice(split);
  const paths = new Set(used);
  let path = base + '-copy' + extension;
  for (let i = 2; paths.has(path); i++) path = base + '-copy-' + i + extension;
  return path;
}
