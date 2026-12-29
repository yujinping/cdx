import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

function between(source, start, end) {
  const at = source.indexOf(start);
  assert.ok(at >= 0, `缺少 ${start}`);
  const tail = source.indexOf(end, at + start.length);
  assert.ok(tail > at, `缺少 ${end}`);
  return source.slice(at, tail);
}

test('打开右栏在非变更标签时拉取一次 Git 状态更新徽标', async () => {
  const js = await read('app.js');
  const fn = between(js, 'function openFilePanel(', 'function setFilePanel(');
  assert.match(fn, /tab\?\.kind !== 'changes'/);
  assert.match(fn, /fpTabById\('changes'\)/);
  assert.match(fn, /refreshChanges\(\)/);
  // 改动预览已不在右栏 fp.tabs 里
  assert.doesNotMatch(fn, /kind === 'diff'/);
});

test('切换到变更标签继续刷新变更数据', async () => {
  const js = await read('app.js');
  const fn = between(js, 'function activateFpTab(', 'function ensureChatTab(');
  assert.match(fn, /tab\.kind === 'changes'/);
  assert.match(fn, /refreshChanges\(\)/);
});

test('变更徽标唯一写入口同步 gitCount 与 DOM', async () => {
  const js = await read('app.js');
  const fn = between(js, 'function setChangeBadge(', '// 本会话文件变更由服务端按整个会话聚合');
  assert.match(fn, /gitCount\s*=\s*Number\(n\)/);
  assert.match(fn, /#fp-change-count/);
  assert.match(fn, /badge\.textContent/);
  assert.match(fn, /badge\.hidden/);
});
