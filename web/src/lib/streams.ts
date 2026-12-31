import type { ConnectionsSnapshot, TrackerInfo } from '../types';

export interface ConnectionFrame extends ConnectionsSnapshot {
  delta?: boolean;
  updated?: Pick<TrackerInfo, 'id' | 'upload' | 'download'>[];
  removed?: string[];
}

// A fresh socket always begins with a full snapshot, including on reconnect.
export function mergeFrame(previous: ConnectionsSnapshot | null, frame: ConnectionFrame): ConnectionsSnapshot {
  if (!frame.delta || !previous) return frame;
  const { uploadTotal, downloadTotal, memory } = frame;
  const added = frame.connections ?? [];
  let connections = previous.connections;
  if (frame.removed?.length || frame.updated?.length || added.length) {
    const removed = new Set(frame.removed);
    const updated = new Map(frame.updated?.map((item) => [item.id, item]));
    connections = [];
    for (const item of previous.connections ?? []) {
      if (removed.has(item.id)) continue;
      const counters = updated.get(item.id);
      connections.push(counters ? { ...item, ...counters } : item);
    }
    connections = connections.concat(added);
  }
  return { uploadTotal, downloadTotal, memory, connections };
}

// Bound the incoming queue even when rendering is paused for a long time.
export class PendingLogs<T> {
  private entries: T[] = [];
  private next = 0;
  private readonly limit: number;

  constructor(limit: number) {
    this.limit = limit;
  }

  push(entry: T) {
    this.entries[this.next] = entry;
    this.next = (this.next + 1) % this.limit;
  }

  clear() {
    this.entries = [];
    this.next = 0;
  }

  drain(): T[] {
    const items = this.entries;
    if (!items.length) return items;
    const first = items.length === this.limit ? this.next : 0;
    this.clear();
    return first === 0 ? items : items.slice(first).concat(items.slice(0, first));
  }
}
