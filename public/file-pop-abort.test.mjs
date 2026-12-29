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

test('文件补全请求可取消：新请求与关闭都会 abort 旧请求', async () => {
  const js = await read('app.js');
  assert.match(js, /const filePop = \{[^}]*ac: null/);
  const update = bodyOf(js, 'updateFilePop');
  assert.match(update, /new AbortController\(\)/);
  assert.match(update, /signal:/);
  assert.match(update, /\.abort\(\)/);
  assert.match(update, /AbortError/);
  const close = bodyOf(js, 'closeFilePop');
  assert.match(close, /\.abort\(\)/);
});
