import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');
const between = (src, start, end) => {
  const a = src.indexOf(start);
  assert.ok(a >= 0, `缺少：${start}`);
  const b = src.indexOf(end, a + start.length);
  assert.ok(b > a, `缺少结束标记：${end}`);
  return src.slice(a, b);
};

// E2E 基线缺陷 D-01：/api/respond 只读 body.result / body.error，
// 之前把 decision 等字段平铺在顶层 → 服务端收到空 result → 审批全部按拒绝处理。
test('respond() 把载荷包进 result，JSON-RPC error 走 error', async () => {
  const js = await read('app.js');
  const fn = between(js, 'async function respond(', '/* ------------------------------------------------------------------ fatal */');
  assert.match(fn, /result:\s*payload/, 'payload 必须放进 result');
  assert.match(fn, /error:\s*payload\.error|payload\.error/, 'error 载荷必须走 error 字段');
  assert.match(fn, /api\('\/api\/respond',\s*\{[^}]*id/);
  assert.doesNotMatch(fn, /\.\.\.payload[,}]/, '不能把 payload 平铺在顶层');
});

// E2E 基线缺陷 D-02：handleGitCheckout 只读 query 里的 cwd，
// 之前把 cwd 放 body → 分支切换在守护进程默认目录执行。
test('checkoutBranch() 的 cwd 走 query', async () => {
  const js = await read('app.js');
  const fn = between(js, 'async function checkoutBranch(', '/* ------------------------------------------------------------- 改动查看器 */');
  assert.match(fn, /\/api\/git\/checkout\?cwd='\s*\+\s*encodeURIComponent\(state\.cwd\)/);
  assert.match(fn, /branch:\s*name/);
  assert.doesNotMatch(fn, /\/api\/git\/checkout',\s*\{\s*cwd:/, 'cwd 不能只在 body');
});
