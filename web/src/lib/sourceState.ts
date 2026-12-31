import type { SourceStatus } from '../types';

export function sourceState(src: SourceStatus, current: string, explicit: boolean) {
  if (!src.active) return 'inactive';
  if (explicit) return 'explicit';
  if (src.temporary) return 'temporary';
  if (src.pending || !current) return 'pending';
  if (src.name !== current) return 'fallback';
  return 'running';
}
