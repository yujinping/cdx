# AGENTS.md

## 开发

1. 先用 superpowers 在 `docs/superpowers/specs/` 生成 spec，经我批准后才写实现；未批准只改 spec。（批量任务按「批量执行」第 1 条，由批次批准声明一次性覆盖）
2. SDD+TDD：spec 是唯一依据；先写失败测试，再写最小实现，前后端测试通过。
3. 文件不重叠时优先子智能体并行；共享文件串行修改，避免冲突。

## 批量执行

1. 批量任务写入 `docs/superpowers/batches/YYYY-MM-DD-<名>.md`（模板见该目录 README）。批次头部含批准声明的，批内所有 spec 视为已批准，不再逐条确认；无批准声明则只产 spec。
2. 并行/串行只看任务表的「依赖」与「文件所有权」（默认由 spec 的「文件级改动」「验收标准」派生，人不填）：依赖未完成或文件所有权有交集即串行；`AGENTS.md`、`go.mod`、`go.sum`、`CHANGELOG.md`、`RELEASE_NOTES.md`、`internal/version/version.go`、`.github/**` 为全局独占；并发子智能体上限 3。
3. 歧义按「最保守解释」执行并记 `Ruling`；仅在批次「停机条件」列出的情形提问。批次结束只回任务表状态 + Ruling + 待人工事项，明细写入 `.superpowers/sdd/<批次名>/`。

## 发布

1. 更新 `internal/version/version.go`、`CHANGELOG.md`，撰写 `RELEASE_NOTES.md` 版本声明，提交并推送 `master`。
2. 打注释 tag `vX.Y.Z` 并推送，用 `gh release create --notes-file RELEASE_NOTES.md` 按 GitHub 流程发版，`gh release view` 核验附件与声明。

## 本地安装

构建后必须安装到 PATH：`install -m 755 cdx /usr/local/bin/cdx`，`cdx --version` 校验；安装后提示手动重启，禁止自动重启 cdx。
