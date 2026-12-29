import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileTabPath } from './fptabs.js';

test('源码、图片和无法预览的文件标签都解析为工作区文件', () => {
  assert.equal(fileTabPath({ kind: 'view', path: '/work/src/app.js' }, '/work'), '/work/src/app.js');
  assert.equal(fileTabPath({ kind: 'diff', path: 'src/app.js' }, '/work/'), '/work/src/app.js');
});

test('固定文件、变更、对话标签没有单一文件路径', () => {
  assert.equal(fileTabPath({ kind: 'files', path: '/work' }, '/work'), null);
  assert.equal(fileTabPath({ kind: 'changes' }, '/work'), null);
  assert.equal(fileTabPath({ kind: 'chat' }, '/work'), null);
});

test('相对文件标签离开工作区、上跳或路径缺失时不猜文件', () => {
  assert.equal(fileTabPath({ kind: 'diff', path: 'src/app.js' }, ''), null);
  assert.equal(fileTabPath({ kind: 'diff', path: '../other/app.js' }, '/work'), null);
  assert.equal(fileTabPath({ kind: 'view' }, '/work'), null);
  assert.equal(fileTabPath({ kind: 'view', path: 'C:\\src\\app.js' }, '/work'), 'C:\\src\\app.js');
});

test('文件标签右键复用文件菜单，不触发激活或关闭', () => {
  const js = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
  // 文件预览 / 改动预览标签在会话区 tab 栏（bindAgentTabs）里右键
  const fn = js.slice(js.indexOf('function bindAgentTabs('));
  const at = fn.indexOf("box.addEventListener('contextmenu'");
  assert.ok(at >= 0, '缺少会话区 tab 栏的右键绑定');
  const block = fn.slice(at, fn.indexOf("box.addEventListener('keydown'", at));
  assert.match(block, /fileTabPath\(convoTabById/);
  assert.match(block, /fileMenuItems\(path, \{ terminal: true \}\)/);
  assert.doesNotMatch(block, /activateConvoTab|closeConvoTab/);
});
