import test from 'node:test';
import assert from 'node:assert/strict';
import { parseCookies, timingSafeEqualStr, hostAllowed, originAllowed } from '../server/lib/security.mjs';

test('parseCookies survives malformed values', () => {
  assert.deepEqual(parseCookies('a=1; bad=%E0%A4%A; b=2'), { a: '1', b: '2' });
  assert.deepEqual(parseCookies(undefined), {});
});

test('timingSafeEqualStr compares equal-length strings only', () => {
  assert.equal(timingSafeEqualStr('abc', 'abc'), true);
  assert.equal(timingSafeEqualStr('abc', 'abd'), false);
  assert.equal(timingSafeEqualStr('abc', 'abcd'), false);
  assert.equal(timingSafeEqualStr(undefined, 'abc'), false);
});

test('hostAllowed rejects DNS-rebinding hosts', () => {
  assert.equal(hostAllowed('127.0.0.1:4599', 4599), true);
  assert.equal(hostAllowed('localhost:4599', 4599), true);
  assert.equal(hostAllowed('evil.test:4599', 4599), false);
  assert.equal(hostAllowed('127.0.0.1:4600', 4599), false);
});

test('originAllowed only accepts loopback on the same port', () => {
  assert.equal(originAllowed(undefined, 4599), true);
  assert.equal(originAllowed('http://127.0.0.1:4599', 4599), true);
  assert.equal(originAllowed('http://localhost:4599', 4599), true);
  assert.equal(originAllowed('https://evil.test', 4599), false);
  assert.equal(originAllowed('http://127.0.0.1:4600', 4599), false);
});
