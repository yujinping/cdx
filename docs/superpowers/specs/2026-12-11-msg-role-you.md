# 用户消息角色标签改为 YOU

## 1. 需求

会话区用户消息的角色标签「你」改为英文 `You`，与对面的 `Codex` 对应；`.msg-role` 已有
`text-transform: uppercase`，两者都渲染成大写 `YOU` / `CODEX`。

## 2. 改动

- `public/app.js` 用户消息模板 `msg-role">你` → `msg-role">You`（第 5659 行）；相关注释同步。
- `public/msgactions.test.mjs` 增加 1 例守住英文标签、禁止「你」回归。

## 3. 验收标准

1. 用户消息标签显示 `YOU`，Codex 消息仍是 `CODEX`，字号 / 字距 / 颜色不变。
2. `node --test public/*.test.mjs` 通过。
