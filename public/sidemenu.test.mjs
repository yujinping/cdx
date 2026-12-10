import test from 'node:test';
import assert from 'node:assert/strict';

import { menuHtml, sortThreads } from './sidemenu.js';

const tagOf = (html, attr) => (html.match(new RegExp(`<button[^>]*${attr}[^>]*>`)) || [''])[0];

test('菜单：两组单选，每组只有一个勾选，动作项齐全', () => {
  const html = menuHtml({ sort: 'updated', archived: false });
  assert.equal((html.match(/role="menuitemradio"/g) || []).length, 4);
  assert.equal((html.match(/aria-checked="true"/g) || []).length, 2);

  assert.match(tagOf(html, 'data-value="updated"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="name"'), /aria-checked="false"/);
  assert.match(tagOf(html, 'data-value="hide"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="only"'), /aria-checked="false"/);

  // 分组标题 + 分隔线
  assert.match(html, /排序方式/);
  assert.match(html, /筛选会话/);
  assert.equal((html.match(/ws-menu-sep/g) || []).length, 2);

  // 动作：添加工作目录、刷新会话
  const add = tagOf(html, 'data-act="add-ws"');
  const refresh = tagOf(html, 'data-act="refresh"');
  assert.match(add, /role="menuitem"/);
  assert.match(refresh, /role="menuitem"/);
  assert.match(html, /添加工作目录/);
  assert.match(html, /刷新会话/);

  // 每行左侧都有图标
  assert.equal((html.match(/class="ws-menu-ico"/g) || []).length, 6);
  assert.equal((html.match(/<svg/g) || []).length, 6);
});

test('菜单：按名称 + 仅显示已归档时勾选跟着走', () => {
  const html = menuHtml({ sort: 'name', archived: true });
  assert.match(tagOf(html, 'data-value="name"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="updated"'), /aria-checked="false"/);
  assert.match(tagOf(html, 'data-value="only"'), /aria-checked="true"/);
  assert.match(tagOf(html, 'data-value="hide"'), /aria-checked="false"/);
  assert.equal((html.match(/aria-checked="true"/g) || []).length, 2);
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
