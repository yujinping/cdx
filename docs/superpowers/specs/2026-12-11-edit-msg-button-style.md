# 用户消息「编辑」按钮与「复制」同规格

## 1. 问题

会话区用户消息的「编辑」按钮只挂了 `.mini` 基础样式（14px、2px 6px 内边距），
和 Codex 消息的「复制」按钮（10.5px、1px 6px、hover 出边框底色）不一致，看起来偏大偏重。

## 2. 方案（Ruling）

把 `.edit-msg` 并入 `.copy-msg` 所在的共享规则：

- 基础：`.copy-btn, .copy-card, .copy-msg, .edit-msg` — 10.5px、透明底、6px 圆角、`--muted-2`。
- hover：`--text` + `--border` + `--panel-2`。
- 显隐：`.msg-role .copy-msg, .msg-role .edit-msg` 默认 `opacity: 0`、左距 6px；item hover / 键盘聚焦时显示。
- 删除 `.edit-msg` 原有的独立 opacity / transition 规则（与复制保持一致，不做淡入）。

## 3. 文件级改动

- `public/style.css`
- `public/msgactions.test.mjs`（新增 1 例守规则）
- 本 spec

## 4. 验收标准

1. 用户消息 hover 后「编辑」与 Codex 消息「复制」字号、内边距、边框、hover 底色一致。
2. 两按钮都只在 hover / focus 时出现，位置都在角色行右侧 6px。
3. `node --test public/*.test.mjs` 通过。
