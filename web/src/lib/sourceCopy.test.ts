import assert from 'node:assert/strict';
import test from 'node:test';
import { localCopyPath } from './sourceCopy.ts';

test('a local copy keeps its folder and extension and skips existing sources', () => {
  assert.equal(localCopyPath('clash-config.yaml', ['clash-config-copy.yaml']), 'clash-config-copy-2.yaml');
  assert.equal(localCopyPath('dir.v1/config', []), 'dir.v1/config-copy');
  assert.equal(localCopyPath('C:\\dir.v1\\demo.yml', []), 'C:\\dir.v1\\demo-copy.yml');
  assert.equal(localCopyPath('.config', []), '.config-copy');
});
