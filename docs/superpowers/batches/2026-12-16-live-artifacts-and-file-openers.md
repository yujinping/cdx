# 批次：回合中产物与文件直接打开

> 模式：无人值守
> 批准：2026-12-16 — 用户要求“两个 spec 批量处理”，本批次内所有 spec 视为已批准
> 失败策略：跳过继续，连续 2 个失败整批停机
> 提交策略：不提交、不推送
> 可写范围：public/**、internal/web/**、docs/usage.md、docs/security.md
> 禁写：AGENTS.md、go.mod、go.sum、CHANGELOG.md、RELEASE_NOTES.md、internal/version/version.go、.github/**

## 任务表

| ID | 交付 | 依据 | 依赖 | 人工 |
| --- | --- | --- | --- | --- |
| B1 | 实现 | specs/2026-12-16-live-artifacts-during-turn.md | | |
| B2 | 实现 | specs/2026-12-16-file-link-direct-open-and-browser-openers.md | | |

## 批次级约束

- 保留当前工作区已有的无关未提交改动；不清理、不覆盖
- 两项共享前端文件，串行执行
- 歧义按最保守解释处理并记 Ruling，不提问
- 不新增第三方依赖
- 先写失败测试，再写最小实现

## 停机条件

1. 不可逆操作或发版 / 安装 / 重启
2. 基线已红，或无法避开基线未提交改动
3. 某份 spec 推不出可执行验收

## 全局完成定义

1. 任务状态为 done / failed / skipped / blocked
2. `node --test public/*.test.mjs`、`go test ./...`、`go vet ./...`、`go build ./...` 通过
3. 末尾记录状态、Ruling 与待人工事项

## 执行结果

| ID | 状态 | 结果 |
| --- | --- | --- |
| B1 | done | 工具完成后即时刷新 Git 产物并在回合结束时对账；未加入轮询 |
| B2 | done | 文件链接与产物卡片提供直接打开和默认方式选择；HTML 发现系统浏览器并按类型持久化选择 |

### 验证

- `node --test public/*.test.mjs`：376 项通过
- `go test ./...`：通过
- `go vet ./...`：通过
- `go build ./...`：通过
- `node --check public/app.js`：通过
- `git diff --check`：通过

### Ruling

- 两项任务共享前端文件，按 B1 → B2 串行执行。
- 会话中产物只在工具完成、页面恢复可见和回合结束对账时刷新，不按时间或固定间隔轮询。
- 浏览器由服务端发现并用不透明 ID 表示；客户端不能指定要执行的命令或可执行文件路径。
- 保留工作区原有的无关未提交改动，不清理、不覆盖。

### 待人工

1. 在真实浏览器中用鼠标、触摸和键盘检查文件链接、产物卡片的“直接打开”和“选择默认方式”控件。
2. 在回合执行中运行一条会创建文件的命令，确认命令完成后产物 Tab 在回答结束前出现。
3. 在至少安装两种浏览器的机器上切换系统默认浏览器与文件类型默认浏览器，确认带相邻 CSS 的本地 HTML 文件由所选浏览器打开。
