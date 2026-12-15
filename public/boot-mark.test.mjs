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

test('启动加载图标使用内联 SVG，不再依赖字体字符', async () => {
  const html = await read('index.html');
  const at = html.indexOf('<div class="boot-mark"');
  assert.ok(at >= 0, '缺少启动图标');
  const block = html.slice(at, html.indexOf('</div>', at));
  assert.doesNotMatch(block, /◈/);
  assert.match(block, /<svg[^>]+viewBox="0 0 24 24"/);
  assert.match(block, /aria-hidden="true"/);
});

test('SVG 含描边外菱形与实心内菱形，内层比例固定', async () => {
  const html = await read('index.html');
  const at = html.indexOf('<div class="boot-mark"');
  const block = html.slice(at, html.indexOf('</div>', at));
  const outer = block.match(/<path[^>]*fill="none"[^>]*stroke="currentColor"[^>]*>/);
  const inner = block.match(/<path[^>]*fill="currentColor"[^>]*>/);
  assert.ok(outer, '缺少描边外菱形');
  assert.ok(inner, '缺少实心内菱形');
  assert.match(outer[0], /stroke-width="1\.6"/);
  assert.match(inner[0], /M12 7.*17 12.*12 17.*7 12/);
});

test('启动图标用固定像素尺寸，不依赖 font-size', async () => {
  const css = await read('style.css');
  assert.doesNotMatch(rule(css, '.boot-mark'), /font-size/);
  const svg = rule(css, '.boot-mark svg');
  assert.match(svg, /width:\s*18px/);
  assert.match(svg, /height:\s*18px/);
  assert.match(svg, /display:\s*block/);
});
