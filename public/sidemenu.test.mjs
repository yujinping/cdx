import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

import { menuHtml, sortThreads } from './sidemenu.js';

const tagOf = (html, attr) => (html.match(new RegExp(`<button[^>]*${attr}[^>]*>`)) || [''])[0];

test('菜单：显示、上限、排序和筛选分组，只保留刷新动作', () => {
  const html = menuHtml({ sort: 'updated', archived: false });
  assert.equal((html.match(/role="menuitemradio"/g) || []).length, 7);
  assert.equal((html.match(/role="menuitemcheckbox"/g) || []).length, 0);
  assert.equal((html.match(/aria-checked="true"/g) || []).length, 3);

  // 默认按工作区树
  assert.match(tagOf(html, 'data-value="tree"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="workspace"'), /aria-checked="false"/);
  assert.match(tagOf(html, 'data-value="attention"'), /aria-checked="false"/);
  assert.match(html, /显示方式/);
  assert.match(html, /按工作区树/);
  assert.match(html, /按工作区/);
  assert.match(html, /关注/);

  assert.match(tagOf(html, 'data-value="updated"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="name"'), /aria-checked="false"/);
  assert.match(tagOf(html, 'data-value="hide"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="only"'), /aria-checked="false"/);

  // 分组标题 + 分隔线
  assert.match(html, /排序方式/);
  assert.match(html, /每个工作区会话上限/);
  assert.match(tagOf(html, 'data-act="session-limit-open"'), /aria-haspopup="menu"/);
  assert.doesNotMatch(html, /data-act="session-limit-count"/);
  assert.match(html, /筛选会话/);
  assert.equal((html.match(/ws-menu-sep/g) || []).length, 4);

  // 动作：刷新会话；添加目录由工作区标题右侧的独立按钮负责
  const refresh = tagOf(html, 'data-act="refresh"');
  assert.match(refresh, /role="menuitem"/);
  assert.doesNotMatch(html, /data-act="add-ws"|添加工作目录/);
  assert.match(html, /刷新会话/);

  // 每行左侧都有图标
  assert.equal((html.match(/class="ws-menu-(?:ico|num)"/g) || []).length, 9);
  assert.equal((html.match(/<svg/g) || []).length, 9);
});

test('菜单：会话上限默认关闭时只保留一行启用入口', () => {
  const html = menuHtml();
  const entry = tagOf(html, 'data-act="session-limit-open"');
  assert.match(entry, /role="menuitem"/);
  assert.match(entry, /aria-haspopup="menu"/);
  assert.match(html, /启用上限/);
  assert.doesNotMatch(html, /已启用 ·|data-act="session-limit-count"|关闭上限/);
});

test('菜单：启用后在入口直接显示当前数量，仍不展开数字选项', () => {
  const html = menuHtml({ sessionLimit: { enabled: true, count: 15 } });
  assert.match(html, /已启用 · 15 条/);
  assert.match(tagOf(html, 'data-act="session-limit-open"'), /aria-haspopup="menu"/);
  assert.doesNotMatch(html, /data-act="session-limit-count"/);
});

test('菜单：打开上限后只显示四个数量与关闭动作', () => {
  const html = menuHtml({
    sessionLimit: { enabled: true, count: 15 },
    sessionLimitPanel: true,
  });
  const counts = [...html.matchAll(/<button[^>]*data-act="session-limit-count"[^>]*>/g)].map((match) => match[0]);
  assert.deepEqual(counts.map((tag) => (tag.match(/data-value="(\d+)"/) || [])[1]), ['5', '10', '15', '20']);
  assert.match(tagOf(html, 'data-value="15"'), /aria-checked="true"/);
  assert.match(html, /data-act="session-limit-disable"[\s\S]*关闭上限/);
  assert.doesNotMatch(html, /data-act="session-limit-open"/);
  assert.doesNotMatch(html, /data-value="3"/);
});

test('菜单：数量面板数字列保持对齐，一级入口带展开标记', () => {
  const css = readFileSync(new URL('./style.css', import.meta.url), 'utf8');
  assert.match(css, /\.ws-menu-num\s*\{[^}]*text-align:\s*center/);
  assert.match(css, /\.ws-menu-more\s*\{[^}]*opacity:/);
});

test('菜单：按工作区模式时勾选按工作区', () => {
  const html = menuHtml({ sort: 'updated', archived: false, view: 'workspace' });
  assert.match(tagOf(html, 'data-value="workspace"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="tree"'), /aria-checked="false"/);
  assert.match(tagOf(html, 'data-value="attention"'), /aria-checked="false"/);
});

test('菜单：关注模式时只勾选关注', () => {
  const html = menuHtml({ sort: 'updated', archived: false, view: 'attention' });
  assert.match(tagOf(html, 'data-value="attention"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="workspace"'), /aria-checked="false"/);
  assert.match(tagOf(html, 'data-value="tree"'), /aria-checked="false"/);
});

test('菜单：按名称 + 仅显示已归档时勾选跟着走', () => {
  const html = menuHtml({ sort: 'name', archived: true });
  assert.match(tagOf(html, 'data-value="name"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="updated"'), /aria-checked="false"/);
  assert.match(tagOf(html, 'data-value="only"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="hide"'), /aria-checked="false"/);
  assert.equal((html.match(/aria-checked="true"/g) || []).length, 3);
});

test('sortThreads：按名称用中文排序，数字按大小', () => {
  const list = [
    { id: 1, name: '测试A' },
    { id: 2, name: 'alpha' },
    { id: 3, preview: 'Beta 任务' },
    { id: 4, name: '版本10' },
    { id: 5, name: '版本2' },
  ];
  const out = sortThreads(list, 'name');
  assert.deepEqual(out.map((t) => t.id), [5, 4, 1, 2, 3]);
  // 不改原数组
  assert.deepEqual(list.map((t) => t.id), [1, 2, 3, 4, 5]);
});

test('sortThreads：最近更新保持服务端顺序，返回副本', () => {
  const list = [{ id: 1 }, { id: 2 }];
  const out = sortThreads(list, 'updated');
  assert.deepEqual(out.map((t) => t.id), [1, 2]);
  assert.notEqual(out, list);
  // 缺省值等价
  assert.deepEqual(sortThreads(list).map((t) => t.id), [1, 2]);
});

test('sortThreads：自定义取标题函数（app 传入 threadLabel）', () => {
  const list = [{ id: 1, custom: 'b' }, { id: 2, custom: 'a' }];
  const out = sortThreads(list, 'name', (t) => t.custom);
  assert.deepEqual(out.map((t) => t.id), [2, 1]);
});
