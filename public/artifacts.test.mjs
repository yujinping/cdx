import test from 'node:test';
import assert from 'node:assert/strict';

import {
  normalizeArtifactPath, collectArtifacts, previewKindOf,
  artifactCandidates, findArtifactSpans,
} from './artifacts.js';

/* ------------------------------------------------ normalizeArtifactPath */

test('normalizeArtifactPath：相对路径拼 cwd，非法输入返回 null', () => {
  assert.deepEqual(normalizeArtifactPath('docs/spec.md', '/Users/me/proj'), {
    abs: '/Users/me/proj/docs/spec.md',
    rel: 'docs/spec.md',
    base: 'spec.md',
    outside: false,
  });
  // 绝对路径在 cwd 内保留并算出 rel
  assert.deepEqual(normalizeArtifactPath('/Users/me/proj/src/a.ts', '/Users/me/proj'), {
    abs: '/Users/me/proj/src/a.ts',
    rel: 'src/a.ts',
    base: 'a.ts',
    outside: false,
  });
  // 空 / 含 \0 / 超长 / 非字符串
  assert.equal(normalizeArtifactPath('', '/proj'), null);
  assert.equal(normalizeArtifactPath('   ', '/proj'), null);
  assert.equal(normalizeArtifactPath('a\0b.md', '/proj'), null);
  assert.equal(normalizeArtifactPath('a'.repeat(5000), '/proj'), null);
  assert.equal(normalizeArtifactPath(null, '/proj'), null);
  assert.equal(normalizeArtifactPath(42, '/proj'), null);
});

test('normalizeArtifactPath：file://、URL 解码、. / .. 折叠', () => {
  assert.deepEqual(normalizeArtifactPath('file:///Users/me/proj/docs/a%20b.md', '/Users/me/proj'), {
    abs: '/Users/me/proj/docs/a b.md',
    rel: 'docs/a b.md',
    base: 'a b.md',
    outside: false,
  });
  assert.equal(normalizeArtifactPath('docs/../src/./x.ts', '/Users/me/proj').rel, 'src/x.ts');
  // 解码失败保留原文，不抛异常
  assert.equal(normalizeArtifactPath('docs/100%.md', '/proj').base, '100%.md');
});

test('normalizeArtifactPath：cwd 为空 / 路径在 cwd 外标记 outside', () => {
  const noCwd = normalizeArtifactPath('docs/spec.md', '');
  assert.equal(noCwd.abs, 'docs/spec.md');
  assert.equal(noCwd.outside, true);

  const out = normalizeArtifactPath('/Users/me/other/x.md', '/Users/me/proj');
  assert.equal(out.abs, '/Users/me/other/x.md');
  assert.equal(out.rel, '../other/x.md');
  assert.equal(out.outside, true);

  // 前缀相似但不是父目录（proj vs projection）
  const sibling = normalizeArtifactPath('/Users/me/projection/x.md', '/Users/me/proj');
  assert.equal(sibling.rel, '../projection/x.md');
  assert.equal(sibling.outside, true);
});

test('normalizeArtifactPath：Windows 盘符 file:///C:/x', () => {
  assert.deepEqual(normalizeArtifactPath('file:///C:/work/proj/auth.ts', 'C:\\work\\proj'), {
    abs: 'C:/work/proj/auth.ts',
    rel: 'auth.ts',
    base: 'auth.ts',
    outside: false,
  });
  assert.equal(normalizeArtifactPath('C:\\work\\other\\a.md', 'C:\\work\\proj').rel, '../other/a.md');
});

/* ------------------------------------------------ collectArtifacts */

test('collectArtifacts：只收 add，update 不加入，delete 移除，imageGeneration.path 计入', () => {
  const items = [
    { _turnId: 't1', type: 'userMessage' },
    {
      _turnId: 't1', type: 'fileChange',
      changes: [
        { path: 'docs/add.md', kind: 'add' },
        { path: 'docs/upd.md', kind: 'update' },
        { path: 'docs/gone.md', kind: 'added' },
        { path: 'docs/add.md', kind: 'add' }, // 同轮重复 add 去重
        { path: 'docs/bad\0.md', kind: 'add' }, // 非法路径忽略
        { path: '', kind: 'add' },
      ],
    },
    { _turnId: 't1', type: 'fileChange', changes: [{ path: 'docs/gone.md', kind: 'delete' }] },
    { _turnId: 't1', type: 'imageGeneration', path: 'out/pic.png' },
    { _turnId: 't2', type: 'fileChange', changes: [{ path: 'other.md', kind: 'add' }] },
  ];
  const got = collectArtifacts(items, 't1', '/proj');
  assert.deepEqual(got.map((a) => a.rel).sort(), ['docs/add.md', 'out/pic.png']);
  for (const a of got) {
    assert.equal(a.kind, 'add');
    assert.equal(a.outside, false);
    assert.equal(a.abs, '/proj/' + a.rel);
  }
});

test('collectArtifacts：先 delete 后 add 进入；update 不清除已加入项', () => {
  const items = [
    {
      _turnId: 'x', type: 'fileChange',
      changes: [
        { path: 'a.md', kind: 'delete' },
        { path: 'a.md', kind: 'add' },
        { path: 'a.md', kind: 'update' },
        { path: 'b.ts', kind: { type: 'added' } },
        { path: 'b.ts', kind: 'update' },
      ],
    },
  ];
  const got = collectArtifacts(items, 'x', '/proj');
  assert.deepEqual(got.map((a) => a.base).sort(), ['a.md', 'b.ts']);
});

test('collectArtifacts：只收 imageGeneration，imageView 不算新增产物', () => {
  const items = [
    { _turnId: 'i', type: 'imageGeneration', savedPath: 'out/gen.png' },
    { _turnId: 'i', type: 'imageGeneration', saved_path: 'out/legacy.png' },
    { _turnId: 'i', type: 'imageGeneration', path: 'out/gen-path.png' },
    // savedPath 优先于 path
    { _turnId: 'i', type: 'imageGeneration', savedPath: 'out/both-saved.png', path: 'out/both-path.png' },
    // imageView 是查看已有图片，不是产物
    { _turnId: 'i', type: 'imageView', path: 'shots/view.png' },
    // 别处 fileChange 的 delete 不影响已加入的图片
    { _turnId: 'i', type: 'fileChange', changes: [{ path: 'shots/other.png', kind: 'delete' }] },
  ];
  const got = collectArtifacts(items, 'i', '/w');
  assert.deepEqual(
    got.map((a) => a.rel).sort(),
    ['out/both-saved.png', 'out/gen-path.png', 'out/gen.png', 'out/legacy.png'],
  );
  for (const a of got) assert.equal(a.kind, 'add');
});

/* ------------------------------------------------ previewKindOf */

test('previewKindOf：image / markdown / code / text / unknown', () => {
  assert.equal(previewKindOf('/p/a.md'), 'markdown');
  assert.equal(previewKindOf('/p/a.mdx'), 'markdown');
  assert.equal(previewKindOf('/p/a.png'), 'image');
  assert.equal(previewKindOf('/p/a.svg'), 'image');
  assert.equal(previewKindOf('/p/a.ts'), 'code');
  assert.equal(previewKindOf('/p/Makefile'), 'code');
  assert.equal(previewKindOf('/p/Dockerfile'), 'code');
  assert.equal(previewKindOf('/p/a.env'), 'code');
  assert.equal(previewKindOf('/p/notes.txt'), 'text');
  assert.equal(previewKindOf('/p/data.csv'), 'text');
  assert.equal(previewKindOf('/p/a.pdf'), 'unknown');
  assert.equal(previewKindOf('/p/a.zip'), 'unknown');
  assert.equal(previewKindOf('/p/README'), 'unknown');
  assert.equal(previewKindOf(''), 'unknown');
});

/* ------------------------------------------------ artifactCandidates */

test('artifactCandidates：abs / ./rel / rel / base 长度降序', () => {
  const a = normalizeArtifactPath('docs/demo.md', '/proj');
  const cands = artifactCandidates([a]);
  assert.deepEqual(cands.map((c) => c.token), [
    '/proj/docs/demo.md', './docs/demo.md', 'docs/demo.md', 'demo.md',
  ]);
  assert.deepEqual(cands.map((c) => c.kind), ['abs', 'dotrel', 'rel', 'base']);
  assert.equal(cands.length, new Set(cands.map((c) => c.token)).size);
});

test('artifactCandidates：basename 唯一才生成，重名不生成；outside 不生成 rel', () => {
  const arts = [
    normalizeArtifactPath('a/index.ts', '/proj'),
    normalizeArtifactPath('b/index.ts', '/proj'),
    normalizeArtifactPath('docs/demo.md', '/proj'),
  ];
  const cands = artifactCandidates(arts);
  const bases = cands.filter((c) => c.kind === 'base').map((c) => c.token);
  assert.deepEqual(bases, ['demo.md']);
  assert.ok(!cands.some((c) => c.token === 'index.ts'));

  const outside = normalizeArtifactPath('/elsewhere/x.md', '/proj');
  const kinds = artifactCandidates([outside]).map((c) => c.kind);
  assert.ok(!kinds.includes('rel'));
  assert.ok(!kinds.includes('dotrel'));
  assert.ok(kinds.includes('abs'));
});

/* ------------------------------------------------ findArtifactSpans */

function candsOf(...paths) {
  return artifactCandidates(paths.map((p) => normalizeArtifactPath(p, '/proj')));
}

test('findArtifactSpans：边界 myspec.md / spec.md.bak / old/spec.md 不误链', () => {
  const cands = candsOf('docs/spec.md');
  const text = 'myspec.md 和 spec.md.bak 以及 old/spec.md 还有 spec.md';
  const spans = findArtifactSpans(text, cands);
  assert.equal(spans.length, 1);
  assert.equal(spans[0].token, 'spec.md');
  assert.equal(text.slice(spans[0].start, spans[0].end), 'spec.md');
  assert.equal(spans[0].start, text.lastIndexOf('spec.md'));
});

test('findArtifactSpans：:line 捕获行号，链接覆盖到行号', () => {
  const cands = candsOf('docs/spec.md');
  const text = '见 docs/spec.md:12，另见 spec.md:7。';
  const spans = findArtifactSpans(text, cands);
  assert.deepEqual(spans.map((s) => s.line), [12, 7]);
  assert.equal(text.slice(spans[0].start, spans[0].end), 'docs/spec.md:12');
  assert.equal(text.slice(spans[1].start, spans[1].end), 'spec.md:7');
  // 行号超过 6 位不算行号，只链文件名
  const long = findArtifactSpans('spec.md:1234567', cands);
  assert.equal(long.length, 1);
  assert.equal(long[0].line, null);
  assert.equal(long[0].end - long[0].start, 'spec.md'.length);
});

test('findArtifactSpans：最长优先、多次出现全部返回且互不重叠', () => {
  const cands = candsOf('docs/spec.md');
  const text = './docs/spec.md、docs/spec.md、/proj/docs/spec.md';
  const spans = findArtifactSpans(text, cands);
  assert.deepEqual(spans.map((s) => s.token), ['./docs/spec.md', 'docs/spec.md', '/proj/docs/spec.md']);
  for (let i = 1; i < spans.length; i++) assert.ok(spans[i].start >= spans[i - 1].end);
  // 同一 token 重复出现两次
  assert.equal(findArtifactSpans('docs/spec.md 与 docs/spec.md', cands).length, 2);
});

test('findArtifactSpans：中文边界命中', () => {
  const cands = candsOf('spec.md');
  const text = '已生成`spec.md`文件';
  const spans = findArtifactSpans(text, cands);
  assert.equal(spans.length, 1);
  assert.equal(text.slice(spans[0].start, spans[0].end), 'spec.md');
  assert.equal(spans[0].start, text.indexOf('spec.md'));
});

test('findArtifactSpans：空输入与纯文本无命中', () => {
  const cands = candsOf('spec.md');
  assert.deepEqual(findArtifactSpans('', cands), []);
  assert.deepEqual(findArtifactSpans('nothing here', cands), []);
  assert.deepEqual(findArtifactSpans('spec.md', []), []);
});
