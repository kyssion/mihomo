import assert from 'node:assert/strict';
import test from 'node:test';
import { sourceState } from './sourceState.ts';

const local = { name: 'local', type: 'local', active: true };

test('saved edits and temporary YAML do not show the selected source as running', () => {
  assert.equal(sourceState({ ...local, pending: true }, 'local', false), 'pending');
  assert.equal(sourceState({ ...local, temporary: true }, 'local', false), 'temporary');
  assert.equal(sourceState(local, 'local', false), 'running');
});

test('only the selected source with an applied version can show a success badge', () => {
  assert.equal(sourceState(local, '', false), 'pending');
  assert.equal(sourceState(local, 'backup', false), 'fallback');
  assert.equal(sourceState(local, 'local', true), 'explicit');
  assert.equal(sourceState({ ...local, active: false }, 'local', false), 'inactive');
});
