# CDX 模块化重构：公共内核 + 三种界面（CLI / Web UI / Viva 原生桌面）

> 状态：**待批准** · 2026-12-29 · 分支 `refactor/kernel-viva`
>
> 一句话：把现在长在 `internal/web` 里的领域逻辑抽成公共内核 `internal/kernel`；CLI、Web UI、原生桌面（Viva）都只是内核之上的「界面」；`desktop/` 用 Viva 从零重写为**完整实现 Web UI 全部功能**的原生应用（不是 MVP），替换 mygo / WKWebView 壳。

## 1. 背景与现状

`cdx` 现在是「一个守护进程 + 一个 Web UI + 一个 WKWebView 壳」：

| 部分 | 体量 | 问题 |
| --- | --- | --- |
| `internal/web` | 22 个非测试文件 / 6,733 行（测试 4,397 行） | HTTP 处理器、SSE、静态资源、认证、领域逻辑（会话/文件/git/成本/设置/打开器/诊断）全混在一起 |
| `internal/appserver` | 977 行 + 176 行测试 | codex app-server（JSON-RPC）客户端，已经是独立包，保留 |
| `cmd/cdx` | 515 行 | 守护进程生命周期（start/stop/restart/status/run、pid/port/token/日志） |
| `internal/web` 的 `/api/*` | 28 个路径、34 个 handler | 已是事实上的「界面与内核」边界，但形状是 `map[string]any`，没有共享类型 |
| `public/`（Web UI） | `app.js` 11,148 行、`style.css` 4,430 行、`index.html` 411 行；76 个测试文件 / 497 项 | 唯一界面，跑在浏览器里 |
| `desktop/` | 455 行 + 435 行测试（mygo / WKWebView） | 只是把 Web UI 装进一个窗口；依赖 mygo、依赖 WKWebView |

问题：**内核和界面没有边界**——新增一个前端（原生桌面）要么走 HTTP（现在这样），要么把领域逻辑复制一遍；`internal/web` 越写越像一个「什么都管」的大包。

## 2. 目标与非目标

**目标**

1. 抽出**公共内核** `internal/kernel`：领域模型 + 领域服务 + 事件总线，一个纯 Go 库，不依赖 `net/http`、不读 `public/`、不知道任何界面。
2. 三种界面都只是「终端界面」（frontend）：
   - **CLI**：`cmd/cdx/`（守护进程生命周期）+ 通过同一条本机协议访问内核的操作命令；
   - **Web UI**：`internal/web/`（HTTP/SSE 适配器）+ `public/` 静态资源，行为与接口保持兼容；
   - **原生桌面**：`desktop/` 用 Viva 重写，**完整实现 Web UI 的全部功能**（§7 清单逐条），不再是 WKWebView 壳。
3. 新分支 `refactor/kernel-viva` 上完成；期间 `master` 不动。
4. 行为零回归：现有 HTTP API、CLI、Web UI、497 项前端测试、`go test ./...` 全部保持通过。

**非目标（本次不做）**

- 不改 `cmd/cdx-gateway`（dsh-auth 反代桥接）、不改 `internal/appserver`。
- 不新增 Web UI 功能，不改 `/api/*` 的请求/响应形状（只允许新增可选字段）。
- 不做 CLI 的新操作命令（只保证现有命令不变；后续可基于内核扩展）。
- 不做 Viva 的 WebAssembly 浏览器目标（Web 形态继续用现有 JS 前端）。
- 不做移动端 / PWA 相关在桌面端的复刻（桌面不需要 Service Worker 与 manifest 安装）。

## 3. 决策与 Ruling

- **Ruling 1（内核是 Go 库，宿主是唯一的 cdx 守护进程）**：`internal/kernel` 是进程内的 Go 库；`cdx` 守护进程（`cdx start` / `cdx run`）是内核的**唯一宿主**。Web UI、Viva 桌面端、CLI 都通过同一份本机协议（HTTP + SSE，即现有 `/api/*`）访问内核；CLI 另外负责守护进程生命周期（start/stop/restart/status）。
  - 否决「desktop 进程内嵌内核」：那会让桌面端和浏览器端同时跑两个内核，争抢同一个状态目录（`pid/port/token`、`app-server` 子进程、会话状态），产生双份 codex 进程与状态冲突。
  - 桌面端启动时自动确保 `cdx` 守护进程在跑（沿用现 `desktop/service.go` 的逻辑与测试），再走协议。
- **Ruling 2（`/api/*` 是内核的对外契约，形状不变）**：现有 28 个 `/api/*` 路径与 `/api/events` SSE 的请求/响应 JSON 形状**原样保留**；共享的 wire 类型抽到公开包 `api/`（见 Ruling 5），Web 适配器和桌面客户端共用。新增字段必须是可选的。
- **Ruling 3（边界定义）**：
  - **内核**：领域数据 + 领域规则 + 状态持久化 + 事件总线 + OS 集成（打开器/终端/浏览器探测/应用图标）。
  - **Web 适配器（`internal/web`）**：路由、方法校验、JSON 编解码、认证（token/cookie/session）、Host/Origin 校验、CSP/安全头、静态资源（嵌入 `public/`、ETag/304/gzip、manifest/sw/PWA 图标）、multipart 解析。
  - **CLI（`cmd/cdx`）**：进程生命周期、状态目录文件、端口探测、日志轮转、打开浏览器。
  - **桌面端（`desktop/`）**：纯界面 + 本机 HTTP/SSE 客户端 + 宿主进程拉起；不实现任何领域逻辑。
- **Ruling 4（内核不对外稳定）**：`internal/kernel` 仍是 `internal`，可随实现调整；唯一对外稳定的是 `api/` 的 JSON 形状与 `internal/web` 的 HTTP 行为。
- **Ruling 5（共享 wire 类型）**：新建公开包 `api/`（`github.com/yujinping/cdx/api`），只放数据结构与常量，不放逻辑；`internal/web` 用它编码，`desktop` 用它解码。`desktop` 仍是独立 Go module，通过 `replace github.com/yujinping/cdx => ../` 引用（同 motty 对 viva 的做法）。
- **Ruling 6（`desktop/` 是完整功能对齐，不是 MVP）**：Viva 桌面端必须逐条实现 §7.4 的功能清单（以 `docs/usage.md` 为准）。PWA 安装、Service Worker、触屏响应式等 Web-only 项不复刻。
- **Ruling 7（依赖约束）**：内核不新增第三方依赖；新增依赖仅 `github.com/vivaui/viva`（桌面端，`go.mod` 锁定版本），移除 `github.com/egoist/mygo`。
- **Ruling 8（等价与测试策略）**：Stage 1 必须**行为等价**（现有 `internal/web` 测试 + `/api/*` 契约 + Web E2E 基线在重构前后原样通过）；Stage 2 桌面端必须**功能等价**于 Web UI（等价矩阵 `e2e/parity.md`，每条行为 Web 与 Desktop 两侧各有一条 E2E 用例，缺一不算完成）。自动化界面测试统一叫 **E2E**（端到端界面测试，进 CI）；人工验收叫 **UAT**（用户验收测试，`docs/uat.md`）。两者都要，不可互相替代。详见 §9。
- **Ruling 9（阶段可独立合并）**：Stage 1（内核抽取）不改行为，可单独验收；Stage 2（Viva 桌面）替换 mygo；Stage 3 收尾。三个阶段都在 `refactor/kernel-viva` 上顺序提交。

## 4. 目标架构

```
        ┌──────────────────────── 界面层（frontends）────────────────────────┐
        │  CLI (cmd/cdx)      Web UI (public/)       Viva 桌面 (desktop/)     │
        │  进程生命周期       浏览器里跑              原生窗口（Go + Viva）      │
        └──────┬───────────────────┬────────────────────────┬────────────────┘
               │ start/stop/status │ HTTP + SSE (/api/*)    │ HTTP + SSE (/api/*)
               ▼                   ▼                        ▼
      ┌──────────────────────────────────────────────────────────────────────┐
      │ cdx 守护进程（cmd/cdx 宿主）                                            │
      │   internal/web   —— HTTP/SSE 适配器：路由、认证、CSP、静态资源、PWA       │
      │   api/           —— wire 类型（JSON DTO，Web 与桌面共用）                 │
      │   internal/kernel —— 领域服务 + 事件总线（公共内核，纯 Go，无界面概念）      │
      │   internal/appserver —— codex app-server 客户端（内核依赖，不变）          │
      └──────────────────────────────────────────────────────────────────────┘
```

目录（最终形态）：

```
cdx/
├── cmd/cdx/              CLI + 守护进程宿主
├── cmd/cdx-gateway/      不变
├── api/                  公开 wire 类型（新增）
├── internal/kernel/      公共内核（新增；承接原 internal/web 的领域逻辑）
├── internal/web/         Web 适配器（只留 HTTP/SSE/静态/认证）
├── internal/appserver/   不变
├── internal/brandicon/   不变
├── internal/version/     不变
├── public/               Web UI 与静态资源（不变）
└── desktop/              Viva 原生桌面（独立 Go module；替换 mygo 壳）
```

## 5. 内核服务划分（现状 → 内核）

| 内核领域 | 承接的现有文件（`internal/web`） | 职责 |
| --- | --- | --- |
| `threads` | `server.go` 的 `handleThreads*`/`handleState`/部分 `handleBootstrap`、`store.go`、`threadsearch.go`、`threadchanges.go` | 会话列表/搜索/重命名/归档/删除/分叉/压缩/继续/导出、会话变更、pending |
| `conversation` | `server.go` 的 `handleRPC`/`handleRespond`、`internal/appserver` | app-server RPC 代理、审批响应、事件发布/订阅（SSE 事件源） |
| `files` | `store.go`（`ListFiles` 及索引缓存）、`fileview.go`、`filelinks.go`、`md2x.go`、`attach.go` | 文件树与缓存、文件内容/预览、路径链接解析、附件与上传存储、图片 |
| `git` | `git.go`、`gitignore.go` | 仓库探测、状态/差异/分支/切换、gitignore 规则 |
| `usage` | `cost.go`、`usage.go` | token 用量、费用估算、价格覆盖 |
| `settings` | `store.go`（`AppSettings`/`Workspace`/`WorkspaceState`）、`openprefs.go` | 设置/工作区/状态持久化、打开偏好 |
| `skills` | `server.go` 的 `handleSkills` | skills 列表缓存 |
| `openers` | `open_terminal.go`、`open_terminal_process_*.go`、`browsers.go`、`browsericons.go`、`appicons.go` | 外部打开器、终端启动、浏览器探测、应用图标 |
| `diag` | `diag.go`、`server.go` 的 `handleHealth`/`handleCodexVersion`/`handleAudit` | 健康、诊断、版本、审计 |
| `events` | `hub.go` | 事件总线（发布/订阅） |

留在 `internal/web`：`server.go` 的路由与方法校验、`sendJSON`/`sendText`/`fail`、`security.go`（token/cookie/origin）、CSP 与安全头、静态资源（嵌入 `public/`、MIME、ETag/304/gzip、`serveManifest`）、上传的 HTTP 解析、`/api/shutdown` 的进程信号。

**内核约定**：每个服务接受 `context.Context`，返回领域结构体 + 错误；不出现 `http.ResponseWriter`/`*http.Request`；配置（状态目录、codex 路径、版本号）由 `kernel.Config` 注入；不使用包级可变全局状态。

## 6. 协议与共享类型

- `api/` 包只放 JSON DTO（`type Thread struct{…}`, `type Bootstrap struct{…}`, `type SSEEvent struct{…}` 等）、枚举常量、路径常量。
- `internal/web` 用 `api` 类型编码响应（或保持现有 `map` 但用契约测试锁定与 `api` 类型一致）；`desktop/cdxclient` 用同一类型解码。
- 事件流：`GET /api/events`（SSE），事件名与载荷形状不变。
- **契约测试**：`api` 包为每个主要响应留 golden JSON；`internal/web` 测试断言真实响应能解成 `api` 类型且字段一致；`desktop` 客户端测试用同一份 golden 文件解析。

## 7. Viva 原生桌面（`desktop/`）

### 7.1 结构

```
desktop/
├── go.mod                  module github.com/yujinping/cdx/desktop（viva + replace 根模块）
├── main.go                 入口：单实例、窗口、原生菜单、快捷键、启动/连接守护进程
├── cdxclient/              HTTP + SSE 客户端（用 api/ 类型）：状态目录 token/port 读取、重连
├── app/                    应用模型：会话/消息状态、事件应用、路由、设置
├── ui/                     Viva 界面：侧栏、会话区、输入框、右栏、审批、设置、图片预览…
└── platform/               单实例锁、窗口状态记忆、菜单、拉起 cdx、打包脚本
```

- 复用现 `desktop/service.go` 的守护进程拉起逻辑（查 `CDX_BIN` → 同目录 → PATH → `/usr/local/bin`，补 PATH，`$HOME` 工作目录，`CDX_NO_OPEN=1 cdx start`，读端口与 token，`-` 状态目录环境变量一致），`service_test.go` 的用例保留。
- Viva 版本在 `desktop/go.mod` 锁定（当前 v0.7.x）；`go build` 用 `viva build`（strip/trimpath，macOS minos 12.0）。

### 7.2 启动与连接

1. 启动 → 单实例锁 → 读窗口状态 → 确保 `cdx` 守护进程运行 → 确认 `/api/health` → 打开主窗口。
2. 全量数据来自 `/api/bootstrap` + `/api/events`（SSE）；断线时顶部提示并自动重连，恢复后重新拉取（与 Web UI 行为一致）。
3. 退出桌面端不停止 `cdx` 守护进程（与现行为一致）。

### 7.3 与 Web UI 等价的行为要求

- 所有数据经由 §6 的协议获取，不在桌面端重新实现领域逻辑（不直接读状态目录的业务文件、不起 `codex` 子进程）。
- 主题（深/浅）与窗口状态持久化在本地；与 Web UI 的 `localStorage` 偏好互不影响（桌面端自有配置）。
- 文本渲染用 Viva 的 `ui/markdown` + `ui/codeeditor`（源码视图/编辑器）+ `components.CodeDiff`（改动）；语法高亮自写轻量 lexer（覆盖常用语言，其余纯文本兜底）。

### 7.4 功能清单（必须 1:1 完整实现，以 `docs/usage.md` 为准）

| # | 功能域 | 必须实现的内容 |
| --- | --- | --- |
| 1 | 对话 | 新对话（Cmd+N）、工作区添加/移除/切换/置顶/复制路径/文件管理器显示、发送/Shift+Enter/Cmd+Enter、排队与移除、停止（Cmd+.）、@ 文件补全、选区「引用」气泡与右键引用、输入框右键剪切/复制/粘贴（图片按附件加入、去重提示）、文件链接与直接打开/打开方式、回合中产物即时更新、`/` `$` 技能补全与转换、步骤条（悬停摘要/点击跳转/高亮）、过程折叠（运行中计时/暂无输出/可关闭） |
| 2 | 模型与权限 | 模型、推理强度、权限三档（仅可查看/工作区内修改/完全权限+勾选确认+顶部红色提示条）；下拉框键盘操作 |
| 3 | 编辑与跳转 | 消息编辑重发（服务端分叉会话、原文回填、首条消息新开会话）、`path:line` 链接跳转与高亮 |
| 4 | 右侧面板·文件树 | 懒加载展开、文件类型图标、单击预览、Shift+单击插入 `@相对路径`、文件/文件夹右键菜单（添加到会话/复制相对路径/复制绝对路径/打开文件/在文件管理器显示）、工作区根行菜单、`.gitignore` 隐藏开关、当前工作区切换刷新 |
| 5 | 右侧面板·变更 | 「设置 → 常规 → 右侧栏显示变更」开关、Git 状态（分支、领先/落后）、分组（已暂存/更改/未跟踪/冲突）、增删行数、点击新开改动标签（同文件不重复）、版本切换（工作区/已暂存）、重命名原路径、二进制提示、刷新、非 Git 回退到会话写入文件 |
| 6 | 文件预览 | Markdown 预览/源码切换、行号、常见语言语法高亮、图片（缩放/平移）、>400KB 或 >15000 行降级纯文本、选区右键复制/添加到对话 |
| 7 | 标签栏 | 固定「变更」「文件」+ 可关闭的文件/改动标签、中键关闭、右键菜单、关闭后切相邻、刷新/展开铺满（Esc 恢复）/关闭侧栏、拖动调宽（最小 280）/双击恢复 300 |
| 8 | Git 分支 | 新会话前的工作区下拉与分支切换、会话开始后只读、AI 自行切换后回合结束刷新、切换失败提示原始原因 |
| 9 | 侧栏 | 收起为胶囊/展开、拖动调宽（最小 240）/双击恢复 288、Codex 版本+连接状态、缺 Key/登录未知徽章 |
| 10 | 主题 | 深/浅切换并持久化 |
| 11 | 图片 | 粘贴/拖拽附件（PNG/JPEG/GIF/WebP ≤10MB 最多 6 张）、上传、图片预览放大 |
| 12 | 会话管理 | 搜索（服务端 `thread/list searchTerm`）、视图选项（排序/筛选/刷新）、无限滚动、Cmd+K 快速切换浮层、Alt+↑/↓ 相邻会话、会话行菜单（重命名/分叉/压缩/导出 Markdown·JSON/复制 resume/归档/删除）、未读与运行中状态、标题自动跟随轮次与「短指令不改标题」 |
| 13 | 用量与优化 | 轮次/累计/缓存命中/上下文胶囊（点击切换、悬停绝对值）、花费显示开关、设置面板（常规/优化）、配置体检与一键写入（版本校验+备份）、价格覆盖说明 |
| 14 | 审批 | 审批卡片（多条并列、标会话）、高风险模式标注、允许一次/始终允许/本会话允许/拒绝/取消回合、Esc 拒绝最靠前一条、审计写入 |
| 15 | 输出 | 思考折叠、命令输出折叠与「输出 N 行 · exit 0」、运行中展开、展开状态记忆、流式原地更新、文件改动 diff 着色、复制按钮、上下文占比与生成速度、点击图片放大 |
| 16 | 快捷键 | Cmd/Ctrl+N、K、F、Alt+↑/↓、Cmd/Ctrl+Enter、Cmd/Ctrl+.、Esc 的完整语义（同 `docs/usage.md` 快捷键表） |
| 17 | 错误与重连 | 主区域错误条（原因+重试+关闭）、切会话/成功自动消失、断线提示与重连、短 toast |
| 18 | 诊断 | `GET /api/diag` 的诊断信息可用（桌面端提供等价展示：内存/进程/已加载条目） |

Web-only（不复刻）：PWA 安装、Service Worker、manifest、触屏/移动响应式布局、标签页 favicon 角标（改为桌面 Dock 徽标或窗口标题）。

### 7.5 桌面特有

- 单实例（再次打开唤醒已有窗口）、窗口尺寸/位置记忆、`Cmd+Q`、无地址栏。
- 原生菜单栏：应用菜单、编辑菜单（复制/粘贴/全选撤销等标准项）、视图、窗口、帮助；macOS 上菜单与会话快捷键不冲突。
- 系统通知（对应 Web 的桌面通知设置，默认关闭）。
- Dock 徽标/窗口标题显示未读计数（对应 Web 的 `●`/`●N`）。

### 7.6 打包与 CI

- 产物与命名不变：`desktop/dist/cdx-desktop.app`、`cdx-desktop.dmg`，bundle id `top.yujinping.cdx`；内嵌 universal（amd64 + arm64）的 `cdx` 与桌面主程序。
- 打包脚本沿用 `desktop/build-app.sh` + `desktop/package-dmg.sh` 的流程：`viva build --target darwin --arch amd64|arm64` → `lipo` 合并 → `vtool` minos 12.0 → `public/icon-macos-1024.png` 生成 `AppIcon.icns` → Info.plist → ad-hoc 签名 → dmg。
- `.github/workflows/desktop.yml`、`release.yml` 的 desktop job 改走新构建；`test.yml` 增加 `cd desktop && go vet ./... && go test ./...`（含 headless 测试）。
- 体积：单架构 stripped 目标 8–12 MiB；dmg 目标 ≤ 40 MiB（现状 31.6 MiB universal）。构建后记录实测。

## 8. 分阶段实施

### Stage 1 — 内核抽取（不改行为）

1. 建 `internal/kernel`（按 §5 的服务划分）与 `api/`。
2. 逐个把 `internal/web` 的领域文件搬进 `internal/kernel`（连带它们的测试），把 `internal/web` 的 handler 改成调用内核；`hub.go` 归 `kernel/events`，`security.go` 留下。
3. 生成 `api/` 的 wire 类型与 golden JSON；`internal/web` 契约测试；`desktop` 之后才用。
4. **验收**：`go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`（497 项）全绿；**Web E2E 基线（§9.3）重构前后原样通过（用例零改动）**；`/api/*` 响应形状逐字段不变；`cdx run` 行为不变。

### Stage 2 — Viva 原生桌面（完整实现）

1. `desktop/` 重写：`cdxclient`（协议客户端 + 重连）→ `app`（模型）→ `ui`（§7.4 全部功能）→ `platform`（单实例/窗口/菜单/拉起守护进程）。
2. 删除 mygo 依赖与 WKWebView 相关代码；保留并移植 `service.go`/`service_test.go` 的守护进程拉起逻辑。
3. 打包脚本与 workflow 切到 Viva 构建；`test.yml` 增加 desktop 测试。
4. **验收**：`go vet ./...`、`go test ./...`（含 `viva vet`、headless 测试）通过；**Desktop E2E 全绿、等价矩阵 `e2e/parity.md` 所有条目 Web/Desktop 两侧通过**；`VERSION=x.y.z ./desktop/package-dmg.sh` 产出 dmg 并在 macOS 12 上安装、启动、连上本机 `cdx` 守护进程；记录体积；UAT 清单交用户逐条确认。

### Stage 3 — 收尾

- 更新 `docs/usage.md`（桌面应用章节改为 Viva 原生实现）、`README`、`AGENTS.md`、`CHANGELOG.md`。
- `internal/web` 清理遗留的领域代码；确认已无 mygo 引用。
- 更新 `docs/development.md`（模块结构与构建命令）。

## 9. 等价性与界面测试（E2E + UAT）

### 9.1 等价性要求（硬性）

- **重构等价（Stage 1）**：行为等价、对外契约不变——`/api/*` 与 `/api/events` 的 JSON/SSE 形状、CLI 命令与输出、Web UI 交互与文案、状态目录文件布局、环境变量。等价必须由**同一套测试在重构前后都通过**证明：Stage 1 开工前先建立 Web E2E 基线，抽取完成后用例不加不减、原样通过。
- **桌面端等价（Stage 2）**：Viva 桌面端对 Web UI 的**功能等价**——`docs/usage.md` 的每条行为对应「等价矩阵」一个条目（唯一 ID），每条在 Web 与 Desktop 两侧各有一条自动化 E2E 用例（或引用下层测试并注明为什么等价），缺一条不算完成。
- 等价不等于像素级一致：视觉用 Viva 主题体系，但**交互语义**（快捷键、状态、文案含义、数据来源、边界提示）必须一致。

### 9.2 名词与分层：E2E 还是 UAT

两者**都要**，名字分开用：

| 层 | 名称 | 范围 | 自动化 | 落地 |
| --- | --- | --- | --- | --- |
| 1 | 单元 / 静态测试 | Go 测试、`node --test public/*.test.mjs`（497 项） | 是 | 现有，保留 |
| 2 | **E2E（端到端界面测试）** | 起真实 cdx 守护进程 + 假 codex（`CODEX_BIN`）+ 真实界面（Web：无头浏览器；Desktop：Viva headless），模拟点击/键盘/输入，断言屏幕与 `/api` 状态 | 是，进 CI | 本 spec 新增 |
| 3 | **UAT（用户验收测试）** | 发布前人工按清单逐条勾验（真 codex、真窗口） | 否 | 本 spec 新增 |

- **E2E = 自动化的界面端到端测试**；**UAT = 人工的用户验收测试**。E2E 每次提交跑，UAT 发版前由用户做，二者不可互相替代。

### 9.3 等价矩阵与 E2E 装置

- **等价矩阵**：`e2e/parity.md`——一行一条行为：ID（如 `CHAT-01`）、`docs/usage.md` 出处、Web 用例、Desktop 用例、级别（P0/P1）。§7.4 的 18 组全部要落到矩阵里。
- **假 app-server**：`e2e/fake-codex`（由 `internal/web/server_test.go` 里的 `fakeCodex` 演进为独立脚本），按场景脚本输出（正常回答/流式/审批/工具调用/命令输出/错误/搜索）；测试用临时 `CDX_STATE_DIR`、临时端口、`CODEX_BIN` 指向它。
- **Web E2E**：`e2e/web/`，Playwright（headless Chromium）+ 真 `cdx` 守护进程；`package.json` 只用于 E2E（`npm ci` 只在 CI 用），前端仍保持零构建。
- **Desktop E2E**：`desktop/e2e/`，Viva headless（`-tags vivahead`、`VIVA_HEADLESS=1`）：驱动真实页面模型的点击/输入/焦点/滚动 + `layout`/`tree`/`expect` 断言画面，同时连真的 `cdx` 守护进程 + 假 codex（走 HTTP + SSE，与正式运行同一条路）。
- **P0 必有用例（起步集，最终以矩阵为准）**：`CHAT-01` 新会话发送→流式→完成；`CHAT-02` 排队/停止（Cmd+.）；`CHAT-03` @ 补全插入；`CHAT-04` 编辑重发（分叉）；`APPROVAL-01` 审批→允许一次/拒绝；`TABS-01` 打开/关闭文件与改动标签（相邻切换、中键）；`FILES-01` 文件树展开+预览+右键菜单；`CHANGES-01` 变更分组+diff 标签+版本切换；`GIT-01` 分支显示/切换；`SEARCH-01` 会话内搜索跳转；`SWITCH-01` Cmd+K 切换会话；`SETTINGS-01` 设置开关持久化；`IMG-01` 粘贴/拖入图片附件；`ERR-01` 错误条+重试；`THEME-01` 深浅切换；`DIAG-01` 诊断。
- **只能 UAT 的部分**（明确不进 E2E）：中文输入法、真实窗口管理（最小化/全屏/多屏/窗口状态恢复）、系统通知、Dock 徽标、真实 GPU 渲染观感、真实 codex 模型的回答质量。

### 9.4 UAT 清单

- `docs/uat.md`：每条含「前置条件 / 步骤 / 预期」，按 §7.4 的 18 组组织 + Stage 1 的 Web 回归项。
- 发布前由用户逐条勾选；未勾完不发版（对应 AGENTS.md「本地测试确认前不得提交推送发版」）。

### 9.5 验收标准（总）

1. `go vet ./...`、`go test ./...` 全绿；`node --test public/*.test.mjs` 497 项全绿。
2. 契约测试：`/api/*`、`/api/events` 形状不变（`api/` golden 对比）。
3. **Web E2E 与 Desktop E2E 在 CI 全绿**，等价矩阵每一行两侧都有用例并通过。
4. Stage 1 重构前后，同一套 Web E2E 基线用例原样通过（用例零改动）。
5. UAT 清单由用户逐条确认。
6. `cdx` 体积变化 ≤ ±5%；桌面 dmg 实测记录（目标 ≤ 40 MiB）。
7. `cdx start/stop/restart/status/run/version` 行为不变。

## 10. 文件级改动

| 文件/目录 | 改动 |
| --- | --- |
| `internal/kernel/**` | 新建：领域服务 + 事件总线（承接 §5 所列文件） |
| `api/**` | 新建：wire DTO、golden JSON 契约 |
| `internal/web/*.go` | 领域文件移出；只剩路由/编解码/认证/静态/CSP/SSE 适配 |
| `internal/web/*_test.go` | 领域测试随文件迁移；HTTP 级测试保留 |
| `cmd/cdx/main.go` | 随内核/适配器接线调整（行为不变） |
| `desktop/**` | Viva 重写（`main.go`、`cdxclient/`、`app/`、`ui/`、`platform/`），删除 mygo 相关；保留守护进程拉起逻辑 |
| `desktop/go.mod`, `desktop/go.sum` | 去 mygo，加 viva 与根模块 replace |
| `desktop/build-app.sh`, `desktop/package-dmg.sh` | Viva 构建命令、lipo/vtool/icon/Info.plist/签名 |
| `e2e/**` | 新建：等价矩阵 `e2e/parity.md`、假 app-server `e2e/fake-codex`、Web E2E（Playwright） |
| `desktop/e2e/**` | 新建：Desktop E2E（Viva headless，用例按等价矩阵 ID 命名） |
| `package.json`, `package-lock.json` | 新建：仅 E2E 的 Playwright 依赖（不进前端构建） |
| `docs/uat.md` | 新建：UAT 手工验收清单（按 §7.4 的 18 组） |
| `.github/workflows/*.yml` | desktop/release/test 流水线适配；test 增加 Web E2E 与 Desktop E2E job |
| `docs/usage.md`, `docs/development.md`, `README*`, `AGENTS.md`, `CHANGELOG.md` | 文档更新 |

## 11. 风险与回退

- **内核抽取引入回归**：以现有 `internal/web` 测试为契约，Stage 1 单独验收、可单独回退；`api/` 只在 Stage 2 起被桌面端使用。
- **Viva 框架尚年轻（v0.7.x，pre-1.0）**：`desktop/go.mod` 锁定版本；界面层与协议客户端分离，若需更换框架只重写 `ui/`。
- **桌面端与浏览器端并存**：桌面端是守护进程的客户端，不存在两个内核；断线重连沿用 `/api/health` + SSE 重连。
- **代码编辑器/高亮能力差**：先用 Viva `ui/codeeditor` + 轻量 lexer 覆盖常用语言，其余纯文本兜底（与 Web 的「按需加载语言」语义一致）。
- **体积**：若超过 40 MiB，先裁掉未使用组件、复用轻量 lexer，不引入大依赖。
- **PWA 用户**：Web UI 继续可用，PWA 不受影响；桌面端替换后旧 mygo 壳停止维护。
