# cdx-app（mygo / WKWebView）：macOS 桌面入口

> 状态：**v1（CLI 可执行文件）与 v2（`cdx-desktop.app` 打包）已实现（本地验收通过）** · 2026-12-19
>
> 目标：把 PoC 转成正式的自用 macOS 桌面入口——`cdx-desktop.app` 双击启动（无终端窗口、关终端不影响），内部确认 `cdx` 服务在跑、读地址、用 mygo 的 WKWebView 窗口打开 CDX；单实例、窗口尺寸记忆、启动失败有明确提示。命令行 `cdx-app` 保留作调试入口。本 spec 取代 `2026-12-19-cdx-app-chrome-launcher.md`（Chrome `--app`）作为主方案；Chrome 版保留作兜底、不实施。

## 1. 现状与依据

1. PoC 已通过（`2026-12-19-cdx-mygo-shell-poc.md`，代码在 `poc/mygo-shell/`）：macOS 12.7.6 x86_64 上 mygo v1.0.0-beta.14 可用；页面加载、会话切换（299 条）、SSE（本机 WKWebView 无 SharedWorker → `app.js` 自带 EventSource 回退）、图片粘贴、`@` 补全、下载均正常；启动中位 ~472ms；空闲内存 ~126MB（Chrome `--app` 同页 ~480MB）。
2. `cdx start` 幂等，已有 `CDX_NO_OPEN=1` 不弹浏览器（`internal/web/server.go:1957`）；状态目录规则 `CDX_STATE_DIR` → `CODEX_WEB_STATE_DIR` → `~/.codex-web`；`cdx.port` / `token` 给出地址；`/api/health` 带 `X-Auth-Token` 返回 200（`cmd/cdx/main.go` 的 `waitReady` 即此逻辑：200ms 轮询、5s 超时）。
3. mygo API（v1.0.0-beta.14）：`App.SetName`、`RequestSingleInstanceLock` / `OnSecondInstance`、`WindowOptions.StateKey`（窗口位置/尺寸/最大化记忆，存 mygo 用户数据目录的 `window-state.json`，见 `docs/windows.md`）、`Window.Restore/Focus`、`Page.LoadHTML`、`Window.CapturePage`（测试用）。
4. **`.app` 包（v2 方案）**：mygo CLI 的 `mygo build` 强制 `macos.minimumSystemVersion >= 13.0`（`cmd/mygo/config.go:576`）并写进 Info.plist `LSMinimumSystemVersion`，而本机是 macOS 12.7.6；`go build` 的 Mach-O 默认 `LC_BUILD_VERSION minos 13.0`（Go 1.27），`open` 会报 `-10825`。**实测绕过可行**：手写 `Info.plist`（`LSMinimumSystemVersion=12.0`）+ `xcrun vtool -set-build-version macos 12.0 12.0 -replace` 改写 Mach-O 最低版本 + ad-hoc `codesign --force --sign -`，`open` 成功、进程存活（实测 `/tmp/cdx-app-test.app`）。故 v2 用脚本组装 `cdx-desktop.app`，不走 `mygo build`。
5. **Finder 启动环境**：LaunchServices 启动的 `.app` 只有最小环境（`PATH=/usr/bin:/bin:/usr/sbin:/sbin`，cwd=`/`），而 `codex` 通常在 `~/.local/bin/codex`、`cdx` 在 `/usr/local/bin/cdx`。`cdx start` 会 `exec.LookPath("codex")`（`cmd/cdx/main.go:150`），所以 `cdx-app` 传给 `cdx start` 的环境必须补 `PATH`，子进程工作目录设为 `$HOME`（否则默认工作区会变成 `/`）。
6. **单实例边界**：mygo 单实例锁的键是 `bundleIdentifier + "\n" + name`（`single_instance.go:338`）。`.app`（`top.yujinping.cdx` + `CDX`）与裸二进制 `/usr/local/bin/cdx-app`（`CDX`）是两把锁，二者同时开会出现两个窗口。v2 约定从 `.app` 启动，CLI 仅作调试，不做跨身份合并；同一 `.app` 再次打开由 LaunchServices 激活已有实例。
7. 根 `go.mod`（`go 1.21`，module `github.com/yujinping/cdx`）是全局独占文件，不能把 mygo 依赖混进 `cdx` 主模块：桌面包用独立嵌套 module `desktop/`（`go test ./...` 在根模块不会扫到嵌套 module）。

## 2. 目标行为

`cdx-app` 无参数运行：

1. 仅 macOS：`runtime.GOOS != "darwin"` → stderr 说明 + 退出码 2。
2. `--version` 打印 `cdx-app <version>`（ldflags 可注入，默认 `dev`）；`--help` 打印用法；其它参数报错退出 2。
3. `mygo.App.SetName("CDX")`，再 `RequestSingleInstanceLock()`；拿不到锁 → 命令行已交给首实例，退出 0。首实例 `OnSecondInstance`：`win.Show(); win.Restore(); win.Focus()`。
4. 确保服务：找 `cdx`（`CDX_BIN` → 与 cdx-app 同目录 → `PATH`）；在 `WhenReady` 起的 goroutine 里执行 `cdx start`（继承当前环境，叠加 `CDX_NO_OPEN=1`）。失败 → 错误窗口（见下）+ stderr。
5. 读地址并探活：状态目录解析同 `cmd/cdx`；读 `cdx.port`、`token`；拼 `http://127.0.0.1:<port>/?token=<token>`；`GET /api/health`（`X-Auth-Token: <token>`）返回 200 才算就绪；200ms 轮询、最长 5s；超时或读不到 → 错误窗口。
6. 成功 → `mygo.NewWindow(mygo.WindowOptions{Title: "CDX", URL: url, Width: 1400, Height: 900, StateKey: "main"})`；窗口标题随后跟随页面 `<title>`。
7. 关窗 → 应用退出（mygo 默认「最后窗口关闭即 Quit」）；`cdx` 服务继续跑，再次 `cdx-app` 复用。

错误窗口（第 4/5 步失败）：

- `mygo.NewWindow(mygo.WindowOptions{Title: "CDX — 启动失败", Width: 720, Height: 420})`（不设 StateKey，避免污染主窗口记忆）+ `win.Page().LoadHTML(errPageHTML(err), "")`；
- 深色极简 HTML：标题「CDX 启动失败」、转义后的错误文本（含 cdx stderr 摘要）、提示「修复后重新打开 CDX 应用」；
- 错误同时写 stderr；关窗后进程退出码 1。

### 2.1 `.app` 打包与启动（v2）

1. `desktop/build-app.sh`（bash，`set -euo pipefail`）生成 `desktop/dist/cdx-desktop.app`：
   - 构建：`go build -ldflags "-X main.version=$VERSION" -o dist/cdx-desktop.app/Contents/MacOS/cdx-app .`；`VERSION` 取环境变量，默认 `dev`。
   - 最低版本：`xcrun vtool -set-build-version macos 12.0 12.0 -replace` 改写 Mach-O 的 minos/sdk 为 12.0。
   - 图标：`../public/icon-512.png` → `sips` 生成 `AppIcon.iconset`（16/32/128/256/512 及 @2x）→ `iconutil -c icns` → `Contents/Resources/AppIcon.icns`。
   - `Contents/PkgInfo` = `APPL????`。
   - `Contents/Info.plist` 由脚本写出，键值固定：`CFBundleExecutable=cdx-app`、`CFBundleIdentifier=top.yujinping.cdx`、`CFBundleName=CDX`、`CFBundleDisplayName=CDX`、`CFBundlePackageType=APPL`、`CFBundleInfoDictionaryVersion=6.0`、`CFBundleShortVersionString` 与 `CFBundleVersion`（`VERSION` 匹配 `^[0-9]+(\.[0-9]+){0,2}$` 才用原值，否则写 `0.0.0`）、`LSMinimumSystemVersion=12.0`、`NSHighResolutionCapable=true`、`NSPrincipalClass=NSApplication`、`CFBundleIconFile=AppIcon`、`LSApplicationCategoryType=public.app-category.developer-tools`。
   - `codesign --force --sign - dist/cdx-desktop.app`（ad-hoc，自用本机）。
   - 自检（任一失败非零退出）：`plutil -lint`、`vtool -show-build` 含 `minos 12.0`、`codesign --verify --strict`、可执行文件与 `AppIcon.icns` 存在且非空。
2. 安装与启动：`cp -R desktop/dist/cdx-desktop.app /Applications/`（或 `~/Applications`），双击或 `open /Applications/cdx-desktop.app` 启动。由 launchd 启动：没有终端窗口，关掉任何终端不影响，`Cmd+Q` 退出。`/usr/local/bin/cdx-app` 保留作命令行调试入口（仍开终端，行为不变）。
3. 环境补齐（`desktop/service.go`）：
   - `augmentPATH(existing, home)`：保留原 `PATH` 并去重，追加缺失的 `$HOME/.local/bin`、`/usr/local/bin`、`/opt/homebrew/bin`、`$HOME/go/bin`；`cdxEnv` 同时写入 `PATH=` 与 `CDX_NO_OPEN=1`。
   - `findCDX` 顺序：`CDX_BIN` → 同目录 `cdx` → 补全后的 `PATH` → 固定路径 `/usr/local/bin/cdx`、`/opt/homebrew/bin/cdx`。
   - `cdx start` 子进程工作目录 = `$HOME`。
4. 单实例/复用：见 §1.6。

## 3. 决策与 Ruling

- **Ruling 1（复用 `cdx start`）**：不重写启动/端口/token/守护逻辑；已在跑则幂等复用。不随 cdx-app 退出停 cdx 服务。
- **Ruling 2（读状态文件 + health，不解析 stdout）**：目录优先级 `CDX_STATE_DIR` > `CODEX_WEB_STATE_DIR` > `~/.codex-web`；health 带 `X-Auth-Token`；200ms×5s，对齐 `cmd/cdx` 的 `waitReady`。
- **Ruling 3（独立 module `desktop/`）**：`module github.com/yujinping/cdx/desktop`，`go 1.27.4`，`require github.com/egoist/mygo v1.0.0-beta.14`；根 `go.mod`/`go.sum` 不改；输出二进制名 `cdx-app`。
- **Ruling 4（v2：交付 `cdx-desktop.app`）**：由 `desktop/build-app.sh` 组装 `desktop/dist/cdx-desktop.app`（`Contents/MacOS/cdx-app` + Info.plist + icns），`/usr/local/bin/cdx-app` 仅作调试入口；菜单栏应用名靠 `SetName("CDX")`。
- **Ruling 5（窗口记忆用 StateKey）**：`StateKey: "main"`，不自定义窗口状态文件；错误窗口不设 StateKey。
- **Ruling 6（单实例）**：`RequestSingleInstanceLock`（键取 `SetName` 后的应用名），第二实例把首窗口 `Show/Restore/Focus` 后退出 0。
- **Ruling 7（错误 UX）**：错误窗口用 `LoadHTML` + `html.EscapeString`；stderr 同步输出；关窗后 exit 1。非 macOS / 参数错误直接 stderr + exit 2，不开窗。
- **Ruling 8（不改前端与服务端）**：macOS 12 WKWebView 无 `SharedWorker` → `app.js` 已有 EventSource 回退（PoC 实证）；不做任何前端/服务端/端口/token/状态文件改动。
- **Ruling 9（依赖）**：除 mygo 及其传递依赖外不新增第三方库；`desktop/go.mod` 固定 `v1.0.0-beta.14`。
- **Ruling 10（启动时序）**：先 ensure + health（goroutine），成功后建窗；等待期间不显示窗口（已运行 cdx 时 <1s）。失败才建错误窗口。
- **Ruling 11（不走 `mygo build`）**：`go build` + `vtool` 降 minos 12.0 + 手写 Info.plist + ad-hoc codesign；不改 mygo 源码、不改根 `go.mod`/`go.sum`。
- **Ruling 12（PATH 与 cwd）**：`augmentPATH` 只追加固定常见目录，不执行/解析用户 shell 配置（避免慢与噪声）；`findCDX` 补固定路径回退；`cdx start` 子进程 cwd=`$HOME`。
- **Ruling 13（单实例边界）**：`.app` 内用 mygo 锁 + LaunchServices；不做 `.app` 与 CLI 的跨身份合并，写进 usage 文档。
- **Ruling 14（图标与版本）**：icns 由仓库 `public/icon-512.png` 生成；plist 版本非法时回退 `0.0.0`；`cdx-app --version` 与 plist 同源（同一 `VERSION`）。
- **Ruling 15（签名）**：ad-hoc（`--sign -`）；不做 Developer ID / 公证（自用本机）。

## 4. 实现结构（`desktop/`）

- `main.go`：`version` 变量、flag 解析、`SetName("CDX")`、单实例锁与 `OnSecondInstance`、`WhenReady` 里起 goroutine 调 `run(deps)`、成功建窗 / 失败错误窗口；`App.Run()` 返回后按 `fatal` 决定 exit code。
- `service.go`：纯函数 + 可注入执行层：
  - `resolveStateDir(getenv, home)`、`findCDX(getenv, exeDir, lookPath)`、`buildURL(port, token)`、`cdxEnv(base)`（覆盖 `CDX_NO_OPEN=1`）、`readPortToken(stateDir)`、`waitHealthy(ctx, baseURL, token, opts, client)`、`runStart(runner, cdxPath, env)`（捕获 stderr 进错误）、`errPageHTML(err)`。
  - `run(deps)`：找 cdx → `cdx start` → 读 port/token → health → 返回 URL 或错误。
  - deps：`getenv`、`lookPath`、`runCmd`、`httpClient`、`sleep`，测试全部可替身。
- `service_test.go`：表驱动 + `httptest`，不弹窗、不碰真实 `cdx`。
- `build-app.sh`：v2 打包脚本（见 §2.1），产物在 `desktop/dist/cdx-desktop.app`（已 gitignore）。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/go.mod`、`desktop/go.sum`（新建） | 独立 module；require mygo v1.0.0-beta.14 |
| `desktop/main.go`（新建） | 入口、flag、单实例、WhenReady、窗口创建、错误窗口、退出码 |
| `desktop/service.go`（新建） | 状态目录 / 找 cdx（含固定路径回退） / `augmentPATH` / `cdxEnv`（PATH 补全）/ 启动（cwd=`$HOME`） / 读 port+token / health / URL / 错误页 HTML |
| `desktop/service_test.go`（新建） | 纯函数与流程测试（fake runner / httptest）；含 `augmentPATH`、`findCDX` 回退 |
| `desktop/build-app.sh`（新建，v2） | 组装 `cdx-desktop.app`：go build + vtool + 图标 + Info.plist + ad-hoc 签名 + 自检 |
| `desktop/.gitignore` | 追加 `/dist/` |
| `docs/usage.md` | 新增「桌面应用（cdx-desktop.app，mygo / WKWebView）」：`.app` 构建安装（推荐）、`open /Applications/cdx-desktop.app`、CLI 调试入口、单实例/窗口记忆、已知限制（`.app` 与 CLI 锁不互通、macOS 12 WebKit 回退） |
| 本 spec | 实现后补「验收记录」 |

不动：根 `go.mod` / `go.sum`、`cmd/cdx/`、`internal/`、`public/`、`AGENTS.md`、发布文件。PoC 目录 `poc/mygo-shell/` 保留作记录（不进正式构建）。

## 6. 测试与验收

自动化（`cd desktop && go vet ./... && go test ./...`）：

1. `resolveStateDir`：`CDX_STATE_DIR` > `CODEX_WEB_STATE_DIR` > `$HOME/.codex-web`；空值忽略。
2. `findCDX`：`CDX_BIN` → 同目录 → PATH；都没有时报错文案含「cdx」。
3. `buildURL`：`http://127.0.0.1:5299/?token=abc`；token 去空白。
4. `cdxEnv`：在继承环境上覆盖 `CDX_NO_OPEN=1`（已存在也覆盖）。
5. `waitHealthy`（httptest）：200 → 成功；401/500 → 重试到超时并报错；请求带 `X-Auth-Token`。
5a. `augmentPATH`：保留原有条目并去重；追加缺失的 `$HOME/.local/bin`、`/usr/local/bin`、`/opt/homebrew/bin`、`$HOME/go/bin`；`cdxEnv` 写入补全后的 `PATH`。
5b. `findCDX`：`PATH` 找不到时回退 `/usr/local/bin/cdx` / `/opt/homebrew/bin/cdx`；都不存在才报错。
5c. `runStart`：子进程工作目录为 `$HOME`（fake runner 收到）。
6. `runStart` 失败：错误包含 cdx stderr。
7. `errPageHTML`：错误文本被 HTML 转义（`<script>` 不原样出现）。
8. `run(deps)` 全流程（注入）：成功返回带 token 的 URL 且 `cdx start` 带 `CDX_NO_OPEN=1`；health 失败 / 启动失败返回错误。
9. 根模块回归：`go test ./...`、`node --test public/*.test.mjs` 仍通过（未改根代码，只作确认）。

打包自检（自动化脚本）：`VERSION=dev bash desktop/build-app.sh` 后：
- `plutil -lint desktop/dist/cdx-desktop.app/Contents/Info.plist` 通过；
- `xcrun vtool -show-build desktop/dist/cdx-desktop.app/Contents/MacOS/cdx-app` 含 `minos 12.0`；
- `codesign --verify --strict desktop/dist/cdx-desktop.app` 通过；
- `Contents/MacOS/cdx-app` 可执行、`Contents/Resources/AppIcon.icns` 非空；`--version` 与 plist 版本一致；
- `desktop/dist/` 在 gitignore，不入库。

手工（本机 macOS 12.7.6）：

1. 打开 `cdx-desktop.app`（Finder 双击，或 `open /Applications/cdx-desktop.app`）：**无终端窗口**，窗口出现、免输 token；会话/工作区/SSE（已连接）/粘贴/@/下载正常。
2. `ps` 确认父进程是 launchd（不是 shell）；关掉任意终端无影响。
3. `Cmd+Q` 退出后 `cdx status` 仍运行中；再开复用同一服务（pid 不变）。
4. `.app` 开着时再双击 / `open /Applications/cdx-desktop.app`：激活原窗口，`pgrep -f cdx-desktop.app` 仍只有 1 个。
5. 停服务后从 Finder 双击：`cdx start` 被拉起成功（`codex` 能找到），窗口正常（验证 PATH 补全 + cwd）。
6. 改窗口大小/位置 → 退出 → 再开：恢复上次大小/位置/最大化。
7. Dock 图标为 CDX 图标；菜单栏名 `CDX`；窗口标题随页面变（`新对话 · CDX`）。
8. 错误窗：`CDX_BIN=/nonexistent /Applications/cdx-desktop.app/Contents/MacOS/cdx-app` 显示错误窗，关窗后 `echo $?`=1。
9. 代码审查：根 `go.mod` / `go.sum` 未动；无前端/服务端改动。

构建与安装：`VERSION=$(...) bash desktop/build-app.sh` → `cp -R desktop/dist/cdx-desktop.app /Applications/` → `open /Applications/cdx-desktop.app`；CLI 调试版仍可 `cd desktop && go build -o cdx-app . && install -m 755 cdx-app /usr/local/bin/cdx-app`。安装后由用户手动验收。

## 7. 非目标

- DMG 分发、Developer ID 签名 / 公证、自动更新、分发到其他机器（自用 ad-hoc 打包）；`.app` 与 CLI 的跨身份单实例合并；读用户 shell 配置推断 PATH。
- 托盘、菜单栏图标、通知、Dock 角标、全局快捷键、开机自启、深链。
- Windows / Linux；Chrome `--app` 启动器实现（spec 保留兜底）；Wails / Tauri。
- 改动前端、服务端接口、端口策略、token、状态文件格式、`cdx` 主二进制。
- 真实发消息 / 系统剪贴板真实按键的自动化（手工验收覆盖）。

## 8. 验收记录

### 8.1 v1（CLI 可执行文件，2026-12-19）

环境：macOS 12.7.6（x86_64）、Go 1.27.4、mygo v1.0.0-beta.14、cdx v0.16.15（端口 5299）。

| 项 | 结果 | 证据 |
| --- | --- | --- |
| 自动化 | 通过 | `cd desktop && go vet ./... && go test ./...` → ok（13 个测试：状态目录 / 找 cdx / URL / env / 读端口令牌 / health 重试与超时 / runStart stderr / 错误页转义 / run 全流程 ×2 / parseArgs） |
| 根回归 | 通过 | `go test ./...` 全 ok；`node --test public/*.test.mjs` 464 pass / 0 fail |
| 构建 | 通过 | `go build -o cdx-app .` → 14,449,936 B（~13.8 MiB）；已 `install -m 755` 到 `/usr/local/bin/cdx-app` |
| CLI | 通过 | `cdx-app --version` → `cdx-app dev`；`cdx-app --help` 正常；未知参数 exit 2（单测覆盖） |
| 打开窗口 | 通过 | `cdx-app`（服务已在跑）→ CGWindowList 见窗口 1400×900 @ (140,43)；WebKit 与 :5299 有 ESTABLISHED 连接 |
| 单实例 | 通过 | 窗口开着时再运行 `cdx-app` → 0.016s 退出 0；`ps` 仍只有 1 个 cdx-app 进程 |
| 错误窗 | 通过 | `CDX_BIN=/nonexistent/cdx cdx-app` → stderr `cdx-app: 启动 CDX 失败: fork/exec /nonexistent/cdx: no such file or directory`；CGWindowList 见 720×420 窗口 |
| 待手工验收 | 未做 | 关窗后仅退出壳、服务仍在（`cdx status`）；重开复用（pid 不变）；窗口尺寸/位置记忆；二次启动把首窗口唤到最前（视觉）；关错误窗后 `echo $?`=1；菜单栏应用名 `CDX`；长会话滚动与中文输入法 |

新增文件：`desktop/{go.mod,go.sum,main.go,service.go,service_test.go,.gitignore}`；`docs/usage.md` 新增「桌面应用（cdx-app，macOS / mygo）」；根 `go.mod`/`go.sum` 未动；PoC 目录 `poc/mygo-shell/` 保留。

### 8.2 v2（`cdx-desktop.app` 打包，2026-12-19）

环境：macOS 12.7.6（x86_64）、Go 1.27.4、mygo v1.0.0-beta.14，`xcrun vtool` / `codesign` / `iconutil` 可用。

| 项 | 结果 | 证据 |
| --- | --- | --- |
| 自动化 | 通过 | `cd desktop && go vet ./... && go test ./...` → ok（新增 `augmentPATH`、`findCDX` 固定路径回退、`cdxEnv` PATH、`runStart` cwd 断言） |
| 根回归 | 通过 | `go test ./...` 全 ok；`node --test public/*.test.mjs` 464 pass / 0 fail |
| 打包 | 通过 | `VERSION=0.16.15 bash desktop/build-app.sh` → `dist/cdx-desktop.app`（14M）；`plutil -lint` ok；`vtool -show-build` → minos 12.0 / sdk 12.0；`codesign --verify --strict` ok（adhoc，Identifier=top.yujinping.cdx）；plist 版本 0.16.15；`VERSION=dev` → plist 0.0.0 |
| 安装 | 通过 | `cp -R dist/cdx-desktop.app /Applications/`；`/usr/local/bin/cdx-app` 重建为 0.16.15；`cdx-app --version` → `cdx-app 0.16.15` |
| 无终端启动 | 通过 | `open /Applications/cdx-desktop.app` → PID 79850，ppid=1（launchd），tty=`??`；CGWindowList 见 CDX 窗口 1680×972 @ (0,25)（沿用窗口记忆） |
| 单实例 | 通过 | 再次 `open /Applications/cdx-desktop.app` → 仍只有 1 个 `cdx-app` 进程 |
| Finder 环境 PATH | 通过 | `env -i HOME=$HOME PATH=/usr/bin:/bin:/usr/sbin:/sbin:<augmentPATH 补全>` → `command -v` 找到 `~/.local/bin/codex`、`/usr/local/bin/cdx`、`/usr/bin/git`（补全逻辑由 `augmentPATH` 单测覆盖） |
| 待手工验收 | 未做 | Finder 双击（无终端窗口）、关终端不影响、关窗只退壳（`cdx status` 仍在）、重开复用 pid、停服务后由 `.app` 拉起（`codex` 可找到）、窗口记忆、Dock 图标 / 菜单栏名 `CDX`、错误窗关窗 exit 1 |

新增文件：`desktop/build-app.sh`；`.gitignore` 追加 `/dist/`；`desktop/service.go` / `service_test.go` 增加 PATH 补全、固定路径回退与 cwd=`$HOME`；产物安装到 `/Applications/cdx-desktop.app`。
