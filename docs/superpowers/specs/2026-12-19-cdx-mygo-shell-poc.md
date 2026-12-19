# cdx 原生壳可行性 PoC：mygo + WKWebView（macOS 12.7.6 / x86_64）

> 状态：**已执行（PoC 通过，结论：mygo 可行）** · 2026-12-19
>
> 目标：用 ≤1 小时、一个可丢弃的最小 mygo 窗口程序，回答三个问题——本机 macOS 12.7.6 能否运行 mygo；mygo 的 WKWebView 直接加载现有 cdx localhost 页面能否完整工作；内存与启动代价是否优于 Chrome `--app`。结论用于在 mygo / Wails / Chrome `--app` 之间拍板，不产出正式功能。

## 1. 现状与依据

1. mygo（`github.com/egoist/mygo`，MIT，文档版 v1.0.0-beta.14）：纯 Go、无 cgo，macOS 用 WKWebView，自带窗口/托盘/菜单/通知/单实例/更新/打包。
2. **硬约束**：mygo 文档要求 Go 1.27.3+、App 最低 `minimumSystemVersion` 13.0（"Go's programs need macOS 13"，`docs/configuration.md`）。本机是 macOS 12.7.6（x86_64）+ Go 1.27.4；现有 cdx 同样用 Go 1.27.4 构建、Mach-O `minos 13.0`，在本机能跑，说明文档下限未必是硬门槛——**必须实测**。
3. 前端依赖需在 WKWebView 下逐项验证：ES modules、`/api/events` SSE（`public/app.js` 有 SharedWorker 与页面内 EventSource 回退）、`localStorage`、图片粘贴、`@` 文件补全、外链 `target=_blank`、导出下载。macOS 12 的 WebKit 至多是 Safari 17 一代，落后于本机 Chrome 150。
4. 替代路线：Chrome `--app` 启动器（`2026-12-19-cdx-app-chrome-launcher.md`，待批准）；若 mygo 失败，再评估 Wails（cgo）。
5. 已有机制：`cdx start` 幂等，状态目录 `~/.codex-web` 的 `cdx.port` / `token` 给出地址，`/api/health` 可探活。

## 2. PoC 范围

在分支内新增独立 Go module `poc/mygo-shell/`（不碰根 `go.mod`）：

- `main.go`（<100 行）：flag `-url`（必填，带 token 的完整 URL）、`-title`（默认 `CDX mygo PoC`）、`-width/-height`（默认 1400×900）；`mygo.App.WhenReady` 里 `mygo.NewWindow(mygo.WindowOptions{... URL: url})`；`mygo.App.Run()`。无 Go↔JS 绑定、无菜单/托盘/单实例/更新。
- `README.md`：运行步骤 + 第 3 节结果表（实测后填写）。
- 运行步骤：先 `cdx start`，从状态目录拼出 URL，再在 `poc/mygo-shell/` 里 `go build -o /tmp/mygo-poc ./` 并 `-url` 启动。

## 3. 验证清单（实测后逐项填 结果 / 证据）

A. 能否跑起来（阻断项）

1. `go build` 成功（依赖拉取、Go 1.27.4 版本要求）。
2. 进程启动，窗口出现，页面显示 CDX 且无需手动输 token。
3. 关闭窗口 / 退出进程干净（无残留、无崩溃报告）。

B. 页面功能（阻断项）

4. 工作区 / 会话加载，切换会话。
5. 发送消息 + 流式输出实时刷新（SSE；记录走 SharedWorker 还是回退 EventSource）。
6. 图片粘贴（剪贴板截图粘贴进输入框）。
7. `@` 文件补全、外链在默认浏览器打开、导出下载。
8. 长会话滚动与输入主观流畅度（与 Chrome `--app` 同页面对照）。

C. 成本数据（决策项）

9. 空闲内存：mygo 进程 + WKWebView 辅助进程（WebContent / Networking / GPU）RSS 合计，对照 Chrome `--app` 同一页面。
10. 可执行文件大小；从执行到首屏时间（粗测即可）。

## 4. 决策规则（Ruling）

- **Ruling 1（Go/No-Go）**：A1–A3、B4–B7 任一项失败 → 判定 mygo 在本机不可行，不修补 mygo 本身，转 Wails PoC 或直接走 Chrome `--app` spec（已有）。全部通过 → 另写正式集成 spec（状态目录 / `cdx start` / health 检查 / 窗口尺寸记忆 / 单实例 / Dock 图标 / 错误提示），批准后实现。
- **Ruling 2（时间盒）**：整体 ≤1 小时。卡在构建 / 依赖 / 系统 API 即停并记录，不陷入 mygo 源码调试。
- **Ruling 3（一次性代码）**：PoC 目录不并入生产命令、不发布、不接进根 `go.mod` / `go.sum` / `cmd/`；根模块与前端零改动。正式实现另立 spec，PoC 目录不合并到 master。
- **Ruling 4（不改前端适配 PoC）**：WKWebView 下发现前端问题只记录，修复另立 spec。
- **Ruling 5（本轮不做 Rust/Tauri）**：macOS 上的 Tauri 同为 WKWebView；若 mygo / Wails 都失败，回到 Chrome `--app`。
- **Ruling 6（证据口径）**：内存取页面加载完成且空闲 30s 后的 `ps -o rss=` 合计（KB）；启动时间取 3 次的中位数（粗测）。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `poc/mygo-shell/go.mod`、`go.sum`（新建） | 独立 module，`require github.com/egoist/mygo`（当前 beta 版） |
| `poc/mygo-shell/main.go`（新建） | flag + mygo 窗口加载 URL |
| `poc/mygo-shell/README.md`（新建） | 运行方法 + 第 3 节结果表 |
| `docs/superpowers/specs/2026-12-19-cdx-mygo-shell-poc.md`（本文件） | 实测后补「验收记录」与结论 |
| `docs/superpowers/specs/2026-12-19-cdx-app-chrome-launcher.md` | 仅加一行交叉引用 |

不动：根 `go.mod` / `go.sum`、`cmd/`、`internal/`、`public/`、`AGENTS.md`、发布文件。

## 6. 验收标准

1. 上述文件存在，`cd poc/mygo-shell && go vet ./... && go build ./...` 通过。
2. 第 3 节每项有「结果 + 证据」（命令输出 / ps 数字 / 截图路径 / 错误文本）。
3. spec 末尾给出明确结论：`mygo 可行 → 另写正式 spec` 或 `mygo 不可行 → 下一步 Wails / Chrome --app`。
4. 根仓库 `git status` 除本 spec、PoC 目录与 Chrome spec 一行外无改动。

## 7. 非目标

- 正式桌面集成（单实例、托盘、通知、更新、打包 / 签名 / 公证、Dock 图标、菜单、快捷键）。
- Windows / Linux；Tauri / Electron。
- 改动前端 / 服务端 / 端口 / token / 状态文件。
- 性能优化（另见 perf 批次）。

## 8. 验收记录（2026-12-19 实测）

环境：macOS 12.7.6（x86_64）、Go 1.27.4、mygo v1.0.0-beta.14、Chrome 150.0.7871.125、cdx v0.16.15（端口 5299）。

| 项 | 结果 | 证据 |
| --- | --- | --- |
| A1 构建 | 通过 | `go vet ./...`、`go build` OK；二进制 11,552,464 B（~11 MiB） |
| A2 窗口 + 自动登录 | 通过 | 1400×900 窗口；`-probe` Eval：`title=新对话 · CDX`、`hasApp=true`、`readyState=complete`、工作区文本已渲染；截图 `poc/mygo-shell/screenshot.png` |
| A3 干净退出 | 通过 | `App.Quit()` exit 0；WebKit WebContent / Networking / GPU 辅助进程随进程退出；无 crash report |
| B4 工作区 / 会话 | 通过 | 16 个 `.thread-item`；点第一个后 title 变化、`#messages .item` 299 条 |
| B5 SSE | 通过 | `#conn-status` = `已连接`；`typeof SharedWorker === "undefined"` → 走 `app.js` 内 EventSource 回退；lsof 见多条到 :5299 的 ESTABLISHED 连接 |
| B6 图片粘贴 | 通过 | 合成 PNG `paste` 事件：`#attachments` 0 → 1（经 `/api/upload`），截图可见附件缩略图 |
| B7 @ 补全 | 通过 | 输入框 `@app` → `#file-pop` 可见、16 项 |
| B7 下载 | 通过 | `OnWillDownload` / `OnDownloadDone` 触发，`err=nil`，文件内容落盘成功 |
| B7 外链 | 通过（源码核对） | mygo `window.go:2678` 默认 `SetWindowOpenHandler` → `Shell.OpenExternal`；未实点（避免开浏览器标签） |
| 启动时间 | 423 / 550 / 472 ms | `READY-AT`（Eval 轮询到 readyState=complete），中位 ~472 ms |
| C9 内存（空闲 30s） | mygo **~126 MB** vs Chrome 480 MB | `ps -axo rss` 逐进程求和：mygo 41.8+60.8+15.2+11.2 MB；Chrome `--app` 独立 profile 同页 159.7+62.2+51.9+36.1+133.0+48.6 MB |
| B8 流畅度 | 主观通过 | 299 条消息会话滚动 / 切换无明显卡顿（未做帧率量化） |

补充实现说明：`main.go` 为支持自动化验证额外加了 `-probe`（Eval 探测 + 合成事件 + `CapturePage` 截图，仅 PoC 用）；正常模式仍只是 `-url` 打开窗口。

**结论：mygo 在本机（macOS 12.7.6）可行**，且内存约为 Chrome `--app` 的 1/4、冷启动 <0.6s。

**下一步**：按 Ruling 1 另写正式集成 spec（状态目录 / `cdx start` / 读 port+token / `/api/health` / mygo 窗口 + 窗口尺寸记忆 / 单实例 / 应用名与 Dock 图标 / 启动失败错误提示），批准后实现；Chrome `--app` spec 保留为兜底。

> 正式集成 spec 见 `2026-12-19-cdx-app-mygo.md`（待批准）。
