# Viva 原生桌面（Stage 2）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 用 Viva v0.7.2 把 `desktop/` 重写为原生桌面应用（不是 MVP）：完整等价 `docs/usage.md` 的 18 组功能（spec §7.4），只通过 `/api/*` + `/api/events` 与 `cdx` 守护进程通信，配 Desktop E2E、等价矩阵与 UAT 清单。

**Architecture:** `desktop/` 是独立 Go 模块（`github.com/yujinping/cdx/desktop`，`replace` 根模块以复用 `api/` DTO）。四层：`platform`（守护进程拉起/单实例/窗口状态/原生菜单/通知/剪贴板/本地配置）→ `cdxclient`（HTTP + SSE，api/ 类型）→ `app`（纯 Go 状态模型与事件归约，不 import Viva）→ `ui`（Viva 页面，每帧从模型声明）。页面是 `func (m *Model) page()`，事件从后台线程经 `app.Delivery` 进入窗口线程。

**Tech Stack:** Go 1.27.4（desktop 模块）、Viva v0.7.2（`github.com/vivaui/viva`）、`viva build/vet`（CLI 在 `/Users/yujinping/.local/bin/viva`，或 `go tool viva`）。

**Spec:** `docs/superpowers/specs/2026-12-29-kernel-modularization-and-viva-desktop.md`（§7、§9）
**Viva API 速查（实现前先读）:** `.superpowers/sdd/2026-12-29-kernel-viva/viva-api.md`（140 个已核实符号 + 缺口清单）
**Viva 编程模型权威说明:** `viva init` 模板的 `AGENTS.md`（`/tmp/viva-init-probe/hello/AGENTS.md`；若丢失用 `cd /tmp && viva init ref && cat ref/AGENTS.md` 重建）

## Global Constraints

- 桌面端**只**消费 `/api/*` 与 `/api/events`（`api/` DTO）；**不**直接读 `CDX_STATE_DIR` 的业务文件（只读 `cdx.port` / `token`）、**不**起 `codex` 子进程、不复制领域逻辑（git 解析/文件索引/审批/花费都走内核）。
- `desktop` 不得 import `internal/kernel`、`internal/web`、`internal/appserver`（测试里也不要）；只 import `api` 与标准库 + viva。
- 根模块（`go.mod`、`internal/**`、`api/**`、`public/**`）在 Stage 2 中**不改**（需要新端点时先在 `questions.md` 登记，并自裁为「用现有端点组合」）。
- 每帧只读模型；点击处理写在控件声明处；不得在 page 里起 goroutine/定时器；后台结果经 `app.Delivery.Post` / `ui.Effect`。
- 每个任务 TDD：先写失败测试，再最小实现；交付前 `cd desktop && go vet ./... && go test ./... && viva vet`。
- 提交信息 `feat|fix|perf|docs|chore|refactor|test(desktop): 中文`；不推送、不打 tag。
- 并行：文件所有权不重叠才并行（并发上限 3）；`desktop/ui/model.go`、`desktop/main.go`、`desktop/go.mod`、`desktop/go.sum`、`desktop/viva.toml`、`e2e/parity.md` 为共享文件，串行修改。
- Web-only 不复刻：PWA 安装、Service Worker、manifest、触屏移动布局、favicon 角标（改 Dock 徽标 + 窗口标题）。

## 文件结构（Stage 2 完成后）

```
desktop/
├── go.mod / go.sum / viva.toml       module + viva v0.7.2 (tool) + replace ../ ; app id top.yujinping.cdx
├── main.go                           flag(--version/--help) → 单实例 → 窗口 → 连接守护进程 → RunApplication
├── main_headless.go                  //go:build vivahead → import _ "github.com/vivaui/viva/headless/auto"
├── platform/                         守护进程与 OS 集成（不 import ui）
│   ├── daemon.go / daemon_test.go    由 service.go 迁入：findCDX / resolveStateDir / runStart / readPortToken / waitHealthy
│   ├── endpoint.go                   Endpoint{Base, Token} + 从 state dir 读取 + CDX_URL 覆盖（E2E 用）
│   ├── localconfig.go / *_test.go    桌面自有配置 JSON：主题、窗口位置尺寸、侧栏/右栏宽度与收起、显示花费等
│   ├── single.go / *_test.go         单实例锁（app/singleinstance）
│   ├── appmenu.go                    原生菜单（应用/编辑/视图/窗口/帮助）
│   ├── dock.go                       未读徽标/窗口标题/系统通知
│   └── system.go                     剪贴板图片、文件拖入、打开/显示/终端（走内核 HTTP）
├── cdxclient/                        HTTP + SSE 客户端（api/ 类型）
│   ├── client.go / client_test.go    Get/Post + 每个端点的类型化方法
│   ├── sse.go / sse_test.go          /api/events 解析 + 指数退避重连 + 断线/恢复回调
│   └── upload.go                     图片上传（multipart）与 /api/image 取图
├── app/                              纯 Go 模型（不 import viva/ui）
│   ├── backend.go                    Backend 接口（cdxclient 实现；测试用 fake）
│   ├── state.go / state_test.go      State 根结构与派生查询
│   ├── events.go / events_test.go    SSE 事件 → 状态（流式、item/turn、approvals、thread/status…）
│   ├── threads.go                    会话列表/排序/筛选/搜索/未读/标题策略/无限滚动
│   ├── conversation.go               当前会话：分页、加载更早、裁剪 120 轮、错误、重试、停止
│   ├── composer.go                   draft、排队、发送、编辑重发、@ 补全、/ $ 技能、引用
│   ├── panels.go                     右栏：标签、文件树、变更、文件预览、diff 版本切换
│   ├── settings.go                   设置（服务端 settings.json）+ 本地偏好
│   ├── usage.go                      用量胶囊（tok/缓存/上下文）、花费、成本体检
│   ├── approvals.go                  审批卡片 + Esc 拒绝最靠前 + 审计提示
│   ├── search.go                     会话内搜索、Cmd+K 过滤
│   ├── errors.go                     toast、错误条、重连状态
│   └── actions.go                    顶层动作（新会话/切会话/发送/停止/审批/重命名/分叉/归档/删除…）
├── ui/                               Viva 页面
│   ├── model.go                      Model{*app.State, Backend, Delivery} + page() + 快捷键
│   ├── shell.go                      三段布局（侧栏 | 会话 | 右栏）+ 顶栏 + 错误条 + 断线提示
│   ├── sidebar.go                    侧栏（工作区树/会话列表/搜索/视图选项/胶囊/调宽/底栏）
│   ├── chat.go                       会话区（消息流、步骤条、过程折叠、轮次列表）
│   ├── message.go                    消息渲染（Markdown、代码块、diff 卡片、命令输出、思考、图片、复制/引用）
│   ├── composer.go                   输入框（发送/排队/停止、@ 补全、技能、模型/权限、分支行、用量胶囊）
│   ├── rightpanel.go                 右栏（标签栏、文件树、变更、文件预览、diff 预览、调宽、铺满）
│   ├── overlays.go                   设置/审批/搜索条/命令面板/图片预览/诊断/上下文菜单
│   ├── syntax/                       轻量 lexer（常见语言）+ diff 行构建
│   │   ├── lexer.go / lexer_test.go
│   │   └── diff.go / diff_test.go     git diff 文本 → left/right 或 CodeDiffRow
│   ├── icons.go + assets/icons/*.svg viva icons 生成的 gfx.Icon + 文件类型图标映射
│   └── *_test.go                     app.Driver / headless.Open 组件级测试
└── e2e/                              Desktop E2E（真实 cdx 守护进程 + e2e/fake-codex）
    ├── harness.go                    起/停守护进程（临时 CDX_STATE_DIR、CODEX_BIN=fake_codex.py），返回 Backend
    └── *_test.go                     对应 e2e/parity.md Desktop 列的 P0 用例
```

---

### Task 1: desktop 模块接线 + `platform/daemon` 迁移

**Files:**
- Modify: `desktop/go.mod`（加 `require github.com/vivaui/viva v0.7.2`、`tool github.com/vivaui/viva/cmd/viva`、`require github.com/yujinping/cdx v0.0.0` + `replace github.com/yujinping/cdx => ../`）
- Create: `desktop/viva.toml`（`[app] name="cdx-desktop" id="top.yujinping.cdx"`、`[mac] min_system="12.0"`）
- Move: `desktop/service.go` → `desktop/platform/daemon.go`、`desktop/service_test.go` → `desktop/platform/daemon_test.go`（`package platform`，导出 `Run(deps Deps) (Endpoint, error)`、`DefaultDeps()`）
- Create: `desktop/platform/endpoint.go`（`type Endpoint struct{ Base, Token string; Port int }`；`Endpoint.URL()`；`FromEnv()` 支持 `CDX_URL`/`CDX_BASE`+`CDX_TOKEN` 覆盖）
- Rewrite: `desktop/main.go` → 最小 Viva 窗口（`desktop.Run(app.Config{Title:"CDX",Width:1200,Height:800}, ui.PageConfig{View: m.page})`，显示「CDX 正在连接…」占位 + 错误文本），保留 `--version/--help`
- Create: `desktop/main_headless.go`（`//go:build vivahead`）

**Interfaces:**
```go
package platform
type Deps struct{ Getenv func(string) string; Home func() (string, error); ExeDir string; IsExec func(string) bool; LookPath func(string) (string, error); Environ func() []string; RunCmd func(dir, name string, args, env []string) (string, string, error); Client *http.Client; Sleep func(time.Duration); Timeout, Poll time.Duration }
func DefaultDeps() Deps
func Run(deps Deps) (Endpoint, error)      // 原 run()，返回可拼 URL 的 endpoint
func FromEnv(getenv func(string) string) (Endpoint, bool)   // CDX_URL=http://127.0.0.1:port/?token=... 或 CDX_BASE+CDX_TOKEN
```

- [ ] Step 1: 写失败测试 `platform/endpoint_test.go`：`FromEnv` 解析 `CDX_URL`（含 token）与 `CDX_BASE`+`CDX_TOKEN`，`URL()` 生成带 token 的地址。
- [ ] Step 2: `git mv` 迁移并导出；原有 `service_test.go` 用例语义不变（只改包名/导出名）。
- [ ] Step 3: `go.mod` 加 viva + replace 根模块；`go vet ./... && go test ./... && viva vet`；`viva build --arch amd64 -o /tmp/cdx-desktop-probe` 成功。
- [ ] Step 4: 提交 `feat(desktop): Viva 骨架与 platform/daemon 迁移`。

---

### Task 2: `desktop/cdxclient`（HTTP + SSE）

**Files:**
- Create: `desktop/cdxclient/client.go`、`sse.go`、`upload.go`、`client_test.go`、`sse_test.go`

**Interfaces（全部返回 `api` 包类型）:**
```go
type Client struct{ Base, Token string; HTTP *http.Client }
func New(e platform.Endpoint) *Client
func (c *Client) Get(ctx context.Context, path string, q url.Values, out any) error
func (c *Client) Post(ctx context.Context, path string, body, out any) error
func (c *Client) Do(ctx context.Context, method, path string, body io.Reader, contentType string, out any) error
// 类型化方法（每个 /api/* 端点一个）：Health / Bootstrap / CodexVersion / Diag / Pending / State /
// Threads(q api.ThreadsQuery) / ThreadSearch / ThreadUsage / ThreadChanges / ThreadAction /
// FS / Files / File / ResolveFiles / Md2xPreview / GitStatus / GitDiff / GitBranches / GitCheckout /
// Skills / Cost / CostApply / Workspaces / Settings / SaveSettings / RPC / Respond / Audit /
// Upload / Image / Open / OpenTerminal / Reveal / AppIcon / Shutdown
func (c *Client) Events(ctx context.Context, onEvent func(api.Event), onStatus func(Status)) error
```

- `Events`：GET `/api/events`（`Accept: text/event-stream`、`X-Auth-Token`），逐行解析 `data: {json}`；`api.Event` 字段见 `internal/web` 的 SSE 广播（`method`/`params`…）；断线后指数退避（200ms → 5s 上限）重连，`onStatus(Connecting|Connected|Disconnected)` 通知。
- 错误：非 2xx 解析 `api.ErrorResponse` → `*api.Error`（含 `code`/`message`/`status`）。

- [ ] Step 1: 写失败测试 `client_test.go`：`httptest.NewServer` 回放 `api/testdata/*.json` golden，逐个方法断言解码成功；错误路径断言 `*api.Error`。
- [ ] Step 2: `sse_test.go`：httptest 推 3 条事件后断开，断言回调顺序 + 自动重连（第二次连接收到 1 条）+ 状态序列。
- [ ] Step 3: 实现；`go vet ./... && go test ./...`。
- [ ] Step 4: 提交 `feat(desktop): cdxclient HTTP/SSE 客户端`。

---

### Task 3: `desktop/app` 模型（会话与事件）

**Files:**
- Create: `desktop/app/backend.go`、`state.go`、`events.go`、`conversation.go`、`threads.go`、`actions.go` + 对应 `*_test.go`

**Interfaces:**
```go
package app
type Backend interface {   // cdxclient.Client 满足；测试用 fakeBackend
	Health(ctx) (api.Health, error)
	Bootstrap(ctx) (api.Bootstrap, error)
	Threads(ctx, api.ThreadsQuery) (api.ThreadsResponse, error)
	ThreadSearch(ctx, threadID, q string, limit int) (api.ThreadSearchResponse, error)
	ThreadUsage(ctx, api.ThreadUsageQuery) (api.ThreadUsageResponse, error)
	ThreadChanges(ctx, cwd string) (api.ThreadChangesResponse, error)
	Settings(ctx) (api.SettingsResponse, error)
	SaveSettings(ctx, api.Settings) error
	Workspaces(ctx) (api.WorkspacesResponse, error)
	GitStatus(ctx, cwd) / GitDiff(ctx, cwd, path, version) / GitBranches(ctx, cwd) / GitCheckout(ctx, cwd, branch)
	FS(ctx, path) / Files(ctx, cwd, q) / File(ctx, cwd, path, opts) / DirTree(cwd)
	Skills(ctx, cwd) (api.SkillsResponse, error)
	Cost(ctx) (api.CostResponse, error); CostApply(ctx, keys []string) (api.CostResponse, error)
	RPC(ctx, method string, params any) (json.RawMessage, error)
	Respond(ctx, id string, result any, rpcErr any) error
	ThreadAction(ctx, threadID, action string, body any) error
	Events(ctx, onEvent, onStatus) error
	UploadImage(ctx, name string, data []byte) (api.UploadResponse, error)
	ImageBytes(ctx, path string) ([]byte, error)
	Diag(ctx) (api.DiagResponse, error)
	Open(ctx, api.OpenRequest) error; Reveal(ctx, path) error; OpenTerminal(ctx, cwd) error
	OpenersDefault(ctx, api.OpenerDefaultRequest) error
}
type State struct { ... }         // 见下
func New(b Backend, local LocalPrefs) *State
func (s *State) ApplyEvent(ev api.Event)          // 幂等；未知 method 忽略
func (s *State) LoadBootstrap(ctx) error          // bootstrap + pending + settings + workspaces + threads
func (s *State) OpenThread(ctx, id string) error  // 加载最近 40 轮；切换竞态只采用最后一次
func (s *State) LoadEarlier(ctx) error            // 前插更早 40 轮
```
`State` 关键字段（派生数据用方法）：`Conn ConnStatus`、`Threads []ThreadRow`（含 unread/running/title/workspace/updatedAt/usage）、`Current *Conversation`（`Turns []Turn`、`HasEarlier`、`LoadedCount`、`Draft`、`Queue []string`、`Editing`）、`Pending []api.PendingRequest`、`Settings api.Settings`、`Workspaces`、`Git`、`Skills`、`Toasts`、`Banner *ErrorBanner`、`Unread int`。

- [ ] Step 1: 写失败测试 `events_test.go`：从 `e2e/fake-codex` 真实事件的形状（参考 `internal/web/server_test.go` 的 fakeCodex 与 `public/*.test.mjs`）驱动 reducer：`item/agentMessage/delta` 流式追加、`item/completed` 替换、`turn/completed` 收尾并清 queue、审批请求出现/应答后消失、`skills/changed` 清缓存。
- [ ] Step 2: 写失败测试 `threads_test.go`：排序（最近更新/按名称）、筛选（归档）、标题策略（短指令不改标题）、未读计数、Cmd+K 过滤。
- [ ] Step 3: 写失败测试 `conversation_test.go`：分页（40 轮）、最多 120 轮裁剪（保留最新、不裁运行中）、切换竞态（后发先至只采用最后一次）。
- [ ] Step 4: 实现；`go vet ./... && go test ./...`。
- [ ] Step 5: 提交 `feat(desktop): app 状态模型与事件归约`。

---

### Task 4: `desktop/app` 模型（侧栏/右栏/设置/用量/审批/搜索/错误）

**Files:**
- Create: `desktop/app/panels.go`、`settings.go`、`usage.go`、`approvals.go`、`search.go`、`errors.go`、`local.go` + 对应 `*_test.go`

**Interfaces:**
- `panels.go`: `RightPanel{Tabs []Tab; Active string; OpenFile(path) / OpenDiff(path); CloseTab; CycleNext; Files TreeState (懒惰展开 Nodes); Changes Grouped; FileView; DiffVersion}`；`EnsureChangesLoaded`、`RefreshCurrentTab`、`InsertAtRef`（Shift+单击 → `@相对路径`）。
- `settings.go`: 服务端三项（`GitIgnoreFilter`、`ShowChanges`、`SkipShortTitle`）+ 本地偏好（`ShowCost`、`CacheBreakWarn`、`Theme`、`SidebarWidth/Collapsed`、`RightWidth`、`Notify`、`UsageCapsule`）。`Save(ctx)` 走 `POST /api/settings`。
- `usage.go`: 胶囊三选一（`tok`/缓存/上下文）、`CostSummary`（本轮/累计/缓存已省）、`CostApply(keys)` 配置体检写入（版本校验+备份由内核做，见 `/api/cost/apply`）。
- `approvals.go`: `Approve(index, decision)`（once/always/session/deny/cancel-turn）→ `Respond`；`DenyFirstEsc()` 跳过需要表单的请求；高风险模式标注。
- `search.go`: 会话内搜索（`ThreadSearch`）+ 命中跳转定位（`JumpTarget`）、Cmd+K 过滤结果。
- `errors.go`: `Banner{Push/Retry/Dismiss}`、`Toast`（短提示）、`ConnStatus` 变化 → 断线提示。

- [ ] Step 1: 每个文件先写失败测试（fake Backend 注入），覆盖：标签打开/不重复/相邻切换/中键关闭、变更分组与版本切换、`.gitignore` 开关立即生效、`Save` 调用正确 body、胶囊切换与悬停绝对值、审批应答后 Pending 清空、Esc 只拒最靠前一条、搜索命中带轮次与角色、错误条 retry 调同一动作。
- [ ] Step 2: 实现；`go vet ./... && go test ./...`。
- [ ] Step 3: 提交 `feat(desktop): app 侧栏/右栏/设置/用量/审批模型`。

---

### Task 5: `desktop/ui` 外壳（主题、三段布局、快捷键骨架）

**Files:**
- Create: `desktop/ui/model.go`、`shell.go`、`model_test.go`、`shell_test.go`
- Modify: `desktop/main.go`（接 `platform.Run` → `cdxclient.New` → `app.New` → `ui.Model`）
- Create: `desktop/platform/localconfig.go` + 测试（本任务如需，与 Task 11 共享：由本任务创建，Task 11 只读）

**Interfaces:**
```go
package ui
type Model struct { S *app.State; B app.Backend; Delivery *app.Delivery; Local *platform.LocalConfig; ... }
func New(...) *Model
func (m *Model) page()
func (m *Model) Start(ctx context.Context)     // 起 SSE 订阅 goroutine（经 Delivery.Post 回窗口线程）
```
- 主题：`m.theme gfx.Theme`（`gfx.LightTheme()/DarkTheme()`），`PageConfig.Theme = &m.theme`；持久化到 `platform.LocalConfig`。
- 快捷键骨架：`Cmd+N` 新会话、`Cmd+K` 命令面板、`Cmd+F` 会话搜索、`Alt+↑/↓` 相邻会话、`Cmd+Enter` 发送、`Cmd+.` 停止、`Esc` 级联（由各浮层/卡片挂 `Box.Shortcut`）。
- 断线提示条 + 顶部错误条组件（`ui/alert` 或自绘 Row）。

- [ ] Step 1: 写失败测试 `shell_test.go`：`app.NewDriver` 驱动——初始快照有「CDX」标题、侧栏/会话区/右栏容器；`Cmd+K` 打开命令面板（Modal）；`Cmd+N` 触发 `app.State.NewSession`；主题切换后 `Snapshot().Primitives` 背景色变化。
- [ ] Step 2: 实现 + `main.go` 接线；`go vet ./... && go test ./... && viva vet`。
- [ ] Step 3: 提交 `feat(desktop): Viva 外壳、主题与布局骨架`。

---

### Task 6: `desktop/ui` 会话区（消息渲染）

**Files:**
- Create: `desktop/ui/chat.go`、`message.go`、`chat_test.go`、`message_test.go`
- Create: `desktop/ui/syntax/lexer.go`、`lexer_test.go`（轻量 lexer：go/js/ts/json/md/shell/py/css/html/yaml/toml/diff 关键字/字符串/注释/数字）

**Interfaces:** 参考 spec §7.4 #1、#15、#3：
- 消息流 `messagescroller` 或 `ui.Scroll().Follow(true)`：用户消息（含附件/引用/编辑按钮）、助手答复（`markdown.View` + `Style.Highlight = syntax.Highlight`）、思考折叠、命令输出（`textview` +「输出 N 行 · exit 0」+ 记忆展开状态 + 超过 1 MiB 首尾保留）、文件改动 diff 卡片（`codeeditor.DiffView` + `components.DiffCodeLines`）、工具调用、联网搜索、计划、子智能体；复制按钮；`path:line` 链接（`markdown.State.Pointer` → `LinkIndex` → 右栏预览并高亮行，图标打开外部应用）。
- 过程折叠：`ProcessFold`（运行中秒表、命令 >N 秒无输出「暂无输出」、可关闭、`Settings.SkipShortTitle` 之外另有「会话区收起过程」偏好？按 usage 文案：设置「常规 → 会话区收起过程」）。
- 步骤条：轮次短横线列，悬停摘要、点击跳转、当前阅读位置高亮。
- 图片：`image.View` 缩略图 → 点击 `imagepreview`；`gfx.Bitmap` 转换工具（`internal` 小函数 `png→bitmap`）。
- 编辑重发：点「编辑」→ `app.State.BeginEdit(turn)` → 原文回填输入框 + 分叉请求。

- [ ] Step 1: 失败测试 `message_test.go`：`app.Driver` 驱动真实 `Model` + fake backend：渲染一段含 markdown 代码块/`path:line` 链接/diff 卡片/命令输出/思考的轮次，断言 `Snapshot().Labels` 含预期文本、`Hits` 含「复制」「展开」；断言点击「编辑」调用 `BeginEdit`。
- [ ] Step 2: 失败测试 `chat_test.go`：流式 delta → 页面上文本原地更新（快照文本追加）、`turn/completed` 后折叠为「过程」并可展开、步骤条点击滚动到对应轮次。
- [ ] Step 3: 实现 lexer（`lexer_test.go` 先红）+ diff 行构建（`diff.go`）；实现 chat/message；`go vet && go test && viva vet`。
- [ ] Step 4: 提交 `feat(desktop): 会话区渲染、轻量高亮与 diff 卡片`。

---

### Task 7: `desktop/ui` 输入框（composer）

**Files:**
- Create: `desktop/ui/composer.go`、`composer_test.go`

**Interfaces（spec §7.4 #1、#2、#11、#13、#16）:**
- `TextArea` + `OnKey`（Enter 发送 / Shift+Enter 换行 / `Cmd+Enter` 发送 / `Cmd+.` 停止 / `Alt+↑↓` 切会话）+ `EnterRouting(true)` 给 @ 补全。
- `@` 文件补全（`/api/files` 前缀过滤，`↑↓` 选择，`Enter/Tab` 插入，`Esc` 关闭）；`/` `$` 技能补全（开头 `/` 列内置命令 + 技能；发送时 `/技能` → `$技能名` + 显式 skill 输入项）；`/cost` 打开设置「优化」Tab。
- 排队：回合运行中 Enter 入队（列表 + ✕ 移除）；编辑重发（原文回填 + 分叉 / 首条新开会话）。
- 模型 / 推理强度 / 权限三档下拉（自绘 `Select`/`Popover`，`↑↓ Enter Esc`），权限从下一条消息生效；「完全权限」勾选确认 + 顶部红色条；不重启恢复。
- 分支行：新会话前工作区下拉 + 本地分支下拉（`/api/git/branches`、`POST /api/git/checkout`），会话开始后只读；分支行右侧「x 轮」、用量胶囊（三选一，点弹出菜单切换，悬停绝对值）。
- 附件：粘贴图片（`app.ClipboardImagePNG`/`box.OnPaste`）与拖入（`drop ui.FileDropState`），≤10MB、PNG/JPEG/GIF/WebP、最多 6 张、重复图片提示「相同图片已在附件中」；上传 `/api/upload`；卡片 `attachment.Group`。
- 右键菜单：剪切/复制/粘贴（图片按附件）/引用（`ui.CanvasMenus` 或 `EditMenu` 定制）。

- [ ] Step 1: 失败测试 `composer_test.go`（`app.Driver`）：键入 + Enter 触发发送并清空 draft；运行中 Enter 入队；`Cmd+.` 停止；输入 `@` 弹补全、`↓ Enter` 插入 `@rel/path`；输入 `/co` 列技能、发送时转换；输入 `/cost` 打开设置优化 Tab；粘贴重复图片只提示一次；权限切到完全权限需勾选确认后显示红条。
- [ ] Step 2: 实现；`go vet && go test && viva vet`。
- [ ] Step 3: 提交 `feat(desktop): 输入框（补全/排队/权限/分支/附件）`。

---

### Task 8: `desktop/ui` 右侧面板

**Files:**
- Create: `desktop/ui/rightpanel.go`、`filetree.go`、`changes.go`、`filepreview.go`、`diffview.go`、`rightpanel_test.go`
- Modify: `desktop/ui/syntax/diff.go`（git diff 文本 → 左右文本 / `CodeDiffRow`：hunk、重命名旧路径、二进制提示、新增/删除行数）

**Interfaces（spec §7.4 #4、#5、#6、#7）：**
- 标签栏：固定「变更」「文件」（不可关）+ 可关闭的文件/改动标签（中键关闭 `Box.Shortcut(0,"mouse_middle")`），关闭后切相邻；右键菜单与文件树菜单一致；工具栏 ↻ / 展开铺满（Esc 恢复）/ ✕ 关闭侧栏；拖动调宽（最小 280，双击恢复 300）。
- 文件树：`ui.Tree` 懒加载（`TreeNode.Loading`）、文件类型图标（`ui/icons.go` + 扩展名映射）、单击预览、Shift+单击插入 `@相对路径`、右键菜单（添加到会话 / 复制相对路径 / 复制绝对路径 / 打开文件 + 打开方式子菜单 / 在文件管理器中显示）、工作区根行菜单、`.gitignore` 隐藏开关（`Settings.GitIgnoreFilter`）立即刷新、切工作区刷新。
- 变更：`/api/git/status`（分支、领先/落后）、分组（已暂存/更改/未跟踪/冲突）、`+N -M`、点击开改动标签（不重复）、版本切换（工作区/已暂存 `?version=`）、重命名原路径、二进制提示、刷新、非 Git 回退 `ThreadChanges`。
- 文件预览：Markdown 预览/源码切换、行号、语法高亮（`codeeditor` + `Highlight` 回调）、图片（`image.View` 缩放/平移）、>400KB 或 >15000 行降级 `textview` 纯文本、选区右键（复制 / 添加到对话 = 插入 `path:start-end` 只插位置）。

- [ ] Step 1: 失败测试 `rightpanel_test.go`（`app.Driver` + fake backend）：打开/关闭标签、中键关、相邻切换、Shift+单击插入 `@`、文件树懒加载仅请求展开目录、右键菜单项触发对应动作、变更分组与版本切换、diff 内容着色、大文件降级为 textview。
- [ ] Step 2: 实现；`go vet && go test && viva vet`。
- [ ] Step 3: 提交 `feat(desktop): 右侧面板（文件树/变更/预览/标签）`。

---

### Task 9: `desktop/ui` 浮层（设置/审批/搜索/命令面板/图片预览/诊断）

**Files:**
- Create: `desktop/ui/overlays.go`、`settingspanel.go`、`approval.go`、`searchbar.go`、`palette.go`、`diagnostics.go`、`overlays_test.go`

**Interfaces（spec §7.4 #13、#14、#17、#18、#12、#3、#11、#2）：**
- 设置面板（`Modal` 或 `Drawer`，「常规」「优化」两个 `Tabs`，高度固定不跳）：常规（显示花费、隐藏 .gitignore 文件、右侧栏显示变更、短指令不改标题、会话区收起过程、桌面通知、安装 PWA 隐藏）；优化（本轮/累计/缓存命中/缓存已省、配置体检 5 项勾选 + 一键写入 `/api/cost/apply`、缓存破坏提醒、价格覆盖说明 `pricing.json`）。
- 审批卡片：多条并列并标会话、高风险模式标注、允许一次/始终允许/本会话允许/拒绝/取消回合、`Box.Shortcut(0,"escape")` 拒绝最靠前一条（跳过需表单的）；决策后调 `/api/respond`。
- 会话内搜索条（`Cmd+F`，输入框聚焦时不触发）：结果（角色/轮次/片段）、点击滚动并高亮（不在当前窗口自动翻页）。
- Cmd+K 命令面板：`command.View` + `Modal`，输入标题或路径过滤，`↑↓ Enter` 打开会话。
- 图片预览：`imagepreview.Preview`。
- 诊断：`/api/diag` → 内存/进程/线程/运行时长 + 本地加载条目（`app.State` 统计）。
- 上下文菜单：文件行/会话行/标签/消息选区「复制 / 引用」（`ui.ContextMenu`）。

- [ ] Step 1: 失败测试 `overlays_test.go`（`app.Driver`）：开关设置持久化（fake backend 断言 body）、配置体检写入调用、审批应答、Esc 拒绝、搜索命中跳转、Cmd+K 过滤与打开、诊断面板数值、图片预览打开/关闭。
- [ ] Step 2: 实现；`go vet && go test && viva vet`。
- [ ] Step 3: 提交 `feat(desktop): 设置/审批/搜索/命令面板/诊断浮层`。

---

### Task 10: `desktop/ui` 侧栏

**Files:**
- Create: `desktop/ui/sidebar.go`、`sidebar_test.go`

**Interfaces（spec §7.4 #9、#12、#1、#8）：**
- 收起为胶囊/展开（状态持久化）、拖动调宽（最小 240，双击恢复 288）。
- 工作区树：添加（`/api/fs` 目录浏览 + 粘贴路径）、移除（✕，只从列表移除）、置顶、复制绝对路径、在文件管理器中显示、点行打开上次会话、右侧「＋」在该目录新对话。
- 会话搜索（放大镜展开，Esc 收起清空，`/api/threads?searchTerm=`）、视图选项菜单（排序/筛选/刷新 + 打勾）、无限滚动（滚到底加载更多，全部收起不触发）。
- 会话行：标题、运行中/未读状态、`⋯` 菜单（重命名/分叉/压缩/导出 MD·JSON/复制 resume/归档/删除）。
- 底栏：Codex 版本 + 连接状态、缺 Key/登录未知徽章。

- [ ] Step 1: 失败测试 `sidebar_test.go`（`app.Driver` + fake backend）：胶囊收起展开、宽度拖动与双击恢复、工作区添加/移除/置顶、会话搜索、视图选项排序与打勾、无限滚动触发下一页、会话行菜单动作、底栏版本与徽章。
- [ ] Step 2: 实现；`go vet && go test && viva vet`。
- [ ] Step 3: 提交 `feat(desktop): 侧栏（工作区/会话列表/搜索/胶囊）`。

---

### Task 11: `desktop/platform` 桌面集成（OS）

**Files:**
- Create: `desktop/platform/single.go`、`appmenu.go`、`dock.go`、`system.go` + 对应 `*_test.go`
- Modify: `desktop/main.go`（接线）

**Interfaces（spec §7.5、§7.2）：**
- 单实例：`singleinstance.SingleInstance("top.yujinping.cdx", os.Args[1:], onLaunch)`；次实例唤醒已有窗口（`win.Show()` + `win.Focus`/`RequestAttention`）。
- 原生菜单（macOS `SetMenuBar`）：应用菜单（关于/退出 `Cmd+Q`）、编辑（撤销/重做/剪切/复制/粘贴/全选）、视图（切换主题/侧栏/右栏/刷新）、窗口（最小化/缩放）、帮助（快捷键/诊断）——动作函数与页面共用。
- 窗口状态记忆：`platform.LocalConfig` 存 `Window{X,Y,W,H}`，启动填 `app.Config{Origin, Width, Height}`，`OnFrameChange` 防抖写回（1s）；关闭时再存。
- Dock 徽标 + 窗口标题未读（`SetDockBadge("●N")`、`win.SetTitle("CDX — N")`）、系统通知（`ShowNotification`，默认关闭，设置开启时请求权限）、`SetProgress`。
- 剪贴板图片粘贴（`app.HasClipboardImage`/`ClipboardImagePNG`）、文件拖入（`OnFileDrop`/`ui.FileDropState`）、打开/显示/终端走内核 HTTP（`/api/open`、`/api/reveal`、`/api/open-terminal`）。

- [ ] Step 1: 失败测试（可测部分）：`localconfig_test.go` 读写/防抖、`appmenu_test.go` 菜单结构与动作映射、`dock_test.go` 未读文案。
- [ ] Step 2: 实现；`go vet && go test && viva vet`。
- [ ] Step 3: 提交 `feat(desktop): 单实例、窗口状态、原生菜单与 Dock/通知`。

---

### Task 12: 打包与 CI

**Files:**
- Modify: `desktop/build-app.sh`、`desktop/package-dmg.sh`、`desktop/packaging_test.go`
- Modify: `.github/workflows/desktop.yml`、`.github/workflows/release.yml`、`.github/workflows/test.yml`

**Interfaces（spec §7.6）：**
- `build-app.sh`：`viva build --target darwin --arch amd64` + `--arch arm64` → `lipo -create` → `vtool -set-build-version macos 12.0 ≤min` → `AppIcon.icns`（`public/icon-macos-1024.png`）→ Info.plist（`CFBundleIdentifier top.yujinping.cdx`）→ 内嵌 universal `cdx` → ad-hoc `codesign` → 自检 `plutil -lint` / `vtool -show-build` / `codesign --verify`。产物 `desktop/dist/cdx-desktop.app`。
- `package-dmg.sh`：同上 + `hdiutil` dmg（含 `Applications` 快捷方式）。产物 `desktop/dist/cdx-desktop.dmg`。
- CI：`desktop.yml`、`release.yml` 的 desktop job 走新构建；`test.yml` 加 `cd desktop && go vet ./... && go test ./...`（含 vivahead E2E，见 Task 13）。
- 记录实测体积（单架构 stripped 目标 8–12 MiB、dmg ≤ 40 MiB）。

- [ ] Step 1: 更新 `packaging_test.go` 断言脚本内容（viva build/lipo/vtool/Info.plist），先红。
- [ ] Step 2: 改脚本，本机跑 `VERSION=0.16.18 ./desktop/package-dmg.sh`（或 `bash desktop/build-app.sh`）验证产物结构；记录体积到 `questions.md`/提交说明。
- [ ] Step 3: 改 workflow；提交 `build(desktop): Viva 构建、universal lipo 与 dmg 打包`。

---

### Task 13: Desktop E2E + 等价矩阵 + UAT 清单

**Files:**
- Create: `desktop/e2e/harness.go`、`desktop/e2e/*_test.go`（P0 用例）、`docs/uat.md`
- Modify: `e2e/parity.md`（Desktop 列填用例名）

**Interfaces：**
- `harness.go`：`StartApp(t)` —— 临时 `CDX_STATE_DIR`、空闲端口、`CODEX_BIN=<repo>/e2e/fake-codex/fake_codex.py`、`FAKE_SCENARIO`；走 `platform.Run`（或直接 `cdx start`）起真实守护进程 → `cdxclient.New` → `app.New` → `headless.Open(ui page)` 返回 `Session` + `app.State`。结束时 `cdx stop` + 清理。
- P0 用例（标题含 ID，与 Web E2E 同 ID）：`CHAT-01/02/03/04`、`APPROVAL-01`、`TABS-01`、`FILES-01`、`CHANGES-01`、`GIT-01`、`SEARCH-01`、`SWITCH-01`、`SETTINGS-01`、`IMG-01`、`ERR-01`、`THEME-01`、`DIAG-01`。
- 只进 UAT（spec §9.3）：中文输入法、真窗口管理、系统通知、Dock 徽标、真实 GPU 观感、真实 codex 回答质量。
- `docs/uat.md`：按 §7.4 的 18 组 + Stage 1 Web 回归项，每条「前置条件 / 步骤 / 预期」。

- [ ] Step 1: `harness.go` 冒烟测试（`TestHarnessStartsDaemonAndBootstrap`）先红后绿。
- [ ] Step 2: 逐条写 P0 用例（每条先红后绿），用 `headless` 的 `Expect`/`Tree`/`Access` 断言。
- [ ] Step 3: 填 `e2e/parity.md` Desktop 列；写 `docs/uat.md`。
- [ ] Step 4: 全量验证：`go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`、`./e2e/harness.sh npm run e2e:web`、`cd desktop && go vet ./... && go test ./... && viva vet`。
- [ ] Step 5: 提交 `test(desktop): Desktop E2E、等价矩阵与 UAT 清单`。

---

## 完成定义（Stage 2 验收对齐 spec §9.5）

1. `go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`、`cd desktop && go vet ./... && go test ./...`、`viva vet` 全绿。
2. Web E2E（`./e2e/harness.sh npm run e2e:web`）与 Desktop E2E 全绿；`e2e/parity.md` 每行两侧都有用例。
3. `desktop/dist/cdx-desktop.dmg` 可产出，记录体积；单架构 stripped 8–12 MiB、dmg ≤ 40 MiB 目标达成或在 `questions.md` 记录偏差。
4. `docs/uat.md` 交用户逐条确认（未确认不发版）。
