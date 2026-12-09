# AGENTS.md

## 开发

1. 先用 superpowers 在 `docs/superpowers/specs/` 生成 spec，经我批准后才写实现；未批准只改 spec。
2. SDD+TDD：spec 是唯一依据；先写失败测试，再写最小实现，前后端测试通过。
3. 文件不重叠时优先子智能体并行；共享文件串行修改，避免冲突。

## 发布

1. 更新 `internal/version/version.go`、`CHANGELOG.md`，撰写 `RELEASE_NOTES.md` 版本声明，提交并推送 `master`。
2. 打注释 tag `vX.Y.Z` 并推送，用 `gh release create --notes-file RELEASE_NOTES.md` 按 GitHub 流程发版，`gh release view` 核验附件与声明。

## 本地安装

构建后必须安装到 PATH：`install -m 755 cdx /usr/local/bin/cdx`，`cdx --version` 校验；安装后提示手动重启，禁止自动重启 cdx。
