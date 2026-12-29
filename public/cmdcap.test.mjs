import test from 'node:test';
import assert from 'node:assert/strict';
import {
  COMMAND_OUTPUT_LIMIT, COMMAND_OUTPUT_HEAD, COMMAND_OUTPUT_TRIM_AT,
  trimCommandOutput, appendCommandOutput,
} from './cmdcap.js';

const MARKER = /\n… 已省略 (\d+) 个字符 …\n/;
const SPLIT = /\n… 已省略 \d+ 个字符 …\n/;

test('输出上限常量固定为 1 MiB / 64 KiB / 1.5 MiB', () => {
  assert.equal(COMMAND_OUTPUT_LIMIT, 1 << 20);
  assert.equal(COMMAND_OUTPUT_HEAD, 64 << 10);
  assert.equal(COMMAND_OUTPUT_TRIM_AT, Math.floor(COMMAND_OUTPUT_LIMIT * 1.5));
});

test('未超上限逐字不变', () => {
  const s = 'hello\nworld';
  assert.deepEqual(trimCommandOutput(s), { text: s, omitted: 0 });
  assert.deepEqual(trimCommandOutput(s, { omitted: 3 }), { text: s, omitted: 3 });
  assert.deepEqual(appendCommandOutput('a', 0, 'b'), { text: 'ab', omitted: 0 });
  assert.deepEqual(trimCommandOutput('', { limit: 10, head: 4 }), { text: '', omitted: 0 });
});

test('超过上限保留头尾、总长不超限、带累计省略数', () => {
  const limit = 4096;
  const head = 512;
  const text = 'A'.repeat(head) + 'X'.repeat(100000) + 'Z'.repeat(1000);
  const r = trimCommandOutput(text, { limit, head });
  assert.ok(r.text.length <= limit, `len=${r.text.length}`);
  const m = r.text.match(MARKER);
  assert.ok(m, '应带省略标记');
  assert.equal(Number(m[1]), r.omitted);
  assert.ok(r.text.startsWith('A'.repeat(head)));
  assert.ok(r.text.endsWith('Z'.repeat(1000)));
  const [h, t] = r.text.split(SPLIT);
  assert.equal(r.omitted, text.length - h.length - t.length);
  assert.ok(r.omitted > 0);

  const again = trimCommandOutput(text, { limit, head, omitted: 7 });
  const m2 = again.text.match(MARKER);
  assert.ok(m2);
  assert.equal(Number(m2[1]), again.omitted);
  const [h2, t2] = again.text.split(SPLIT);
  assert.equal(again.omitted, 7 + text.length - h2.length - t2.length);
});

test('切点优先落在换行处', () => {
  const limit = 4096;
  const head = 512;
  // 头部窗口里 400 处有换行
  const text = 'a'.repeat(400) + '\n' + 'b'.repeat(20000) + '\n' + 'c'.repeat(500);
  const r = trimCommandOutput(text, { limit, head });
  const [h, t] = r.text.split(SPLIT);
  assert.ok(h.endsWith('\n'), '头部应在换行后切断');
  assert.ok(h.length <= head + 1 && h.length >= head / 2, `head cut=${h.length}`);
  assert.ok(t.length > 0);
});

test('尾切点优先换行且不拆代理对', () => {
  const limit = 4096;
  const head = 512;
  // 用重复的短行让尾切点附近有换行
  const lines = 'line-0001\nline-0002\nline-0003\n';
  const text = 'h'.repeat(head) + lines.repeat(4000);
  const r = trimCommandOutput(text, { limit, head });
  const [, t] = r.text.split(SPLIT);
  assert.ok(t.startsWith('line-'), `尾部应从完整行开始: ${JSON.stringify(t.slice(0, 20))}`);
  assert.ok(r.text.length <= limit);
  // 全 emoji 文本，头或尾的 raw 切点落在代理对中间时不能留下孤立代理项
  const emoji = '😀'.repeat(3000);
  for (const h of [511, 512, 513]) {
    const e = trimCommandOutput(emoji, { limit: 1024, head: h });
    assert.ok(e.text.length <= 1024);
    assert.doesNotMatch(e.text, /[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/);
    const [, tail] = e.text.split(SPLIT);
    assert.doesNotMatch(tail, /^[\uDC00-\uDFFF]/);
  }
});

test('append 未超 TRIM_AT 直接拼接，超过后压回 LIMIT 且累计省略正确', () => {
  const limit = 1024;
  const head = 128;
  let out = { text: '', omitted: 0 };
  const chunk = 'x'.repeat(200);
  for (let i = 0; i < 6; i++) out = appendCommandOutput(out.text, out.omitted, chunk, { limit, head });
  // 6 * 200 = 1200 <= floor(1024 * 1.5)=1536，未裁剪
  assert.equal(out.text.length, 1200);
  assert.equal(out.omitted, 0);
  out = appendCommandOutput(out.text, out.omitted, chunk, { limit, head });
  out = appendCommandOutput(out.text, out.omitted, chunk, { limit, head });
  // 1600 > 1536 → 裁剪
  assert.ok(out.text.length <= limit, `len=${out.text.length}`);
  assert.ok(out.omitted > 0);
  assert.match(out.text, MARKER);

  let total = 8 * 200;
  for (let i = 0; i < 50; i++) {
    out = appendCommandOutput(out.text, out.omitted, 'y'.repeat(300), { limit, head });
    total += 300;
  }
  assert.ok(out.text.length <= limit, `长期追加仍受上限约束: ${out.text.length}`);
  const m = out.text.match(MARKER);
  assert.ok(m);
  assert.equal(Number(m[1]), out.omitted);
  const kept = out.text.length - m[0].length;
  assert.equal(out.omitted, total - kept, 'omitted 应等于被丢弃的真实字符数（不含旧标记）');
});
