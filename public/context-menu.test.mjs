import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { editMenuState, replaceTextRange, deleteTextRange } from './contextmenu.js';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

test('主输入框无选区时只允许粘贴', () => {
  assert.deepEqual(editMenuState({ selectionStart: 2, selectionEnd: 2, readOnly: false, disabled: false, canPaste: true }), {
    cut: false, copy: false, paste: true,
  });
});

test('主输入框有选区时允许剪切、复制和粘贴', () => {
  assert.deepEqual(editMenuState({ selectionStart: 1, selectionEnd: 4, readOnly: false, disabled: false, canPaste: true }), {
    cut: true, copy: true, paste: true,
  });
});

test('只读输入框只允许复制；不可读剪贴板时禁用粘贴', () => {
  assert.deepEqual(editMenuState({ selectionStart: 1, selectionEnd: 4, readOnly: true, disabled: false, canPaste: true }), {
    cut: false, copy: true, paste: false,
  });
  assert.equal(editMenuState({ selectionStart: 1, selectionEnd: 4, readOnly: false, disabled: false, canPaste: false }).paste, false);
});

test('替换选区保持前后文字并返回插入后的光标', () => {
  assert.deepEqual(replaceTextRange('abcd', 1, 3, '中文'), {
    value: 'a中文d', caret: 3,
  });
  assert.deepEqual(replaceTextRange('abcd', 4, 4, '\n'), {
    value: 'abcd\n', caret: 5,
  });
});

test('删除选区返回起点光标，越界范围会夹到文本长度', () => {
  assert.deepEqual(deleteTextRange('abcdef', 2, 5), { value: 'abf', caret: 2 });
  assert.deepEqual(deleteTextRange('abc', 9, 12), { value: 'abc', caret: 3 });
});

test('文档捕获 contextmenu，始终阻止原生菜单并由目标菜单随后打开', async () => {
  const js = await read('app.js');
  const at = js.indexOf("document.addEventListener('contextmenu'");
  assert.ok(at >= 0, '缺少文档级 contextmenu 兜底');
  const block = js.slice(at, at + 320);
  assert.match(block, /e\.preventDefault\(\)/);
  assert.match(block, /hideCtxMenu\(\)/);
  assert.match(block, /\}, true\)/);
});

test('工作区、文件与文件夹菜单复用「复制本地路径」，使用节点原路径', async () => {
  const js = await read('app.js');
  assert.match(js, /function copyLocalPath\(/);
  assert.match(js, /label: '复制本地路径'/);
  assert.match(js, /function localPathMenuItem\(path\)/);
  assert.match(js, /function fileMenuItems\(file\)[\s\S]*localPathMenuItem\(file\)[\s\S]*revealMenuItem\(file\)/);
  assert.match(js, /function dirMenuItems\(dir, withPin = false\)[\s\S]*localPathMenuItem\(dir\)[\s\S]*revealMenuItem\(dir\)/);
});

test('共享菜单支持不可用项，并给主输入框与触屏入口接上编辑菜单', async () => {
  const js = await read('app.js');
  const html = await read('index.html');
  assert.match(js, /b\.disabled = Boolean\(item\.disabled\)/);
  assert.match(js, /input\.addEventListener\('contextmenu'/);
  assert.match(js, /function composerMenuItems\(input,/);
  assert.match(html, /id="btn-edit-text"/);
  assert.match(js, /fp-menu-btn/);
  assert.match(js, /openCtxMenuAtEvent\(e, row/);
});

test('文件树和输入框的触屏菜单按钮由粗指针/窄屏媒体查询常驻显示', async () => {
  const css = await read('style.css');
  assert.match(css, /\.fp-menu-btn,\s*#btn-edit-text\s*\{\s*display:\s*none;/);
  const media = [...css.matchAll(/@media \(max-width: 820px\), \(pointer: coarse\) \{([\s\S]*?)\n\}/g)]
    .map((m) => m[1]).find((block) => block.includes('.fp-menu-btn'));
  assert.ok(media, '缺少触屏菜单按钮的媒体查询');
  assert.match(media, /\.fp-menu-btn,[\s\S]*#btn-edit-text[\s\S]*display:\s*inline-flex/);
  assert.match(css, /\.ctx-menu \.cm-item:disabled/);
});
