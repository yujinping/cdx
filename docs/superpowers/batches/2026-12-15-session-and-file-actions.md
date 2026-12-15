# 批次：会话显示与文件选区操作

> 模式：无人值守
> 批准：2026-12-15 13:05 CST — 用户批准执行；本批次内所有 spec 视为已批准，不再逐条确认
> 失败策略：审批后跳过继续，连续 2 个失败整批停机
> 提交策略：审批后每任务一个 commit（conventional commit，中文正文），不推送
> 可写范围：public/**、internal/web/**、docs/usage.md、docs/superpowers/specs/**
> 禁写：AGENTS.md、go.mod、go.sum、CHANGELOG.md、RELEASE_NOTES.md、internal/version/version.go、.github/**

## 任务表

| ID | 交付 | 依据 | 依赖 | 人工 |
| --- | --- | --- | --- | --- |
| B1 | 实现 | specs/2026-12-15-session-list-newest-first.md | | |
| B2 | 实现 | specs/2026-12-15-session-title-short-command.md | | |
| B3 | 实现 | specs/2026-12-15-conversation-selection-copy.md | | |
| B4 | 实现 | specs/2026-12-15-file-tab-context-menu.md | | |
| B5 | 实现 | specs/2026-12-15-source-selection-reference.md | | |

## 批次级约束

- 每任务开始前记 `git status --short` 基线；保留并避开基线已有未提交改动
- 每任务结束只留下本任务所有权内的变更；共享 `public/app.js` 的任务串行
- 歧义按最保守解释执行并记 Ruling，不提问
- 不新增第三方依赖
- TDD：先写失败测试，再写最小实现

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
| B1 | done | 会话排序与合并统一，当前排序模式始终生效 |
| B2 | done | 短指令标题保护与持久化开关完成 |
| B3 | done | 会话选区复制、引用右键菜单完成 |
| B4 | done | 文件标签复用文件树菜单完成 |
| B5 | done | 源码选区复制与带行号引用完成 |

### Ruling

1. 基线包含上一批未提交改动，且与本批共享 `public/app.js` 等文件；为遵守“保留并避开基线已有未提交改动”，本批未创建提交。未推送、未安装、未重启。
2. 新增纯函数模块 `threadorder.js`、`titlepolicy.js`、`selectionmenu.js`、`sourceref.js` 承载规则与测试；工作区排序显式传入当前模式，不依赖默认值。
3. 标签菜单和源码引用的相对路径含 `..` 时按最保守解释拒绝；工作区外源码选区仅提供复制。
4. 源码右键监听使用捕获阶段，避免 CodeMirror 吞掉应用菜单；会话选区与源码选区均在菜单打开时保存快照。
5. 文件标签测试按 spec 验收命令命名为 `public/tab-menu.test.mjs`。

### 待人工事项

1. 在真实浏览器中验证会话选区、CodeMirror 与纯文本大文件的右键菜单，以及剪贴板成功/拒绝路径。
2. 在真实文件标签中验证菜单项与文件树一致、右键不切换标签、关闭按钮不触发菜单，以及键盘菜单入口。
3. 验证实际新建会话和列表刷新时的“最近更新 / 按标题”顺序。
4. 验证标题保护开关在刷新和多个浏览器标签页间的持久化与同步。

自动化校验：`node --test public/*.test.mjs`（267 passed）、`go test ./...`、`go vet ./...`、`go build ./...`、`git diff --check`、变更 JS 的 `node --check` 均通过。执行明细见 `.superpowers/sdd/2026-12-15-session-and-file-actions/`。
