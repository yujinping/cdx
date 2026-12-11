import test from 'node:test';
import assert from 'node:assert/strict';

import { themeIcon } from './brandicons.js';

test('themeIcon：浅色返回太阳（圆 + 光芒）', () => {
  const svg = themeIcon('light');
  assert.match(svg, /^<svg viewBox="0 0 24 24"/);
  assert.match(svg, /<circle cx="12" cy="12"/);
  assert.match(svg, /aria-hidden="true"/);
});

test('themeIcon：深色与缺省返回月亮（无圆）', () => {
  for (const t of ['dark', undefined, '', 'system']) {
    const svg = themeIcon(t);
    assert.match(svg, /^<svg viewBox="0 0 24 24"/);
    assert.doesNotMatch(svg, /<circle/);
    assert.match(svg, /aria-hidden="true"/);
  }
});

test('themeIcon：只输出 svg 本身，不含换行与脚本', () => {
  for (const t of ['light', 'dark']) {
    const svg = themeIcon(t);
    assert.equal(svg.includes('\n'), false);
    assert.doesNotMatch(svg, /<script|onerror=/i);
  }
});
