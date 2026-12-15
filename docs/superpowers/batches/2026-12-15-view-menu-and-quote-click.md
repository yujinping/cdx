# 批次：清理视图菜单与修复浮动引用

> 模式：无人值守
> 批准：2026-12-15 — 用户批准执行；本批次内所有 spec 视为已批准，不再逐条确认
> 失败策略：跳过继续，连续 2 个失败整批停机
> 提交策略：不提交
> 可写范围：public/**、docs/usage.md、docs/superpowers/**
> 禁写：AGENTS.md、go.mod、go.sum、CHANGELOG.md、RELEASE_NOTES.md、internal/version/version.go、.github/**

## 任务表

| ID | 交付 | 依据 | 依赖 | 人工 |
| --- | --- | --- | --- | --- |
| B1 | 实现 | specs/2026-12-15-remove-view-add-workspace.md | | |
| B2 | 实现 | specs/2026-12-15-fix-quote-popup-event-payload.md | | |

## 批次级约束

- 两项都会修改 `public/app.js`，串行执行
- 不清理或提交基线已有未提交改动
- TDD：先写失败测试，再写最小实现
- 不新增第三方依赖

## 停机条件

1. 不可逆操作或发版 / 安装 / 重启
2. 基线已红
3. 无法在不改动基线已有未提交改动的前提下接入
4. 某份 spec 推不出可执行验收

## 全局完成定义

1. 任务表每行状态属于 done / failed / skipped / blocked
2. `node --test public/*.test.mjs`、`go test ./...`、`go build ./...` 通过
3. 末尾写状态表、Ruling、待人工事项

## 执行结果

### 状态

| ID | 状态 | 结果 |
| --- | --- | --- |
| B1 | done | 视图菜单移除重复的添加工作目录入口 |
| B2 | done | 浮动引用按钮不再把事件对象当作正文 |

### Ruling

1. 删除视图菜单项、专用图标和不可达的菜单点击分支；标题右侧目录加号保持不变。
2. 浮动按钮使用无参数 `applyQuote()`；函数本身遇到非字符串时回退到选区快照，右键引用仍显式传文字。
3. 未提交、未推送、未重启；按用户此前本地测试要求更新安装二进制。

### 待人工事项

1. 打开“视图选项”，确认只保留排序、归档筛选和刷新会话，标题右侧目录加号仍可用。
2. 在会话正文选中中文、英文和跨行文字，点击浮动“引用”，确认插入原文引用而不是 `[object PointerEvent]`，并检查已有草稿、光标和自动增高。

自动化校验：`node --test public/*.test.mjs`（269 passed）、`go test ./...`、`go vet ./...`、`go build ./...`、`git diff --check` 通过。执行明细见 `.superpowers/sdd/2026-12-15-view-menu-and-quote-click/`。
