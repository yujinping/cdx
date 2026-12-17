import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const html = await readFile(new URL('./index.html', import.meta.url), 'utf8');
const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');

function functionBlock(name) {
  const start = js.indexOf(`function ${name}(`);
  assert.notEqual(start, -1, `缺少 ${name}`);
  const end = js.indexOf('\nfunction ', start + 1);
  return js.slice(start, end < 0 ? undefined : end);
}

test('两个预览头部使用带菜单状态的统一文件操作图标', () => {
  for (const id of ['fp-diff-menu', 'fp-view-menu']) {
    const match = html.match(new RegExp(`<button id="${id}"[\\s\\S]*?</button>`));
    assert.ok(match, `缺少 ${id}`);
    const button = match[0];
    assert.match(button, /class="[^"]*fp-file-actions/);
    assert.match(button, /aria-haspopup="menu"/);
    assert.match(button, /aria-expanded="false"/);
    assert.match(button, /title="文件操作"/);
    assert.match(button, /aria-label="文件操作"/);
    assert.equal((button.match(/<circle /g) || []).length, 3);
    assert.match(button, /<path /);
    assert.doesNotMatch(button, /↗/);
  }
  assert.doesNotMatch(html, /id="fp-(?:diff|view)-open"/);
});

test('预览文件操作菜单复用统一菜单并按真实文件路径生成', () => {
  const block = functionBlock('openFpFileActions');
  assert.match(block, /fileTabPath\(tab, state\.cwd\)/);
  assert.match(block, /fileMenuItems\(file\)/);
  assert.match(block, /openCtxMenu\(/);
  assert.doesNotMatch(block, /fp\.expanded|scrollIntoView/);
});

test('两个预览头部都通过共用绑定打开文件菜单', () => {
  assert.match(js, /bindPreviewFileActions\('fp-diff-menu', 'diff'\)/);
  assert.match(js, /bindPreviewFileActions\('fp-view-menu', 'view'\)/);
  const bind = functionBlock('bindPreviewFileActions');
  assert.match(bind, /openFpFileActions\(button, tab\)/);
  assert.doesNotMatch(js, /fp-diff-open|fp-view-open/);
});

test('关闭统一菜单时复位预览文件操作按钮的展开状态', () => {
  const block = functionBlock('hideCtxMenu');
  assert.match(block, /\.fp-file-actions\[aria-expanded="true"\]/);
});
