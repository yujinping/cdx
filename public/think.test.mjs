import test from 'node:test';
import assert from 'node:assert/strict';
import { splitThink, hasThinkMarkup, thinkPreview, thinkChars } from './think.js';

test('普通正文原样返回', () => {
  const r = splitThink('普通回答');
  assert.deepEqual(r, { thinking: '', answer: '普通回答', hasThink: false, open: false });
});

test('闭合的 think 块拆出来', () => {
  const r = splitThink('<think>先想想\n再想想</think>最终回答');
  assert.equal(r.thinking, '先想想\n再想想');
  assert.equal(r.answer, '最终回答');
  assert.equal(r.open, false);
  assert.equal(r.hasThink, true);
});

test('未闭合的 think 块标记 open（流式中）', () => {
  const r = splitThink('回答开头\n<think signature="x">正在思考……');
  assert.equal(r.open, true);
  assert.equal(r.thinking, '正在思考……');
  assert.equal(r.answer, '回答开头');
});

test('未闭合时 open=true 且把尾部算作思考', () => {
  const r = splitThink('前言<think>还没想完');
  assert.equal(r.open, true);
  assert.equal(r.thinking, '还没想完');
  assert.equal(r.answer, '前言');
});

test('畸形闭合标签 </thin> 也认', () => {
  const r = splitThink('tag_1</thin>I should verify the claim');
  assert.equal(r.answer, 'tag_1I should verify the claim');
  assert.equal(r.thinking, '');
});

test('多个 think 块按顺序拼接', () => {
  const r = splitThink('甲<think>一</think>乙<think>二</think>丙');
  assert.equal(r.thinking, '一\n\n二');
  assert.equal(r.answer, '甲乙丙');
});

test('hasThinkMarkup 快判', () => {
  assert.equal(hasThinkMarkup('a<think>b'), true);
  assert.equal(hasThinkMarkup('a</thin>'), true);
  assert.equal(hasThinkMarkup('普通文本'), false);
  assert.equal(hasThinkMarkup(null), false);
});

test('thinkPreview 取最后一行并截断', () => {
  assert.equal(thinkPreview('第一行\n第二行'), '第二行');
  assert.equal(thinkPreview('x'.repeat(200)).length, 91);
  assert.equal(thinkPreview(''), '');
});

test('thinkChars 忽略空白', () => {
  assert.equal(thinkChars(' a b\n c '), 3);
  assert.equal(thinkChars(''), 0);
});
