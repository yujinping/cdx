# cdx-desktop.app 的 DMG 发布流水线

> 状态：**已实现**（待推送后由 GitHub Actions 实测）· 2026-12-20
>
> 范围：`.github/workflows/release.yml`、`.github/workflows/test.yml`、`desktop/build-app.sh`、`desktop/package-dmg.sh`（新建）、`desktop/packaging_test.go`（新建）、`docs/usage.md`

## 1. 现状

- `.github/workflows/release.yml`：`verify`（ubuntu）→ `build`（ubuntu 交叉编译 `cdx-darwin-amd64` / `cdx-darwin-arm64` / `cdx-linux-amd64`）→ `publish`（ubuntu：`SHA256SUMS` + `gh release create/upload`）。**没有** macOS app / dmg 构建。
- `desktop/` 是独立 Go module（`desktop/go.mod`），只能在 macOS 本地用 `desktop/build-app.sh` 打包（`go build` + `xcrun vtool` 把 minos 降 12.0 + `iconutil` + ad-hoc `codesign`）。
- `test.yml` 只在 ubuntu 跑根模块的 `go vet/test` 与前端测试，`desktop` 模块 CI 没有覆盖。

## 2. 目标

1. **推送到 GitHub 就自动构建**：push 到 `master` / 任何 `v*` tag / PR / `workflow_dispatch` 都会在 GitHub Actions（macos-14）构建出 `cdx-desktop.dmg` 作为 workflow artifact；打 `v*` tag（或 `workflow_dispatch` 指定 tag）时再由 release 流水线把它作为 GitHub Release 附件发布（含 `SHA256SUMS`）。
2. dmg 里的 app **自包含**：`Contents/MacOS/cdx-app` + `Contents/MacOS/cdx` 都是 universal 二进制（`desktop/service.go` 的 `findCDX` 已经优先找 `cdx-app` 同目录的 `cdx`），拖进 `/Applications` 即可用，不依赖 `/usr/local/bin/cdx`。
3. 版本号取自 release tag：写入 `Info.plist`（`CFBundleShortVersionString`/`CFBundleVersion`）与 `cdx-app --version`。
4. dmg 内带 `/Applications` 快捷方式（拖拽安装）。
5. 签名：沿用本地 ad-hoc（`codesign --sign -`）。不做 Developer ID 签名 / 公证（需要付费证书与 secrets，后续再加）。
6. CI 覆盖 `desktop` 模块的 `go vet` / `go test`。

## 3. 方案

### 3.1 `desktop/build-app.sh` 支持 universal + 内嵌 cdx

- 新环境变量 `ARCHS`（默认 `go env GOARCH`）：按空格切分，逐个 `CGO_ENABLED=0 GOOS=darwin GOARCH=$a go build`；多个 arch 用 `lipo -create` 合并；再统一用 `vtool` 把 minos 降到 12.0（已验证 vtool 能处理 fat 二进制并逐 arch 写入 minos 12.0）。
- 新环境变量 `BUNDLE_CDX=1`（默认 0）：从仓库根 `./cmd/cdx` 按同样 arch 列表构建 universal `cdx`，vtool 降 minos，放到 `Contents/MacOS/cdx`，并单独 `codesign --force --sign -`；最后再签整个 bundle。
- 不设这两个变量时行为与现在完全一致（本机自用：单 arch、不内嵌 cdx）。

### 3.2 新增 `desktop/package-dmg.sh`

- 环境变量 `VERSION`（必填，如 `0.16.15`）。
- 调 `ARCHS="amd64 arm64" BUNDLE_CDX=1 VERSION=$VERSION ./build-app.sh`。
- 组装 staging：`cdx-desktop.app` + `Applications -> /Applications` 符号链接。
- `hdiutil create -volname "CDX" -srcfolder <staging> -ov -format UDZO dist/cdx-desktop.dmg`。
- 自检：dmg 存在非空；打印产物路径。

### 3.3 新增 `.github/workflows/desktop.yml`（push 即构建）

- 触发：`push`（`branches: [master]`、`tags: ["v*"]`）、`pull_request`（按路径过滤：`desktop/**`、`public/icon-*.png`、`cmd/cdx/**`、`internal/**`、`.github/workflows/**`）、`workflow_dispatch`。
- job `build`（`runs-on: macos-14`）：
  1. checkout
  2. `actions/setup-go@v5`，`go-version-file: desktop/go.mod`
  3. `cd desktop && go vet ./... && go test ./...`
  4. 版本号：tag 取 `${GITHUB_REF_NAME#v}`，其它情况取 `internal/version/version.go` 的 `Version`
  5. `VERSION="$version" ./desktop/package-dmg.sh`
  6. 冒烟：`hdiutil attach -nobrowse` 挂载 → 断言 `cdx-desktop.app/Contents/MacOS/cdx-app` 与 `cdx` 存在且可执行 → `hdiutil detach`
  7. `upload-artifact`：name `cdx-desktop`，path `desktop/dist/cdx-desktop.dmg`

### 3.4 `release.yml` 新增 `desktop` job，`publish` 收 DMG

- 新 job `desktop`：`needs: verify`、`runs-on: macos-14`
  1. checkout（与 verify 相同的 tag ref）
  2. `actions/setup-go@v5`，`go-version-file: desktop/go.mod`
  3. `cd desktop && go vet ./... && go test ./...`
  4. `VERSION="${RELEASE_TAG#v}" ./desktop/package-dmg.sh`
  5. 冒烟：`hdiutil attach -nobrowse` 挂载 → 断言 `cdx-desktop.app/Contents/MacOS/cdx-app` 与 `cdx` 存在且可执行 → `hdiutil detach`
  6. `upload-artifact`：`cdx-desktop.dmg`（retention 1 天，与现有 `build` job 一致）
- `publish` job：`needs: [verify, build, desktop]`；`download-artifact` 的 `pattern: cdx-*` 已能拿到 dmg；`SHA256SUMS` 的 `assets` 数组与 `gh release create/upload` 的 `files` 数组都加上 `dist/cdx-desktop.dmg`。

### 3.5 `test.yml`（不变）

- `test.yml` 维持 ubuntu 上的根模块测试与前端测试，不动；desktop 模块的 vet/test 由 `desktop.yml` 在 PR / push 时覆盖。

### 3.6 文档

`docs/usage.md` 补：Release 附件里的 `cdx-desktop.dmg`；ad-hoc 未公证，首次打开用右键 → 打开（或 `xattr -dr com.apple.quarantine /Applications/cdx-desktop.app`）；本地可用 `VERSION=0.16.15 ./desktop/package-dmg.sh` 复现。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/build-app.sh` | `ARCHS` 多架构 + `lipo`；`BUNDLE_CDX=1` 内嵌 universal `cdx`（含 vtool / codesign） |
| `desktop/package-dmg.sh`（新建） | 调 build-app.sh、组装 staging、`hdiutil create` |
| `.github/workflows/release.yml` | 新 `desktop` job（macos-14）、publish 收 dmg 进校验和与 release 附件 |
| `.github/workflows/desktop.yml`（新建） | push（master / tag）/ PR / dispatch 自动构建 `cdx-desktop.dmg` 并上传 artifact |
| `desktop/packaging_test.go`（新建） | 契约测试：脚本关键内容、`desktop.yml` / `release.yml` 引用、dmg 附件进 publish |
| `docs/usage.md` | dmg 下载 / 首次打开 / 本地复现说明 |

不动：`desktop/main.go`、`desktop/service.go`、`desktop/go.mod`、根 `go.mod` / `go.sum`、CLI 的 `build` 矩阵、`internal/**`。

## 5. 测试与验收

自动化（本地可跑）：

1. `cd desktop && go vet ./... && go test ./...`：新增 `packaging_test.go` 通过（先写失败测试再实现）。
2. `VERSION=0.16.15 ./desktop/package-dmg.sh` 真跑通过；检查：
   - `file` 显示 `cdx-app` / `cdx` 均为 `universal binary with 2 architectures`；
   - `xcrun vtool -show-build` 两个 arch 均 `minos 12.0`；
   - `hdiutil attach` 后 dmg 卷内有 `cdx-desktop.app` 与 `Applications` 链接，`cdx-desktop.app/Contents/MacOS/cdx --version` = `cdx 0.16.15 (CDX)`；
   - `codesign --verify --strict` 通过。
3. `go test ./...`、`node --test public/*.test.mjs` 不回归。

CI（push tag 后由 GitHub 真实执行）：

- push 到 master：`desktop.yml` 跑通并产出 artifact `cdx-desktop`（`cdx-desktop.dmg`）。
- push `v*` tag：`desktop.yml` 产出 artifact；`release.yml` 的 `desktop` job 构建 dmg、`publish` 把 `cdx-desktop.dmg` 上传到 release，`SHA256SUMS` 含该文件。

## 6. 非目标

- 不做 Developer ID 签名 / notarization（后续 secrets 就绪再加 `codesign --options runtime` + `notarytool`）。
- 不改 app 功能、不改现有 CLI 两个 darwin 附件的产物名。
- 不动 `workflow_dispatch` 入参与 tag 校验逻辑。

## 7. 实现记录与验收（2026-12-20）

- 已实现：`desktop/build-app.sh`（`ARCHS` + `lipo` + `vtool`，`BUNDLE_CDX=1` 内嵌 `./cmd/cdx`）、`desktop/package-dmg.sh`、`.github/workflows/desktop.yml`、`.github/workflows/release.yml`（`desktop` job + `publish` 收 dmg）、`docs/usage.md`、`desktop/packaging_test.go`。
- 实现时修掉一个打包 bug：内嵌 `cdx` 必须构建 `./cmd/cdx`（根目录 `.` 是库，`go build` 产出 ar 归档，`lipo` 报错），已加入契约测试断言。
- 本地验证：
  - `cd desktop && go vet ./... && go test ./...` 通过（含 4 个打包契约测试）。
  - `VERSION=0.16.15 ./desktop/package-dmg.sh` 成功，产物 `desktop/dist/cdx-desktop.dmg`（32MB）。
  - `file`：`cdx-app` 与内嵌 `cdx` 均为 universal（x86_64 + arm64）。
  - `xcrun vtool -show-build`：两个二进制两架构均 `minos 12.0`。
  - 挂载 dmg：含 `cdx-desktop.app` 与 `Applications -> /Applications`；`cdx --version` = `cdx 0.16.15 (CDX)`；`codesign --verify --strict` 通过。
  - 根 `go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`（471 通过）、`node --check public/app.js` 均通过；两个 workflow YAML 可解析。
- 待办（需用户推送后确认）：push `master` / `v*` tag 后，GitHub Actions 的 `desktop` / `release` workflow 在 macos-14 上实跑产出 `cdx-desktop.dmg`。
