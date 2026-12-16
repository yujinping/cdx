import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

test('style.css：编辑与复制按钮共用同一套外观规则', async () => {
  const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');
  const base = css.match(/\.copy-btn, \.copy-card, \.copy-msg, \.edit-msg \{([^}]*)\}/);
  assert.ok(base, '编辑按钮缺少与复制按钮共享的基础样式');
  assert.match(base[1], /font-size: 10\.5px/);
  assert.match(base[1], /padding: 1px 6px/);
  const hover = css.match(/\.copy-btn:hover[^{]*\.edit-msg:hover \{[^}]*\}/);
  assert.ok(hover, '编辑按钮缺少共享 hover 样式');
  const opacity = css.match(/\.msg-role \.copy-msg, \.msg-role \.edit-msg \{[^}]*\}/);
  assert.ok(opacity, '编辑按钮缺少与复制一致的 hover 显隐行为');
});

test('消息角色标签使用 You 和 AI（CSS 统一大写）', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  assert.match(js, /class="msg-role">You </);
  assert.doesNotMatch(js, /class="msg-role">你 </);
  assert.match(js, /class="msg-role">AI </);
  assert.doesNotMatch(js, /class="msg-role">Codex </);
});
