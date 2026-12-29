import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

function bodyOf(src, name) {
  const sig = 'function ' + name + '(';
  const a = src.indexOf(sig);
  assert.ok(a >= 0, `缺少函数：${name}`);
  const close = src.indexOf('\n}\n', a);
  assert.ok(close > a, `无法定位函数结尾：${name}`);
  return src.slice(a, close + 2);
}

test('消息区维护 id → Element 索引并提供兜底查找', async () => {
  const js = await read('app.js');
  assert.match(js, /const messageNodes = new Map\(\)/);
  const node = bodyOf(js, 'messageNode');
  assert.match(node, /messageNodes\.get\(/);
  assert.match(node, /isConnected/);
  assert.match(node, /#messages \.item\[data-id=/);
  assert.match(node, /messageNodes\.set\(/);
  assert.match(bodyOf(js, 'registerMessageNode'), /messageNodes\.set\(/);
  assert.match(bodyOf(js, 'removeMessageNode'), /\.remove\(\)/);
  assert.match(bodyOf(js, 'clearMessageNodes'), /messageNodes\.clear\(\)/);
});

test('热路径不再按属性全树查节点', async () => {
  const js = await read('app.js');
  for (const name of ['paintItem', 'layoutActivity', 'railNode', 'reconcileMessageNodes', 'applyDelta', 'dropTurns']) {
    const body = bodyOf(js, name);
    assert.doesNotMatch(body, /#messages\s+\.item\[data-id=/, `${name} 仍按属性查询`);
    assert.doesNotMatch(body, /#messages\s+\[data-id=/, `${name} 仍按属性查询`);
  }
  assert.match(bodyOf(js, 'paintItem'), /messageNode\(/);
  const layout = bodyOf(js, 'layoutActivity');
  assert.ok((layout.match(/messageNode\(/g) || []).length >= 1);
  assert.match(bodyOf(js, 'railNode'), /messageNode\(/);
  assert.match(bodyOf(js, 'dropTurns'), /removeMessageNode\(/);
});

test('四个创建点都注册节点索引', async () => {
  const js = await read('app.js');
  for (const name of ['teamBlockFor', 'upsertItem', 'applyDelta', 'reconcileMessageNodes']) {
    assert.match(bodyOf(js, name), /registerMessageNode\(/, `${name} 未注册节点`);
  }
});

test('整体重建清空索引，裁剪同步删除索引', async () => {
  const js = await read('app.js');
  assert.match(bodyOf(js, 'showEmpty'), /clearMessageNodes\(\)/);
  assert.match(bodyOf(js, 'rebuildFromThread'), /clearMessageNodes\(\)/);
  const drop = bodyOf(js, 'dropTurns');
  assert.match(drop, /removeMessageNode\(/);
});
