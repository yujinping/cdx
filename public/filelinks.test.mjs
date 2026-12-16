import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { extractPlainFileRefs, parseInlineFileRef } from './filelinks.js';

const paths = (text) => extractPlainFileRefs(text).map((c) => [c.label, c.path, c.line]);

test('普通文本识别相对、绝对、根目录文件和行号路径', () => {
  assert.deepEqual(paths('看 src/app.js，另有 ./README.md 和 /work/proj/a.ts:42'), [
    ['src/app.js', 'src/app.js', null],
    ['./README.md', './README.md', null],
    ['/work/proj/a.ts:42', '/work/proj/a.ts', 42],
  ]);
  assert.deepEqual(paths('C:\\work\\proj\\a.ts:7'), [
    ['C:\\work\\proj\\a.ts:7', 'C:\\work\\proj\\a.ts', 7],
  ]);
});

test('引号里的空格路径只链接路径本身，引号留在外面', () => {
  const text = '打开 "docs/my guide.md" 或 “文档/说明.md”';
  assert.deepEqual(paths(text), [
    ['docs/my guide.md', 'docs/my guide.md', null],
    ['文档/说明.md', '文档/说明.md', null],
  ]);
});

test('HTML/SVG 属性里的文件名不算候选', () => {
  assert.deepEqual(paths('<img src="src/logo.png">'), []);
});

test('未加引号且含空格的路径不会拆成两个候选', () => {
  assert.deepEqual(paths('打开 docs/my guide.md 查看'), []);
  assert.deepEqual(paths('查看 guide.md 和 README.md'), [
    ['guide.md', 'guide.md', null],
    ['README.md', 'README.md', null],
  ]);
});

test('URL、电子邮件和普通词语不会被当成路径', () => {
  assert.deepEqual(paths('https://example.com/assets/a.js mail@example.com 普通文字'), []);
});

test('行内代码只有整段是文件引用时才识别，命令保持原样', () => {
  assert.deepEqual(parseInlineFileRef(' src/app.js:12 '), {
    label: 'src/app.js:12', path: 'src/app.js', line: 12,
  });
  assert.deepEqual(parseInlineFileRef('docs/my guide.md'), {
    label: 'docs/my guide.md', path: 'docs/my guide.md', line: null,
  });
  assert.equal(parseInlineFileRef('cat src/app.js'), null);
  assert.equal(parseInlineFileRef('https://example.com/a.js'), null);
});

test('前端批量请求解析结果并只在确认后给路径加链接和编辑器按钮', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');
  assert.match(js, /api\('\/api\/files\/resolve'/);
  assert.match(js, /function scheduleFileLinkify\(/);
  assert.match(js, /className = 'fileref'/);
  assert.match(js, /function createFileEditorButton\(/);
  assert.match(js, /openCtxMenu\(rect\.left, rect\.bottom \+ 4, editorMenuItems\(/);
  assert.match(js, /openFileViewTab\([^\n]+, [^\n]+/);
  assert.match(css, /\.fileref-editor\s*\{/);
});

test('已确认链接提供直接打开与默认应用菜单两个独立控件', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');
  assert.match(js, /function openWith\(file, app, line = 1\)/);
  assert.match(js, /function chooseOpener\(file, app, line = 1\)/);
  assert.match(js, /function editorMenuItems\(file, line = 1\)[\s\S]*openerCatalog\(file\)\.map[\s\S]*chooseOpener\(file, o\.id, line\)/);
  assert.match(js, /function createFileEditorButton\(path, line, label\)/);
  assert.match(js, /class="fileref-open"/);
  assert.match(js, /aria-haspopup="menu"/);
  assert.match(js, /选择 .*默认打开方式/);
  assert.match(js, /openCtxMenu\(rect\.left, rect\.bottom \+ 4, editorMenuItems\(/);
  assert.match(css, /\.fileref-open,\s*\n\.fileref-editor\s*\{/);
  assert.match(css, /@media \(max-width: 820px\), \(pointer: coarse\) \{[\s\S]*\.fileref-open, \.fileref-editor\s*\{[\s\S]*width:\s*32px/);
});

test('打开方式菜单按钮不显示多余的向下箭头字符', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  assert.doesNotMatch(js, /<span aria-hidden="true">⌄<\/span>/);
});

test('链接默认打开右栏并定位行号，编辑器由图标菜单单独触发', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  assert.match(js, /function openFileViewTab\(absPath, line = null\)/);
  assert.match(js, /tab\._line = Number\(line\)/);
  assert.match(js, /openFileViewTab\(fileRef\.dataset\.path, fileRef\.dataset\.line \? Number\(fileRef\.dataset\.line\) : null\)/);
  assert.match(js, /function highlightEditorLine\(ed, line\)/);
  assert.match(js, /function locateFallbackLine\(body, line\)/);
  assert.match(js, /a\.fileref, a\.artifact-ref/);
  assert.doesNotMatch(js, /a\.title = '在编辑器中打开'/);
});

test('只处理已完成最终回答，保护区不扫描，异步结果防重复挂载', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  assert.match(js, /function collectFileRefOccurrences\(root, artCandidates\)/);
  assert.match(js, /if \(!isCommentary\(it\.phase\)\) scheduleFileLinkify\(body/);
  assert.match(js, /const answer = node\.querySelector\('\.answer-md'\)[\s\S]*scheduleFileLinkify\(answer/);
  assert.match(js, /parent\.closest\('pre, code, a, button/);
  assert.match(js, /\.think-block/);
  assert.match(js, /root\._fileLinkSeq = fileLinkSeq/);
  assert.match(js, /if \(root\._fileLinkSeq !== seq \|\| !root\.isConnected\) return;/);
  assert.doesNotMatch(js, /linkifyArtifacts\(body/);
});
