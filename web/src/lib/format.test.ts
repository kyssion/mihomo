import assert from 'node:assert/strict';
import { test } from 'node:test';

import { maskURL, parseIntegerField } from './format.ts';

test('maskURL redacts userinfo, query values, fragments and token-like path segments', () => {
  const masked = maskURL('https://user:pass@example.com/sub/AbCdEf0123456789XyZ987654/api?token=secret&b=2#fragment-secret');
  assert.equal(
    masked,
    'https://example.com/sub/***/api?b=***&token=***#***',
  );
  assert.ok(!masked.includes('user'));
  assert.ok(!masked.includes('pass'));
  assert.ok(!masked.includes('secret'));
  assert.ok(!masked.includes('AbCdEf0123456789XyZ987654'));
});

test('maskURL keeps short ordinary path segments and handles invalid URLs', () => {
  assert.equal(maskURL('https://example.com/api/v1/subscription'), 'https://example.com/api/v1/subscription');
  assert.equal(maskURL('not a url'), '<无效 URL>');
  assert.equal(maskURL(undefined), '');
});

test('parseIntegerField strictly rejects non-integers and out-of-range values', () => {
  assert.equal(parseIntegerField('port', '7890', 0, 65535), 7890);
  assert.throws(() => parseIntegerField('port', '7890abc', 0, 65535));
  assert.throws(() => parseIntegerField('port', '-1', 0, 65535));
  assert.throws(() => parseIntegerField('port', '70000', 0, 65535));
  assert.throws(() => parseIntegerField('port', '', 0, 65535));
});
