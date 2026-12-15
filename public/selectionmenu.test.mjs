import test from 'node:test';
import assert from 'node:assert/strict';
import { selectionMenuItems, selectionSnapshot } from './selectionmenu.js';

const root = { contains: (node) => node.inside !== false };
const element = { inside: true, closest: () => null };
const textNode = (parentElement = element) => ({ nodeType: 3, parentElement, inside: true });

function range(text, start = textNode(), end = start) {
  return {
    collapsed: text.length === 0,
    commonAncestorContainer: root,
    startContainer: start,
    endContainer: end,
    toString: () => text,
  };
}

test('会话正文里的非空选区会冻结菜单打开时的原文字', () => {
  assert.deepEqual(selectionSnapshot(range('第一行\n第二行'), root), {
    text: '第一行\n第二行',
  });
  assert.equal(selectionSnapshot(range(''), root), null);
});

test('横跨到正文外或包含操作控件时不显示选区菜单', () => {
  assert.equal(selectionSnapshot(range('外面', textNode({ closest: () => null, inside: true })), { contains: () => false }), null);
  const control = { closest: (selector) => selector.includes('button') ? control : null };
  assert.equal(selectionSnapshot(range('按钮', textNode(control)), root), null);
});

test('菜单按复制、引用排列，并把同一份快照交给各自动作', () => {
  const calls = [];
  const items = selectionMenuItems({ text: '选中文字' }, {
    copy: (text) => calls.push(['copy', text]),
    quote: (text) => calls.push(['quote', text]),
  });
  assert.deepEqual(items.map((item) => item.label), ['复制', '引用']);
  items[0].action();
  items[1].action();
  assert.deepEqual(calls, [['copy', '选中文字'], ['quote', '选中文字']]);
});

test('复制与引用一次只执行各自的动作', () => {
  let copied = 0;
  let quoted = 0;
  const items = selectionMenuItems({ text: '文字' }, {
    copy: () => { copied++; },
    quote: () => { quoted++; },
  });
  items[1].action();
  assert.deepEqual([copied, quoted], [0, 1]);
});
