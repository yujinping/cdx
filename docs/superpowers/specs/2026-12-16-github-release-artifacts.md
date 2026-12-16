# GitHub Release 自动构建与发布

> 状态：已批准并实现
> 结论：推送版本 tag 后，由 GitHub Actions 完成测试、跨平台构建、生成校验和并发布 Release 附件；不再依赖发布者在自己的电脑上构建后手工上传。

## 1. 问题

当前仓库只有 `.github/workflows/test.yml`，它只在 push 和 pull request 时运行 Go 与前端测试，不构建二进制，也没有 tag 或 Release 触发条件。给 `v0.16.8` 推送 tag 时，Actions 中只有这一步测试，所以 Release 没有附件。

此前带附件的 Release 也没有对应构建 workflow；附件是在其他步骤手工生成后上传的。因此现有自动流程无法保证每个 Release 都有与 tag 对应的产物，也容易像 `v0.16.8` 一样出现只创建了 Release 正文、没有二进制的情况。

## 2. 目标行为

1. 推送 `v*` tag 后，GitHub Actions 自动从该 tag 检出源码，运行完整测试，然后构建现有安装脚本所需的三个产物：`cdx-darwin-amd64`、`cdx-darwin-arm64`、`cdx-linux-amd64`。
2. 构建成功后在工作流内生成 `SHA256SUMS`，覆盖且只覆盖这三个二进制。Release 只有在这四个文件全部准备好后才公开，不产生中间态的空 Release。
3. 发布使用仓库自己的 `GITHUB_TOKEN`；不需要个人访问令牌、goose 平台密钥或手工输入凭据。只有发布 job 获得 `contents: write`，测试和构建 job 保持只读权限。
4. 增加手动触发入口，用于重跑失败发布和为历史 Release 补齐附件。手动入口只接受已存在的 tag，并从该 tag 构建，不移动 tag，也不改用当前 `master` 的代码。
5. 手动触发 `v0.16.8` 后，为现有 Release 上传三个二进制与 `SHA256SUMS`；必须可以被网络下载，且哈希一致。Tag 仍指向原提交。

## 3. 流程

发布 workflow 有两个入口：

- 推送匹配 `v*` 的 tag；
- 手动运行并填写一个已经存在的 tag，例如 `v0.16.8`。

流程按以下顺序执行：

1. **校验**：检出指定 tag，核对 tag 中的版本号与 tag 去掉 `v` 前缀后一致，并核对发布说明确实属于该版本。版本不一致时在发布前失败，不能把错误版本的二进制挂到 tag 上。
2. **测试**：使用仓库已有的测试命令运行前端测试、`go vet ./...` 和 `go test ./...`。任一失败都不进入发布阶段。
3. **构建**：逐项构建 Darwin amd64、Darwin arm64 与 Linux amd64。产物使用与 `install.sh` 和现有 Release 一致的固定名称，关闭 CGO，确保是在 CI 目标平台上可独立运行的二进制。
4. **校验和**：对三个最终二进制生成 `SHA256SUMS`，格式与现有 `install.sh` 读取方式兼容。
5. **发布**：Release 不存在时先创建草稿、上传全部文件并核对后再公开；Release 已存在时（包括当前 `v0.16.8`）保留现有 tag 与正文，上传并替换本次应发布的同名附件。

重跑同一 tag 必须幂等：已上传的同名文件可以替换为本次成功构建的文件，不新增第二套文件，也不重复创建 Release 或 tag。任一步失败时不得把未完成的一组附件当成成功发布。

## 4. 边界与安全

- Workflow 只在同仓库 tag 或拥有写权限的人手动触发时发布，不在 pull request 上执行发布权限。
- 不把任何人工构建的本机二进制混入 CI 产物；Release 附件必须能追溯到触发它的 tag 和 Actions 运行。
- 不改变现有 `test.yml` 对普通 push 和 pull request 的检查职责，也不新增第三方构建服务或仓库密钥。
- 不修改版本号、应用行为、安装脚本或现有 Release 正文。此任务只补齐从 tag 到构建产物的自动发布链路。
- 当前 `v0.16.8` 不通过本机重新构建再上传；批准实现后，用新 workflow 的手动入口补传，验证 CI 路径本身可用。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `.github/workflows/release.yml`（新） | Tag 与手动触发、版本校验、测试、三平台构建、校验和及幂等发布 |
| 本 spec | 行为、边界和验收 |

## 6. 验收标准

1. 在一个新 tag 上运行 workflow，测试通过后 Release 自动出现三个二进制与 `SHA256SUMS`；下载后哈希全部匹配。
2. 手动对已有 `v0.16.8` 触发 workflow，现有 Release 获得同样四个文件，tag 的提交不变，Release 正文不变。
3. 再手动触发一次同一 tag 不产生重复附件；发布后的 Release 的所有文件均来自该次 tag 的 CI 构建。
4. Tag、代码版本号或发布说明不匹配时 workflow 失败，且不创建或修改 Release 附件。
5. 测试失败时构建与发布阶段不运行，Release 保持原状。
6. Workflow 使用 `GITHUB_TOKEN` 和最小权限即可发布，不依赖本机环境或额外仓库密钥；本机不再需要为正常发版手工编译上传。

## 7. 验收记录（2026-12-16）

- 手动触发 `release.yml` 回补 `v0.16.8`（Actions 运行 `49753065813`）：版本校验、前端与 Go 测试、三个平台构建、校验和生成和 Release 上传全部通过。
- `v0.16.8` Release 已包含 `cdx-darwin-amd64`、`cdx-darwin-arm64`、`cdx-linux-amd64` 与 `SHA256SUMS`；三个二进制的 `SHA256SUMS` 条目与 GitHub Release API 返回的附件摘要一致。
- `v0.16.8` tag 仍指向原提交 `1a270d2`；本次附件由 CI 从该 tag 构建后上传，没有使用本机二进制。
