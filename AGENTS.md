# AGENTS.md

## 开发

1. 先用 superpowers 在 `docs/superpowers/specs/` 生成 spec，经我批准后才写实现；未批准只改 spec。（批量任务按「批量执行」第 1 条，由批次批准声明一次性覆盖）
2. SDD+TDD：spec 是唯一依据；先写失败测试，再写最小实现，前后端测试通过。行为变更须先补新测试；仍保护同一关注点的旧断言随契约修改；只有旧能力被完整替代时才删除旧测试，且须由新测试覆盖。不得保留互相矛盾的断言或仅为变绿删除测试。
3. 文件不重叠时优先子智能体并行；共享文件串行修改，避免冲突。
4. 公共内核在 `internal/kernel`，`internal/web` 只做 HTTP 适配；桌面端在 `desktop/`（独立 Go module，Viva）。改桌面端时额外跑 `cd desktop && go vet ./... && go test ./... && go tool viva vet`；改 Web E2E 相关行为跑 `bash e2e/run-web.sh`。

## 批量执行

1. 批量任务写入 `docs/superpowers/batches/YYYY-MM-DD-<名>.md`（模板见该目录 README）。批次头部含批准声明的，批内所有 spec 视为已批准，不再逐条确认；无批准声明则只产 spec。
2. 并行/串行只看任务表的「依赖」与「文件所有权」（默认由 spec 的「文件级改动」「验收标准」派生，人不填）：依赖未完成或文件所有权有交集即串行；`AGENTS.md`、`go.mod`、`go.sum`、`CHANGELOG.md`、`RELEASE_NOTES.md`、`internal/version/version.go`、`.github/**` 为全局独占；并发子智能体上限 3。
3. 歧义按「最保守解释」执行并记 `Ruling`；仅在批次「停机条件」列出的情形提问。批次结束只回任务表状态 + Ruling + 待人工事项，明细写入 `.superpowers/sdd/<批次名>/`。

## 发布

1. 版本基准：以 GitHub 最新 release 的 tag 为准，补丁位 +1（如 `v0.16.0` → `v0.16.1`，`v0.16.9` → `v0.16.10`），除非用户指定具体版本号；不按本地 `internal/version/version.go` 推断。取最新 tag 可用 `gh release view --json tagName -q .tagName`。
2. 先做本地版本：更新 `internal/version/version.go`、`CHANGELOG.md`，撰写 `RELEASE_NOTES.md`；`node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过后，`install -m 755 cdx /usr/local/bin/cdx` 并 `cdx --version` 校验版本号，提示用户手动重启并等待本地测试确认。**本地测试确认前不得提交、推送、打 tag 或发版。**
3. 本地测试没问题后再发 GitHub：提交并推送 `master`，打注释 tag `vX.Y.Z` 并推送，用 `gh release create --notes-file RELEASE_NOTES.md` 按 GitHub 流程发版，`gh release view` 核验附件与声明。

## 本地安装

构建后必须安装到 PATH：`install -m 755 cdx /usr/local/bin/cdx`，`cdx --version` 校验；安装后提示手动重启，禁止自动重启 cdx。
