# GitHub Release 标题仅保留版本号

> 状态：已批准并实现
> 范围：发布说明首行、Release 工作流标题校验与生成、当前 `v0.16.9` Release 标题。

## 1. 目标

GitHub Release 的标题只使用常规版本号（即 tag 本身，例如 `v0.16.9`），不再附带「—— 功能摘要」一类的额外标题内容。Release 正文仍使用 `RELEASE_NOTES.md` 的完整内容。

## 2. 行为

1. `RELEASE_NOTES.md` 第一行改为纯版本标题 `# vX.Y.Z`（当前 `v0.16.9` 改为 `# v0.16.9`），正文其他内容不变。
2. `.github/workflows/release.yml` 的校验步骤要求 `RELEASE_NOTES.md` 第一行严格等于 `# <tag>`，不再接受 `tag — 描述`；标题与 tag 不一致时发布前失败。
3. 发布步骤直接使用 `tag` 作为 Release 标题创建或更新 Release，不再从发布说明首行截取描述性标题。
4. 通过 `gh release edit v0.16.9 --title v0.16.9` 修正当前 Release 标题，不改 tag、附件和正文。
5. 历史 Release（`v0.16.5`–`v0.16.8`）的标题不回写；本规则从 `v0.16.9` 之后执行。

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `RELEASE_NOTES.md` | 首行改为 `# v0.16.9` |
| `.github/workflows/release.yml` | 校验首行严格等于 `# <tag>`，Release 标题使用 tag |
| 本 spec | 行为、边界与验收 |

## 4. 验收标准

1. `v0.16.9` 的 GitHub Release 标题显示为 `v0.16.9`，正文与附件保持完整。
2. 后续推送版本 tag 时，Release 标题自动等于该 tag；`RELEASE_NOTES.md` 首行带额外描述时 workflow 在发布前失败。
3. tag、版本号、发布说明首行三者不一致时，不创建或修改 Release。

## 5. 验收记录

- `RELEASE_NOTES.md` 首行已改为 `# v0.16.9`。
- `.github/workflows/release.yml` 校验首行严格等于 `# <tag>`，发布时直接使用 tag 作为 Release 标题。
- 当前 GitHub Release `v0.16.9` 的标题已通过 `gh release edit` 改为 `v0.16.9`，正文与附件保持不变。
