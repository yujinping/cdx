# cdx-app：macOS 的 Chrome `--app` 桌面启动器

> 状态：**备选（未实施，已由 mygo 方案取代为主方案）** · 2026-12-19
>
> 目标：一条命令把 CDX 后台服务拉起来，并用本机 Chrome 的 `--app` 模式打开无地址栏独立窗口（Chrome 内核、独立 profile），作为自用的 macOS 桌面入口。不改现有服务端、前端与浏览器/PWA 用法。

## 1. 现状与依据

1. `cdx` 已有完整的后台守护：`cdx start` 幂等（已运行则打印现有地址）、状态目录默认 `~/.codex-web`，其中 `cdx.port`、`token` 是现成的端口/令牌来源（`cmd/cdx/main.go` 的 `statePaths` / `running`）。
2. 已有 PWA「安装为桌面应用」路径（`docs/usage.md`）。cdx-app 是它的脚本化补充：不用手动安装 PWA，独立 Chrome profile，可一键启动。
3. 本机为 macOS 12.7.6（x86_64），已装 Chrome 150；mygo 文档声明最低 macOS 13，所以先走 Chrome 路线，mygo/WKWebView 版作为后续可选。
4. Chrome 支持 `--app=<url>`（无地址栏窗口）与 `--user-data-dir=<dir>`（独立 profile：独立的 Cookie、localStorage、窗口位置记忆），不会动用户日常的 Chrome profile。

## 2. 目标行为

`cdx-app` 无参数运行，依次：

1. 仅支持 macOS：`runtime.GOOS != "darwin"` 时向 stderr 打印说明并以退出码 2 退出。
2. 找 `cdx` 可执行文件：环境变量 `CDX_BIN` → 与 cdx-app 同目录的 `cdx` → `PATH` 里的 `cdx`。都找不到时报错并提示先安装 cdx。
3. 以 `CDX_NO_OPEN=1` 运行 `cdx start`，继承当前环境（`CDX_STATE_DIR`、`CDX_PORT` 等照常生效）。`cdx` 已在运行则直接复用；失败时把 cdx 的 stderr 原样输出并以非 0 退出。
4. 从状态目录读 `cdx.port` 和 `token`（目录规则与 `cmd/cdx` 一致：`CDX_STATE_DIR` → `CODEX_WEB_STATE_DIR` → `~/.codex-web`），拼出 `http://127.0.0.1:<port>/?token=<token>`；请求 `/api/health`（带 `X-Auth-Token`）确认服务真的可用，否则报错。
5. 确认浏览器存在（`open -Ra <浏览器名>`）；名字默认 `Google Chrome`，可用 `CDX_APP_BROWSER` 覆盖（Edge、Brave、Chromium 等支持 `--app` 的 Chromium 内核浏览器）。
6. 运行：

   ```
   open -na "<浏览器名>" --args \
     --app=<url> \
     --user-data-dir=<状态目录>/chrome-profile \
     --no-first-run --no-default-browser-check \
     --window-size=1400,900
   ```

   成功后 cdx-app 立即退出（0），不等待窗口关闭。
7. 窗口与 Chrome 进程独立于 cdx-app 存活；`cdx stop` 不影响窗口，页面走现有断线/重连逻辑，重新 `cdx start` 后刷新恢复（token 持久化，Cookie 不失效）。
8. 多次运行 `cdx-app` 会再开一个 Chrome app 窗口（同一 profile、同一服务）；首次给的窗口大小之后由 Chrome 对该 profile 记忆。

已知行为（非本次修复）：

- 端口策略不变（默认 5299，被占则 +1）；端口变化会使 `localStorage` 的 origin 变化，视图偏好重置——与现有 PWA 路径一致。
- 浏览器窗口的 Dock 图标仍是 Chrome 图标，窗口无地址栏。

## 3. 决策与 Ruling

- **Ruling 1（复用 `cdx start`）**：cdx-app 不重新实现服务启动、端口、token、守护进程逻辑，避免两份状态文件逻辑漂移；只做「确保服务在跑 → 读地址 → 开 Chrome 窗口」。
- **Ruling 2（读状态文件而非解析输出）**：不解析 `cdx start` 的 stdout（措辞可能变），按 `CDX_STATE_DIR` → `CODEX_WEB_STATE_DIR` → `~/.codex-web` 读 `cdx.port` / `token`，再用 `/api/health` 验证；读不到或 health 不通都报明确错误。
- **Ruling 3（独立 profile 位置）**：`<状态目录>/chrome-profile`，权限 0700，随 `CDX_STATE_DIR` 一起迁移/清理；不碰 `~/Library/Application Support/Google/Chrome`。
- **Ruling 4（浏览器选择）**：默认 `Google Chrome`，仅支持环境变量 `CDX_APP_BROWSER` 覆盖；不内置 Chrome 路径检测表，依赖 `open -Ra` 与 `open -na` 的报错。
- **Ruling 5（自用 MVP 范围）**：不做 `.app` 图标包、不做单实例聚焦已有窗口、不做托盘/通知/角标/全局快捷键/开机自启/自动更新；这些都是后续 mygo/WKWebView 版的增量。
- **Ruling 6（不改服务端与前端）**：不新增 `/api/*`，不改 token/端口/状态文件格式；现有 `cdx`、PWA、浏览器路径行为不变。
- **Ruling 7（依赖）**：只用 Go 标准库，通过 `exec` 调系统 `open` 和 `cdx`；不新增第三方依赖、不改 `go.mod`。

## 4. 实现结构

新增 `cmd/cdx-app`（与 `cmd/cdx`、`cmd/cdx-gateway` 并列），约 200 行：

- `main.go`
  - 纯函数便于测试：`resolveStateDir(getenv)`、`findCDX(getenv, exeDir, lookPath)`、`buildURL(port, token)`、`chromeArgs(url, profileDir)`、`readPortToken(stateDir)`。
  - 执行层集中在一个小接口/结构体（`runCmd`、`lookPath`、`httpClient`、`sleep` 等可注入），真实实现用 `os/exec` 与 `net/http`。
  - `run(args, deps) error` 串起第 2 节流程；`main` 只负责调用与退出码。
  - 用法文本：`cdx-app [--help|--version]`，其余参数报错。
- `main_test.go`：表驱动测试。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `cmd/cdx-app/main.go`（新建） | 启动器：环境解析、找 cdx、`cdx start`、读端口/token、health 检查、找浏览器、`open` 参数，macOS 检查 |
| `cmd/cdx-app/main_test.go`（新建） | 纯函数与流程测试（注入命令执行与 HTTP 替身，不真的弹 Chrome） |
| `docs/usage.md` | 在「安装为桌面应用（PWA）」后补一小节「cdx-app（macOS Chrome 内核启动器）」：用途、命令、`CDX_APP_BROWSER`、独立 profile 位置、已知限制 |
| 本 spec | 实现后补「验收记录」 |

不动 `public/`、`internal/`、`cmd/cdx/`、`go.mod`、`AGENTS.md`、发布文件。

## 6. 测试与验收

自动化：

1. `go test ./cmd/cdx-app/`：
   - 状态目录解析优先级：`CDX_STATE_DIR` > `CODEX_WEB_STATE_DIR` > 默认 `~/.codex-web`；
   - `buildURL` 与 `chromeArgs` 输出（`--app=<url>`、`--user-data-dir=<dir>`、`--no-first-run`、`--no-default-browser-check`、`--window-size=1400,900`）；
   - `findCDX`：`CDX_BIN` → 同目录 → PATH，三处都无时报错文案；
   - `cdx start` 失败时错误包含 cdx stderr；health 不通过时报错；浏览器不存在（`open -Ra` 非 0）时报错并提示 `CDX_APP_BROWSER`；
   - 非 darwin（注入 GOOS）报错退出码 2。
2. `go vet ./...`、`go test ./...`、`go build -o cdx-app ./cmd/cdx-app`、`go build -o cdx ./cmd/cdx`、`node --test public/*.test.mjs` 全部通过（最后两项确认无回归）。

手工（本机 macOS 12.7.6，Chrome 150）：

1. `cdx stop` 后运行 `cdx-app`：服务自动启动，Chrome 打开无地址栏窗口，直接进入 CDX 且无需手动输 token；会话列表、SSE 更新、发送消息正常。
2. 再运行一次 `cdx-app`：复用已运行服务、新开一个同样窗口（服务不重启、token 不变）。
3. `cdx status` 仍显示运行中；`cdx stop` 后页面提示离线；`cdx start` 后刷新恢复。
4. `~/.codex-web/chrome-profile` 已生成（0700），日常 Chrome 的窗口/登录/profile 不受影响。
5. `CDX_APP_BROWSER="Not A Browser" cdx-app` 给出明确报错。
6. 代码审查：不改服务端、不改前端、不新增依赖；`cdx` 现有行为不变。

安装：`install -m 755 cdx-app /usr/local/bin/cdx-app`，安装后由用户手动验收。

## 7. 非目标

- mygo / WKWebView 版、Safari 内核、`.app` 图标包、应用名与图标定制。
- 托盘、菜单栏、通知、Dock 角标、全局快捷键、开机自启、自动更新、深链。
- 单实例与聚焦已有窗口（多次运行会多开一个窗口）。
- Windows / Linux；打包、签名、公证。
- 改动前端、服务端接口、端口选择、token 生成、状态文件格式、视图偏好的存储位置。

> 关联：mygo / WKWebView 可行性 PoC 见 `2026-12-19-cdx-mygo-shell-poc.md`。
