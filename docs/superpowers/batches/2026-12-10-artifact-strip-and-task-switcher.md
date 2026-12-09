# 批次：产物坞（git 候选来源）+ 子智能体任务切换器

> 模式：无人值守
> 失败策略：跳过继续，连续 2 个失败整批停机
> 提交策略：每任务一个 commit（conventional commit，中文正文），只 `git add` 该任务所有权内文件，不推送
> 可写范围：public/**、docs/superpowers/**
> 禁写：AGENTS.md、go.mod、go.sum、CHANGELOG.md、RELEASE_NOTES.md、internal/**、.github/**

> 批准：2026-12-10 — 本批次内所有 spec 视为已批准，不再逐条确认。B2 文末 5 项待确认按「建议」定稿。

## 任务表

| ID | 交付 | 依据 | 依赖 | 人工 |
| --- | --- | --- | --- | --- |
| B1 | 实现 | specs/2026-12-09-artifact-git-sources-and-strip.md | | |
| B2 | 实现 | specs/2026-12-09-subagent-task-switcher.md | | |

## 批次级约束

- 每任务开始前 `git status --short` 记基线；结束时只允许出现本任务所有权内的文件变更
- 工作区现有未提交改动（`AGENTS.md`、`docs/superpowers/batches/**`、两份未跟踪 spec）**原样保留**，不得回滚、不得顺手提交
- 提交只用 `git add <具体路径>`，禁止 `git add -A`、禁止 `git commit -a`
- 保持现有行为；不改 `internal/**`
- 歧义按「最保守解释」执行并记 Ruling，不提问
- 不新增第三方依赖

## 停机条件（只有这些会打断人）

1. 不可逆操作：删文件、`git push --force`、改已发布 tag、动 `/usr/local/bin`
2. 发版 / 安装 / 重启
3. 两任务要求改同一文件却无依赖关系（本批次 B2 依赖 B1，正常不会触发）
4. 基线本身就红（`go build ./...` 或现有测试在开工前已失败）
5. 某 spec 连可执行验收都推不出

## 全局完成定义

1. 任务表每行状态 ∈ done / failed / skipped / blocked
2. 最终状态 `node --test public/*.test.mjs` 与 `go build ./...` 通过
3. 末尾「## 执行结果」写：状态表、Ruling 列表、待人工事项

## 执行结果（2026-12-10）

| ID | 状态 | 验收 | 备注 |
| --- | --- | --- | --- |
| B1 | done | `node --test public/*.test.mjs` 62/62；`go build ./...`；`go test ./...` | c7129fb |
| B2 | done | 64/64；同上 | 276b9d6 |

### Ruling

1. 持久化键 `codex-web:art:<threadId>`，沿用项目 LS 前缀。
2. 删除态（`.D`/`D.`/`DD`）不算产物，避免点出 404。
3. 轮次标签：对得上会话序号显示「第 N 轮」，否则「历史回合」。
4. 本轮无新产物不写空回合，坞保持上一轮。
5. 异步收尾校验 owner，切会话后丢弃迟到的差分结果。
6. 成员级「N 条命令」无数据源，菜单第二行改为耗时 / 等待态。
7. 「已结束」用新增 `--ok` 绿，不再借用品蓝。
8. Alt+T 实装（原规格 P1 可选）。
9. spawn prompt 落在 `reduceCollab` 的接收者成员上，不新增独立字段。

明细：`.superpowers/sdd/2026-12-10-artifact-strip-and-task-switcher/`

### 待人工

1. 视觉与交互验收：375px、键盘、深浅色。
2. 版本号 / CHANGELOG 未动（批次禁写）；是否发 0.10.0 待定。
3. 未重新构建安装 `cdx`；安装后需你手动重启。
