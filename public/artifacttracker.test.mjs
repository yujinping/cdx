import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { createArtifactTracker } from './artifacttracker.js';

const snap = (entries) => new Map(entries);

test('工具完成后的快照只加入相对基线新增或变化的文件', () => {
  const tracker = createArtifactTracker();
  const token = tracker.start({ threadId: 't1', turnId: 'turn1', cwd: '/w', baseline: snap([['old.js', ' M'], ['same.md', '?']]) });
  assert.equal(tracker.apply(token, snap([['old.js', ' M'], ['same.md', '?'], ['new.html', '?']])), true);
  assert.deepEqual(tracker.list('turn1').map((a) => a.rel), ['new.html']);
  tracker.apply(token, snap([['old.js', 'MM'], ['same.md', '?'], ['new.html', '?']]));
  assert.deepEqual(tracker.list('turn1').map((a) => a.rel).sort(), ['new.html', 'old.js']);
});

test('改回基线会移除只有 Git 来源的项，删除文件永远不列出', () => {
  const tracker = createArtifactTracker();
  const token = tracker.start({ threadId: 't1', turnId: 'turn1', cwd: '/w', baseline: snap([['a.md', ' M']]) });
  tracker.apply(token, snap([['a.md', 'MM'], ['gone.md', '.D'], ['new.js', '?']]));
  assert.deepEqual(tracker.list('turn1').map((a) => a.rel), ['a.md', 'new.js']);
  tracker.apply(token, snap([['a.md', ' M']]));
  assert.deepEqual(tracker.list('turn1'), []);
});

test('结束成功替换运行结果，结束失败不清空已确认结果', () => {
  const tracker = createArtifactTracker();
  const token = tracker.start({ threadId: 't1', turnId: 'turn1', cwd: '/w', baseline: snap([]) });
  tracker.apply(token, snap([['a.js', '?']]));
  assert.equal(tracker.finish(token, null), false);
  assert.deepEqual(tracker.list('turn1').map((a) => a.rel), ['a.js']);
  assert.equal(tracker.finish(token, snap([['b.js', '?']])), true);
  assert.deepEqual(tracker.list('turn1').map((a) => a.rel), ['b.js']);
});

test('切会话或新回合后旧令牌不能写入新结果', () => {
  const tracker = createArtifactTracker();
  const old = tracker.start({ threadId: 't1', turnId: 'turn1', cwd: '/w', baseline: snap([]) });
  const current = tracker.start({ threadId: 't2', turnId: 'turn2', cwd: '/x', baseline: snap([]) });
  assert.equal(tracker.apply(old, snap([['late.js', '?']])), false);
  assert.equal(tracker.apply(current, snap([['now.js', '?']])), true);
  assert.deepEqual(tracker.list('turn1'), []);
  assert.deepEqual(tracker.list('turn2').map((a) => a.rel), ['now.js']);
});

test('没有基线时不根据当前状态伪造 Git 产物', () => {
  const tracker = createArtifactTracker();
  const token = tracker.start({ threadId: 't1', turnId: 'turn1', cwd: '/w', baseline: null });
  assert.equal(tracker.apply(token, snap([['a.js', '?']])), false);
  assert.deepEqual(tracker.list('turn1'), []);
});

test('app 只在工具完成和恢复可见时刷新，不创建轮询定时器', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  assert.doesNotMatch(js, /setInterval\([^\n]*Artifact/);
  assert.match(js, /item\/completed[\s\S]*scheduleArtifactGitRefresh\(\)/);
  assert.match(js, /visibilitychange[\s\S]*scheduleArtifactGitRefresh\(\)/);
  assert.match(js, /const baseline = await readGitSnapshot[\s\S]*rpc\('turn\/start'/);
});
