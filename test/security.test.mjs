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
  assert.equal(hostAllowed('127.0.0.1:5299', 5299), true);
  assert.equal(hostAllowed('localhost:5299', 5299), true);
  assert.equal(hostAllowed('evil.test:5299', 5299), false);
  assert.equal(hostAllowed('127.0.0.1:5300', 5299), false);
});

test('originAllowed only accepts loopback on the same port', () => {
  assert.equal(originAllowed(undefined, 5299), true);
  assert.equal(originAllowed('http://127.0.0.1:5299', 5299), true);
  assert.equal(originAllowed('http://localhost:5299', 5299), true);
  assert.equal(originAllowed('https://evil.test', 5299), false);
  assert.equal(originAllowed('http://127.0.0.1:5300', 5299), false);
});
