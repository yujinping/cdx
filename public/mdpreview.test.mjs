import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

import { renderMarkdown } from './md.js';
import { previewImagePath, renderMarkdownPreview } from './mdpreview.js';

const roots = ['/workspace'];
const fromPath = '/workspace/docs/guide.md';

function render(src, imageURL = (path) => '/base/api/image?path=' + encodeURIComponent(path)) {
  return renderMarkdownPreview(src, { fromPath, roots, imageURL });
}

test('preserves safe README image and table markup', () => {
  const calls = [];
  const html = render(
    '<img src="docs/assets/example.webp" width="100%">\n\n' +
      '<table><tr><td width="50%">A</td></tr></table>',
    (path) => {
      calls.push(path);
      return '/api/image?path=' + encodeURIComponent(path);
    },
  );

  assert.deepEqual(calls, ['/workspace/docs/docs/assets/example.webp']);
  assert.match(html, /<img src="\/api\/image\?path=[^"]+" width="100%">/);
  assert.match(html, /<table><tr><td width="50%">A<\/td><\/tr><\/table>/);
  assert.equal((html.match(/class="table-wrap"/g) || []).length, 1);
});

test('renders Markdown inside an aligned safe container', () => {
  const html = render('<div align="center">\n\n# Title\n\n**bold**\n\n</div>');

  assert.match(html, /^<div align="center">/);
  assert.match(html, /<h2>Title<\/h2>/);
  assert.match(html, /<strong>bold<\/strong>/);
  assert.match(html, /<\/div>$/);
});

test('drops an unsupported alignment value without dropping the safe tag', () => {
  const html = render('<div align="rightish">x</div>');

  assert.match(html, /<div>x<\/div>/);
  assert.doesNotMatch(html, /rightish/);
});

test('never activates unsafe markup or its contents', () => {
  const inputs = [
    '<script><img src="x"></script>',
    '<svg><img src="x"></svg>',
    '<form><img src="x"></form>',
    '<iframe><img src="x"></iframe>',
    '<custom-box><img src="x"></custom-box>',
  ];

  for (const src of inputs) {
    const html = render(src);
    assert.doesNotMatch(html, /<(?:script|svg|form|iframe|custom-box|img)\b/i, src);
    assert.match(html, /&lt;/, src);
  }
});

test('does not let rejected void elements swallow later Markdown', () => {
  const html = render('<link rel="stylesheet" href="x.css">\n<meta name="x" content="y">\n\n# After');

  assert.doesNotMatch(html, /<(?:link|meta)\b/i);
  assert.match(html, /<h2>After<\/h2>$/);
  assert.match(html, /&lt;link/);
  assert.match(html, /&lt;meta/);
});

test('keeps a rejected element inert across lines', () => {
  const calls = [];
  const html = render(
    '<script>\n<img src="./hidden.png">\n</script>\n\n<img src="./visible.png">',
    (path) => {
      calls.push(path);
      return '/api/image?path=' + encodeURIComponent(path);
    },
  );

  assert.deepEqual(calls, ['/workspace/docs/visible.png']);
  assert.doesNotMatch(html, /src="[^"]*hidden\.png/);
  assert.match(html, /src="\/api\/image\?path=[^"]*visible\.png/);
  assert.match(html, /&lt;script&gt;/);
});

test('keeps rejected elements inert inside raw tables and lists', () => {
  const calls = [];
  const src =
    '<table>\n<script>\n<img src="./hidden-table.png">\n</script>\n</table>\n\n' +
    '- <script>\n- <img src="./hidden-list.png">';
  const html = render(src, (path) => {
    calls.push(path);
    return '/api/image?path=' + encodeURIComponent(path);
  });

  assert.deepEqual(calls, []);
  assert.doesNotMatch(html, /<img\b/);
});

test('does not parse allowed tags out of comments or declarations', () => {
  let calls = 0;
  const html = render(
    '<!-- <img src="./comment.png"> -->\n' +
      '<![CDATA[<img src="./cdata.png">]]>\n' +
      '<?xml <img src="./pi.png"> ?>',
    () => {
      calls++;
      return '/must-not-run';
    },
  );

  assert.equal(calls, 0);
  assert.doesNotMatch(html, /<img\b/);
  assert.match(html, /comment\.png/);
  assert.match(html, /cdata\.png/);
  assert.match(html, /pi\.png/);
});

test('keeps markup inside fenced and inline code as text', () => {
  const fenced = render('```html\n<img src="x">\n```');
  const inline = render('`<img src="x">`');

  assert.doesNotMatch(fenced, /<img\b/);
  assert.match(fenced, /&lt;img src=&quot;x&quot;&gt;/);
  assert.doesNotMatch(inline, /<img\b/);
  assert.match(inline, /<code>&lt;img src=&quot;x&quot;&gt;<\/code>/);
});

test('keeps the existing code block chrome and literal inline-code entities', () => {
  const fenced = render('```js\n<img src="x">\n```');
  const inline = render('`&lt;`');

  assert.match(fenced, /class="code-block-inner"/);
  assert.match(fenced, /data-hl-lang="js"/);
  assert.match(fenced, /data-copy/);
  assert.match(inline, /<code>&amp;lt;<\/code>/);
});

test('keeps only allowed attributes and escapes their values', () => {
  const html = render(
    `<IMG SRC='docs/a.PNG' ONERROR="pwn()" STYLE="color:red" CLASS="x" ID="i" DATA-X="1" ALT='a > "b"'>`,
  );

  assert.match(html, /<img /);
  assert.match(html, /alt="a &gt; &quot;b&quot;"/);
  assert.doesNotMatch(html, /\sonerror=|\sstyle=|\sclass=|\sid=|\sdata-x=/i);
});

test('allows only safe absolute links and generates fixed link attributes', () => {
  const html = render(
    '<a href="https://example.com/?a=1&b=2" title="safe">ok</a>\n\n' +
      '<a href="javascript:alert(1)">bad</a>\n\n' +
      '<a href="docs/local.md">local</a>',
  );

  assert.match(
    html,
    /<a href="https:\/\/example\.com\/\?a=1&amp;b=2" title="safe" target="_blank" rel="noopener noreferrer">ok<\/a>/,
  );
  assert.doesNotMatch(html, /href="javascript:/i);
  assert.doesNotMatch(html, /href="docs\/local\.md"/);
  assert.match(html, />bad<\/a>/);
  assert.match(html, />local<\/a>/);
});

test('resolves supported images inside registered workspace roots', () => {
  assert.equal(previewImagePath('./img/a.png', { fromPath, roots }), '/workspace/docs/img/a.png');
  assert.equal(previewImagePath('../img/a.png', { fromPath, roots }), '/workspace/img/a.png');
  assert.equal(previewImagePath('/workspace/assets/my%20img.avif', { fromPath, roots }), '/workspace/assets/my img.avif');
  assert.equal(
    previewImagePath('/other/icon.svg', { fromPath, roots: ['/workspace', '/other'] }),
    '/other/icon.svg',
  );
});

test('rejects unsafe or unsupported image sources before building URLs', () => {
  const invalid = [
    '../../outside.png',
    '/workspace-other/a.png',
    '//example.com/a.png',
    'https://example.com/a.png',
    'data:image/png;base64,AAAA',
    'javascript:alert(1)',
    'java%73cript:alert(1).png',
    'file:///workspace/a.png',
    'img/a.png?x=1',
    'img/a.png#x',
    'img/a.txt',
    '',
  ];

  for (const src of invalid) {
    assert.equal(previewImagePath(src, { fromPath, roots }), null, src);
  }

  let calls = 0;
  const html = render('<img src="../../outside.png" alt="blocked image">', () => {
    calls++;
    return '/must-not-run';
  });
  assert.equal(calls, 0);
  assert.doesNotMatch(html, /<img\b/);
  assert.match(html, /blocked image/);
});

test('encodes the validated absolute image path through the injected URL shape', () => {
  const html = render('<img src="../assets/my picture.png" alt="photo">');
  const encoded = encodeURIComponent('/workspace/assets/my picture.png');

  assert.match(html, new RegExp(`src="/base/api/image\\?path=${encoded.replace(/[.*+?^${}()|[\\]\\]/g, '\\$&')}"`));
});

test('preserves the established Markdown subset outside raw HTML', () => {
  const html = render(
    '- one\n- two\n\n> quoted\n\n| A | B |\n| :--- | ---: |\n| x | y |',
  );

  assert.match(html, /<ul><li>one<\/li><li>two<\/li><\/ul>/);
  assert.match(html, /<blockquote><p>quoted<\/p><\/blockquote>/);
  assert.match(html, /<th style="text-align:left">A<\/th>/);
  assert.match(html, /<th style="text-align:right">B<\/th>/);
});

test('does not let a closed raw table swallow the following paragraph', () => {
  const html = render('<table><tr><td>A</td></tr></table>\n\nAfter table');

  assert.match(html, /<div class="table-wrap"><table>.*<\/table><\/div>/);
  assert.match(html, /<p>After table<\/p>$/);
});

test('keeps raw pre content literal while preserving allowed inline tags', () => {
  const html = render('<pre><code>\n**not bold**\n</code></pre>');

  assert.match(html, /<pre><code>\n\*\*not bold\*\*\n<\/code><\/pre>$/);
  assert.doesNotMatch(html, /<strong>/);
});

test('keeps the existing chat Markdown security boundary unchanged', () => {
  const html = renderMarkdown('<img src=x onerror=pwn()><script>x</script>');

  assert.equal(
    html,
    '<p>&lt;img src=x onerror=pwn()&gt;&lt;script&gt;x&lt;/script&gt;</p>',
  );
});

test('uses the existing Markdown renderer unchanged when no raw HTML is present', () => {
  const source = '- [x] done\n\n```js\nconst x = 1\n```';

  assert.equal(render(source), renderMarkdown(source));
});

test('renders the repository README images and raw tables in fallback mode', () => {
  const source = readFileSync(new URL('../README.md', import.meta.url), 'utf8');
  const calls = [];
  const html = renderMarkdownPreview(source, {
    fromPath: '/workspace/README.md',
    roots: ['/workspace'],
    imageURL: (path) => {
      calls.push(path);
      return '/api/image?path=' + encodeURIComponent(path);
    },
  });

  assert.ok(calls.includes('/workspace/docs/assets/readme/hero-workbench.webp'));
  assert.match(html, /<div class="table-wrap"><table>/);
  assert.doesNotMatch(html, /&lt;table/);
});
