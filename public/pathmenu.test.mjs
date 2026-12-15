import test from 'node:test';
import assert from 'node:assert/strict';

import { relativePathForCopy } from './pathmenu.js';

test('复制相对路径只接受当前工作区内的路径', () => {
  assert.equal(relativePathForCopy('/work', '/work'), '.');
  assert.equal(relativePathForCopy('/work/src/app.js', '/work'), 'src/app.js');
  assert.equal(relativePathForCopy('/work/中文 目录/文件.js', '/work/'), '中文 目录/文件.js');
  assert.equal(relativePathForCopy('/outside/app.js', '/work'), null);
  assert.equal(relativePathForCopy('/work2/app.js', '/work'), null);
});

test('复制相对路径拒绝上跳和空路径段，并规范 Windows 分隔符', () => {
  assert.equal(relativePathForCopy('/work/a/../b.js', '/work'), null);
  assert.equal(relativePathForCopy('/work/a//b.js', '/work'), null);
  assert.equal(relativePathForCopy('C:\\work\\src\\app.js', 'C:\\work'), 'src/app.js');
  assert.equal(relativePathForCopy('C:\\work', 'C:\\work\\'), '.');
  assert.equal(relativePathForCopy('', '/work'), null);
});
