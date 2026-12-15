import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

function rule(css, selector) {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const m = css.match(new RegExp('(?:^|\\n)' + escaped + '\\s*\\{([^}]*)\\}'));
  assert.ok(m, `缺少 ${selector} 规则`);
  return m[1];
}

function between(source, start, end) {
  const at = source.indexOf(start);
  assert.ok(at >= 0, `缺少 ${start}`);
  const tail = source.indexOf(end, at + start.length);
  assert.ok(tail > at, `缺少 ${end}`);
  return source.slice(at, tail);
}

test('新会话欢迎页星形图标使用内联 SVG，不再依赖字体字符', async () => {
  const js = await read('app.js');
  const mark = between(js, '<div class="mark"', 'function showEmpty()');
  assert.doesNotMatch(mark, /✦/);
  assert.match(mark, /<svg[^>]+viewBox="0 0 24 24"/);
  assert.match(mark, /aria-hidden="true"/);
  assert.match(mark, /fill="currentColor"/);
  assert.match(mark, /M12 2Q13 11 22 12Q13 13 12 22Q11 13 2 12Q11 11 12 2Z/);
});

test('欢迎页星形图标用固定像素尺寸，不依赖 font-size', async () => {
  const css = await read('style.css');
  assert.doesNotMatch(rule(css, '.empty .mark'), /font-size/);
  const svg = rule(css, '.empty .mark svg');
  assert.match(svg, /width:\s*18px/);
  assert.match(svg, /height:\s*18px/);
  assert.match(svg, /display:\s*block/);
});
