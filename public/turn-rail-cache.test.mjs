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

test('turnGroups 缓存计算结果并可失效', async () => {
  const js = await read('app.js');
  const body = bodyOf(js, 'turnGroups');
  assert.match(body, /railGroupsCache/);
  assert.match(body, /railGroupsCache\s*=/);
  assert.match(body, /\.replace\(\/\\s\+\/g, ' '\)/, '缓存计算本身仍保留原文归一化');
  const inv = bodyOf(js, 'invalidateRailModel');
  assert.match(inv, /railGroupsCache = null/);
});

test('所有写入 state.items / state.order / 文本的入口都失效轮次缓存', async () => {
  const js = await read('app.js');
  for (const name of ['upsertItem', 'applyDelta', 'dropTurns', 'prependTurns', 'rebuildFromThread', 'newThread']) {
    assert.match(bodyOf(js, name), /invalidateRailModel\(\)/, `${name} 未失效轮次缓存`);
  }
});

test('滚动激活路径不直接对全部消息全文做正则', async () => {
  const js = await read('app.js');
  for (const name of ['railModel', 'updateRailActive', 'renderTurnRail', 'sessionTurnCount']) {
    assert.doesNotMatch(bodyOf(js, name), /replace\(\/\\s\+\/g/, `${name} 不应直接做全文正则`);
  }
});
