import test from 'node:test';
import assert from 'node:assert/strict';
import { renderMarkdown, renderDiff, ansiToHtml, stripAnsi } from '../public/md.js';

test('escapes raw HTML from model output', () => {
  const html = renderMarkdown('<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>');
  assert.ok(!html.includes('<script>'));
  assert.ok(!html.includes('<img'));
  assert.ok(html.includes('&lt;script&gt;'));
});

test('renders headings, emphasis, inline code and links', () => {
  const html = renderMarkdown('## 标题\n\n这是 **粗体** 和 `code`，还有 [链接](https://example.com)。');
  assert.match(html, /<h3>标题<\/h3>/);
  assert.match(html, /<strong>粗体<\/strong>/);
  assert.match(html, /<code>code<\/code>/);
  assert.match(html, /<a href="https:\/\/example.com"/);
});

test('does not turn javascript: URLs into links', () => {
  const html = renderMarkdown('[click](javascript:alert(1))');
  assert.ok(!html.includes('href="javascript'));
  assert.ok(html.includes('[click]'));
});

test('fenced code is escaped and has a copy button', () => {
  const html = renderMarkdown('```js\nconst x = "<b>";\n```');
  assert.match(html, /data-copy/);
  assert.match(html, /&lt;b&gt;/);
  assert.ok(!html.includes('<b>'));
});

test('renders ordered lists and tables', () => {
  const list = renderMarkdown('1. one\n2. two');
  assert.match(list, /<ol><li>one<\/li><li>two<\/li><\/ol>/);
  const table = renderMarkdown('| a | b |\n| --- | ---: |\n| 1 | 2 |');
  assert.match(table, /<table>/);
  assert.match(table, /text-align:right/);
});

test('diff has old/new line numbers and classes', () => {
  const html = renderDiff('@@ -1,2 +1,2 @@\n-old\n+new\n same');
  assert.match(html, /diff-line add/);
  assert.match(html, /diff-line del/);
  assert.match(html, /diff-line hunk/);
  assert.match(html, /diff-line del"><span class="ln">1<\/span>/);
  assert.match(html, /diff-line add"><span class="ln"><\/span><span class="ln">1<\/span>/);
});

test('ANSI colours are converted and other escapes stripped', () => {
  const html = ansiToHtml('\x1b[31mred\x1b[0m plain');
  assert.match(html, /color:#ff6b6b/);
  assert.match(html, /red/);
  assert.equal(stripAnsi('\x1b[31mred\x1b[0m'), 'red');
});
