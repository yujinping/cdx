import test from 'node:test';
import assert from 'node:assert/strict';

import { fmtTokens, pctLabel, usageChoices, resolveStatPick, usageIcon } from './stats.js';

const hit = { label: '87%', input: 98000, cached: 85000, scope: '本轮' };
const ctx = { pct: 42.34, used: 62000, win: 128000 };

test('fmtTokens 缩写与空值', () => {
  assert.equal(fmtTokens(1234567), '1.2M');
  assert.equal(fmtTokens(98000), '98.0k');
  assert.equal(fmtTokens(62000), '62.0k');
  assert.equal(fmtTokens(999), '999');
  assert.equal(fmtTokens(0), '');
  assert.equal(fmtTokens(null), '');
});

test('pctLabel 一位小数，满 100 不带小数', () => {
  assert.equal(pctLabel(42.34), '42.3%');
  assert.equal(pctLabel(74.96), '75.0%');
  assert.equal(pctLabel(100), '100%');
  assert.equal(pctLabel(120), '100%');
});

test('三项都有值：胶囊文字与菜单一行都带具体数值', () => {
  const choices = usageChoices({ tokens: 1234567, hit, ctx });
  assert.equal(choices.length, 3);
  const tok = choices.find((c) => c.value === 'tokens');
  const cache = choices.find((c) => c.value === 'cache');
  const context = choices.find((c) => c.value === 'ctx');
  assert.deepEqual(
    [tok.label, tok.menuLabel, cache.label, cache.menuLabel, context.label, context.menuLabel],
    ['1.2M tok', '累计 tok 1.2M', '缓存命中 87%', '缓存命中 87%', '42.3%', '上下文 42.3%'],
  );
  assert.ok(choices.every((c) => c.available));
  // 菜单一行：名称与数值同一行，不换行。
  assert.ok(choices.every((c) => !c.menuLabel.includes('\n')));
  // 细节口径留在 title 里。
  assert.match(tok.tip, /1,234,567 tokens/);
  assert.match(cache.tip, /本轮输入 98\.0k tokens：缓存 85\.0k \/ 未缓存 13\.0k，命中 87%/);
  assert.match(context.tip, /本轮输入 62\.0k \/ 128\.0k tokens（不含生成输出）/);
});

test('缺项标记不可用，单项也能显示', () => {
  const onlyCtx = usageChoices({ tokens: 0, hit: null, ctx: { pct: 100, used: 128000, win: 128000 } });
  assert.deepEqual(onlyCtx.map((c) => c.available), [false, false, true]);
  assert.equal(onlyCtx[2].label, '100%');
  assert.equal(onlyCtx[2].tone, 'bad');

  const tones = usageChoices({ ctx: { pct: 76, used: 1, win: 2 } })[2].tone;
  assert.equal(tones, 'warn');
  assert.equal(usageChoices({ ctx: { pct: 50, used: 1, win: 2 } })[2].tone, '');
});

test('resolveStatPick：保存值优先、失效降级到第一个可用、全空为空', () => {
  const all = usageChoices({ tokens: 1234, hit, ctx });
  assert.equal(resolveStatPick('ctx', all), 'ctx');
  assert.equal(resolveStatPick('cache', all), 'cache');
  assert.equal(resolveStatPick('nope', all), 'tokens');
  const noCtx = usageChoices({ tokens: 1234, hit, ctx: null });
  assert.equal(resolveStatPick('ctx', noCtx), 'tokens');
  assert.equal(resolveStatPick('', usageChoices({})), '');
});

test('每个选项自带菜单图标：缓存命中用芯片，不是刷新箭头', () => {
  const choices = usageChoices({ tokens: 1234567, hit, ctx });
  assert.ok(choices.every((c) => c.icon.startsWith('<svg')));
  // 缓存命中：芯片图标（内框 + 引脚），避免和「刷新/重试」混淆
  assert.match(choices.find((c) => c.value === 'cache').icon, /<rect x="4\.4"/);
  assert.ok(!choices.find((c) => c.value === 'cache').icon.includes('M13.2 8a5.2'));
  // 上下文：菜单里也是按当前占比填充的环
  assert.match(choices.find((c) => c.value === 'ctx').icon, /stroke-dasharray="42\.3 57\.7"/);
  // 三个图标互不相同
  const icons = choices.map((c) => c.icon);
  assert.equal(new Set(icons).size, 3);
  // 没有值的项不画图标
  assert.equal(usageChoices({}).find((c) => c.value === 'cache').icon, '');
});

test('usageIcon：上下文环形按占比填充，其余各有图标', () => {
  assert.match(usageIcon('ctx', 42.3), /stroke-dasharray="42\.3 57\.7"/);
  assert.match(usageIcon('ctx', 100), /stroke-dasharray="100\.0 0\.0"/);
  assert.match(usageIcon('tokens', 0), /<svg/);
  assert.match(usageIcon('cache', 0), /<svg/);
  assert.equal(usageIcon('', 0), '');
});
