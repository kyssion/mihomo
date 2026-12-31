import assert from 'node:assert/strict';
import test from 'node:test';
import { withPreview } from './api.ts';

test('confirmation includes the preview ID and preserves force mode', () => {
  assert.equal(withPreview('/configs/reset', 'abc'), '/configs/reset?preview=abc');
  assert.equal(withPreview('/configs?force=true', 'a+b'), '/configs?force=true&preview=a%2Bb');
});

test('an empty preview cannot silently fall back to a live download', () => {
  assert.throws(() => withPreview('/config-sources/test/activate', ''), /重新预览/);
});
