import test from 'node:test';
import assert from 'node:assert/strict';
import { shouldKeepTitle } from './titlepolicy.js';

test('整条消息只是批准或继续时保留已有标题', () => {
  for (const text of ['批准', '  继续！', 'OK。', 'Please go ahead', '确认…']) {
    assert.equal(shouldKeepTitle({ text }), true, text);
  }
});

test('短词后还有主题、代码或引用时仍更新标题', () => {
  for (const text of ['继续完成登录功能', '批准这个方案，但保留现有接口', '继续\n```js\nrun()\n```', '> 批准']) {
    assert.equal(shouldKeepTitle({ text }), false, text);
  }
});

test('附件不属于简单文本指令，关闭设置也不拦截', () => {
  assert.equal(shouldKeepTitle({ text: '继续', hasAttachments: true }), false);
  assert.equal(shouldKeepTitle({ text: '继续', enabled: false }), false);
});

test('只用完整精确匹配，不把包含短词的普通词当作指令', () => {
  assert.equal(shouldKeepTitle({ text: '未批准' }), false);
  assert.equal(shouldKeepTitle({ text: 'disapprove' }), false);
});
