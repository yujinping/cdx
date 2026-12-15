import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  codeMirrorSelection,
  formatSourceReference,
  insertReferenceIntoDraft,
  lineRangeAtOffsets,
  workspaceRelativePath,
} from './sourceref.js';

test('大文件偏移映射保留选区原文并按完整行给出包含两端的行号', () => {
  const text = 'one\ntwo\nthree\n';
  const start = text.indexOf('two');
  const end = text.indexOf('three');
  assert.deepEqual(lineRangeAtOffsets(text, start, end), {
    startLine: 2,
    endLine: 3,
  });
  assert.equal(text.slice(start, end), 'two\n');
});

test('CodeMirror 反向选择仍返回同一原文和完整行范围', () => {
  const editor = {
    somethingSelected: () => true,
    getSelection: () => 'move\nlines',
    listSelections: () => [{
      anchor: { line: 11, ch: 3 },
      head: { line: 9, ch: 2 },
    }],
  };
  assert.deepEqual(codeMirrorSelection(editor), {
    text: 'move\nlines',
    startLine: 10,
    endLine: 12,
  });
});

test('工作区内路径生成明确引用，单行不写重复范围', () => {
  assert.equal(workspaceRelativePath('/work/src/app.js', '/work/'), 'src/app.js');
  assert.equal(workspaceRelativePath('/other/app.js', '/work'), null);
  assert.equal(workspaceRelativePath('../other/app.js', '/work'), null);
  assert.equal(formatSourceReference('/work/src/app.js', '/work', 12, 12), '`src/app.js:12`');
  assert.equal(formatSourceReference('/work/src/app.js', '/work', 10, 14), '`src/app.js:10-14`');
});

test('带空格和反引号的路径不拆散引用边界', () => {
  assert.equal(formatSourceReference('/work/src/my file.js', '/work', 3, 4), '`src/my file.js:3-4`');
  assert.equal(formatSourceReference('/work/src/a`b.js', '/work', 1, 1), '`` src/a`b.js:1 ``');
});

test('追加引用保留输入框原草稿选区，并把光标放在插入后的引用后', () => {
  assert.deepEqual(insertReferenceIntoDraft('保留这段，继续写', 0, 4, '`a.js:2`'), {
    value: '保留这段 `a.js:2` ，继续写',
    caret: '保留这段 `a.js:2` '.length,
  });
  assert.deepEqual(insertReferenceIntoDraft('已有 ', 3, 3, '`a.js:2`'), {
    value: '已有 `a.js:2` ',
    caret: '已有 `a.js:2` '.length,
  });
});

test('源码右键接入选区菜单，并提供复制与按行添加', () => {
  const js = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
  assert.match(js, /\$\('#fp-view-body'\)\?\.addEventListener\('contextmenu'[\s\S]*?sourceSelectionAt\(e\)[\s\S]*?sourceMenuItems\(selected\)/);
  assert.match(js, /label: '复制'[\s\S]*?label: '添加到对话'/);
});
