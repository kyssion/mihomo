import assert from 'node:assert/strict';
import test from 'node:test';
import type { TrackerInfo } from '../types';
import { mergeFrame, PendingLogs } from './streams.ts';

test('delta frames merge counters and churn without mutating the baseline', () => {
  const item = (id: string) => ({ id, rule: 'Match', upload: 0, download: 1 } as TrackerInfo);
  const totals = { uploadTotal: 0, downloadTotal: 0, memory: 15 };
  const initial = mergeFrame(null, { ...totals, connections: [item('a'), item('b')] });
  const next = mergeFrame(initial, {
    ...totals, uploadTotal: 42, delta: true, connections: [item('c')],
    updated: [{ id: 'b', upload: 42, download: 2 }], removed: ['a'],
  });
  assert.deepEqual(next.connections, [{ ...item('b'), upload: 42, download: 2 }, item('c')]);
  assert.equal(initial.connections?.[1].upload, 0);
  assert.equal(next.uploadTotal, 42);
  const idle = mergeFrame(next, { ...totals, connections: null, delta: true });
  assert.equal(idle.connections, next.connections);
  assert.equal(mergeFrame(idle, { ...totals, connections: null }).connections, null);
});

test('pending logs keep only the newest entries in order across wraps', () => {
  const logs = new PendingLogs<number>(3);
  for (let i = 0; i < 8; i++) logs.push(i);
  assert.deepEqual(logs.drain(), [5, 6, 7]);
  logs.push(8);
  assert.deepEqual(logs.drain(), [8]);
  assert.deepEqual(logs.drain(), []);
});

test('clearing a paused buffer or changing level discards queued logs', () => {
  const logs = new PendingLogs<string>(2);
  logs.push('old');
  logs.clear();
  logs.push('new');
  assert.deepEqual(logs.drain(), ['new']);
});
