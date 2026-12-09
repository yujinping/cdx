import test from 'node:test';
import assert from 'node:assert/strict';

import { transcriptHtml, transcriptStats, finalAnswer, finalAnswerItem } from './agentview.js';

test('userMessage 渲染为任务块并转义', () => {
  const { html } = transcriptHtml([{ type: 'userMessage', content: [{ type: 'text', text: '<b>统计</b>目录' }] }]);
  assert.match(html, /av-msg user/);
  assert.match(html, /&lt;b&gt;统计&lt;\/b&gt;目录/);
  assert.ok(!html.includes('<b>统计'));
});

test('reasoning 折叠展示字数', () => {
  const { html, counts } = transcriptHtml([{ type: 'reasoning', summary: [], content: ['想一想'] }]);
  assert.match(html, /思考过程 · 3 字/);
  assert.match(html, /<details/);
  assert.equal(counts.reasoning, 1);
});

test('agentMessage 含 think 标签时拆成思考 + 回答', () => {
  const { html } = transcriptHtml([{ type: 'agentMessage', text: '<think>思考</think>最终答复' }]);
  assert.match(html, /av-think/);
  assert.match(html, /最终答复/);
  assert.ok(!html.includes('&lt;think'));
});

test('commandExecution 带状态、退出码与输出', () => {
  const { html } = transcriptHtml([{
    type: 'commandExecution', command: ['/bin/zsh', '-lc', 'ls -1a'], status: 'completed',
    aggregatedOutput: 'a\nb\n', exitCode: 0, durationMs: 320,
  }]);
  assert.match(html, /ls -1a/);
  assert.match(html, /exit 0/);
  assert.match(html, /0.3s/);
  assert.match(html, /av-out/);
});

test('超长命令输出只保留末尾并提示', () => {
  const big = 'x'.repeat(7000) + 'TAIL';
  const { html } = transcriptHtml([{ type: 'commandExecution', command: 'cat big', status: 'completed', aggregatedOutput: big }]);
  assert.match(html, /只显示末尾/);
  assert.ok(html.includes('TAIL'));
  assert.ok(!html.includes('x'.repeat(7000)));
});

test('fileChange 列出文件与 diff', () => {
  const { html } = transcriptHtml([{
    type: 'fileChange', status: 'completed',
    changes: [{ path: 'a.txt', kind: 'update', diff: '--- a\n+++ b\n+hi' }],
  }]);
  assert.match(html, /a\.txt/);
  assert.match(html, /av-diff/);
});

test('工具调用折叠参数，未知类型不渲染原始 JSON', () => {
  const { html } = transcriptHtml([
    { type: 'mcpToolCall', server: 'gh', tool: 'list', status: 'completed', arguments: { a: 1 }, result: { ok: true } },
    { type: 'somethingNew', payload: { secret: 1 } },
  ]);
  assert.match(html, /gh · list/);
  assert.ok(!html.includes('somethingNew'));
  assert.ok(!html.includes('"secret"'));
});

test('finalAnswer 取最后一条非空 agentMessage 的回答', () => {
  const items = [
    { type: 'agentMessage', text: '第一条' },
    { type: 'commandExecution', command: 'ls' },
    { type: 'agentMessage', text: '<think>思考</think>最终结论' },
  ];
  assert.equal(finalAnswer(items), '最终结论');
  assert.equal(finalAnswer([]), '');
});

test('transcriptStats 汇总工作量', () => {
  assert.equal(transcriptStats({ commandExecution: 3, agentMessage: 1 }), '3 条命令 · 1 段回复');
  assert.equal(transcriptStats({}), '');
});

test('finalAnswerItem 返回对应 item，便于正文去重', () => {
  const last = { type: 'agentMessage', text: 'a' };
  const items = [{ type: 'agentMessage', text: 'first' }, last];
  assert.equal(finalAnswerItem(items), last);
  assert.equal(finalAnswerItem([{ type: 'commandExecution', command: 'ls' }]), null);
});
