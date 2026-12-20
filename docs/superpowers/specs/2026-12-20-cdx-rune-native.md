# CDX 原生桌面（Rune）——contract 先行 + UI-first

> 状态：**已批准（2026-12-20 用户「使用新分支现在开始」）** · 分支 `feat/cdx-rune-ui`
> 设计语言：`docs/superpowers/specs/2026-12-18-dsh-visual-language-refresh.md`（0.3.0-rc.4 复核版，token 映射到 Rune `Kit`）
> 目标：用 [Rune](https://github.com/anomalyco/rune) 做完全本地、无 web 的 CDX 桌面应用；两个 AI（UI / core）通过先冻结的 contract 并行开发，UI 与 core 在同一进程内调用。

## 1. 决策与 Ruling

- **Rune 版本**：pin `dev` rev `daff516c4d2440962006d8b5b48de7760ea07157`（2026-12-20，pre-release，不跟随）。
- **单二进制、进程内**：`cdx-contract` + `cdx-core` + `cdx-ui` 三个 workspace 成员编进同一个 `cdx-rune` 可执行文件；UI → core 走 Rust 类型 + 通道（`Command` / `Event`），无 HTTP、无 SSE、无 JSON 序列化。
- **唯一进程外边界**：`codex app-server` 仍是子进程，core 用 JSON-RPC over stdio 桥接它（与 Go 版一致）。UI 不直接接触它。
- **Contract 先行**：`cdx-contract` v1 先冻结，UI 用 `MockCore`（fixtures + 脚本事件）开发；core AI 用 contract tests 并行实现真实 core。
- **UI-first 目标（Day 1–2）**：可演示的高保真视觉 + 主要效果（见 §4），数据全部来自 mock。
- **macOS 优先**：只保证 macOS 构建/运行；不移植 PWA / 移动端；跨平台留待后续。
- **md2x 产物预览**：v1 降级为原生 markdown/文本预览；WKWebView 覆盖层或原生重渲染为后续项（不在本切片）。
- **Ruling 1（不碰现有 Go/web 实现）**：`cmd/`、`internal/`、`public/`、`desktop/`（mygo）保持原样、可回退。
- **Ruling 2（contract 变更只加不破）**：UI 开发期间发现字段缺失只允许加可选字段/新枚举变体（`#[non_exhaustive]` 语义），破坏性变更需回到 spec。
- **Ruling 3（视觉 token 单一来源）**：颜色/圆角/字号/阴影/动效全部进 `cdx-ui/src/theme.rs` 的 `Kit` 主题，不在视图里散落字面量。
- **Ruling 4（UI 不自验不算完成）**：每个页面变更必须能 `--snap` 出 PNG 并跑 `cargo test`。

## 2. 目录与所有权

```
desktop-rune/
  Cargo.toml                 # workspace（全局独占，root 改）
  rune.toml                  # dev 配置（全局独占）
  crates/
    cdx-contract/            # 共享契约：领域类型 + Command + Event（串行，先冻结）
      src/lib.rs
    cdx-core/                # “服务端” AI：状态机、fixtures→真实数据、app-server 客户端
      src/{lib.rs, mock.rs, ...}
    cdx-ui/                  # “UI” AI：Rune 视图、主题、交互
      src/{main.rs, theme.rs, view/**}
```

| 角色 | 所有权 | 说明 |
|---|---|---|
| root | `desktop-rune/Cargo.toml`、`rune.toml`、`crates/cdx-contract/**` | 先写 contract v1 并冻结 |
| UI AI | `desktop-rune/crates/cdx-ui/**` | 只依赖 `cdx-contract` + `cdx-core` 的 `CoreHandle`/Mock |
| Core AI | `desktop-rune/crates/cdx-core/**` | 通过 contract 测试；不依赖 `cdx-ui` |

## 3. Contract v1（`cdx-contract`）

只依赖 `serde`（可序列化便于 fixtures/测试），不依赖 Rune。

### 3.1 领域类型（节选）

- `WorkspaceId` / `ThreadId` / `TurnId` / `ItemId`（newtype string）
- `Workspace { id, name, path, pinned, thread_count }`
- `ThreadSummary { id, workspace_id, title, status: ThreadStatus, updated_at, unread, branch: Option<String> }`
- `Thread { id, workspace_id, title, turns: Vec<Turn>, status: ThreadStatus, git: Option<GitStatus> }`
- `Turn { id, user: Option<String>, items: Vec<Item>, status: TurnStatus }`
- `Item`（`#[non_exhaustive]`）：
  - `UserMessage { text, images: Vec<ImageRef> }`
  - `AgentMessage { text }`
  - `Reasoning { text }`
  - `CommandExecution { command, output, exit: Option<i32>, running: bool }`
  - `FileChange { files: Vec<FileDiff> }`
  - `ApprovalRequest { id, kind, command, detail }`
  - `UserInputRequest { id, prompt }`
  - `Error { message }`
- `ThreadStatus`: `Idle | Running | WaitingApproval | WaitingInput | Error`
- `TurnStatus`: `Running | Completed | Cancelled | Failed`
- `FileDiff { path, added, removed, binary, hunks: Vec<Hunk> }`、`Hunk { header, lines: Vec<DiffLine> }`、`DiffLineKind { Add, Del, Ctx }`
- `FileNode { name, path, is_dir, children: Vec<FileNode> }`
- `GitStatus { branch, dirty, ahead, behind }`

### 3.2 Command（UI → core）

`Bootstrap`、`WorkspaceList`、`WorkspaceAdd{path}`、`WorkspaceRemove{id}`、`WorkspaceRename{id,name}`、`WorkspacePin{id,pinned}`、`ThreadList{workspace_id, query}`、`ThreadOpen{id}`、`ThreadLoadEarlier{id, count}`、`ThreadCreate{workspace_id}`、`ThreadRename{id,title}`、`ThreadArchive{id}`、`ThreadDelete{id}`、`ThreadFork{id}`、`ThreadCompact{id}`、`SendMessage{thread_id, text, images}`、`Interrupt{thread_id}`、`RespondApproval{request_id, decision}`、`RespondUserInput{request_id, answer}`、`SetPermissionMode{thread_id, mode}`、`SetModel{thread_id, model}`、`GitStatus{workspace_id}`、`GitDiff{workspace_id, path}`、`ListFiles{root, dir}`、`ReadFile{path}`、`SearchThreads{query}`、`Shutdown`。

### 3.3 Event（core → UI）

`Ready(StateSnapshot)`、`WorkspacesChanged(Vec<Workspace>)`、`ThreadsChanged{workspace_id, threads}`、`ThreadChanged{thread}`、`TurnStarted{thread_id, turn_id}`、`ItemDelta{thread_id, item_id, delta}`、`ItemUpdated{thread_id, item}`、`TurnEnded{thread_id, turn_id, status}`、`ApprovalRequested{...}`、`UserInputRequested{...}`、`ThreadStatusChanged{thread_id, status}`、`ConnectionState{s: ConnectionState}`、`Error{message}`。

### 3.4 句柄

```rust
pub trait CoreHandle: Send + Sync + 'static {
    fn send(&self, cmd: Command);
    fn drain(&self) -> Vec<Event>;   // UI poll 时取走
}
```
- 生产实现：`cdx_core::Core`（后台 `rune::task::spawn` / 标准线程，收到 `Command` 后产出 `Event`）。
- 测试/mock 实现：`cdx_core::mock::MockCore`（预置 fixtures，支持脚本事件）。
- 协议测试：`cdx-contract/tests/contract.rs`（枚举往返、fixtures 可反序列化）。

## 4. UI-first 切片（Day 1–2 验收）

**视觉（Day 1）**
1. 主题：`theme.rs` 按 dsh 视觉 spec 定义深/浅两套 `Kit`（bg/layer/sidebar/module/popover、border 1–4、text 1–4、hover/active、accent、success/warn/error/done/idle、diff、scrollbar、toast、mask、radius 4/8/12/16/20/28/999、motion 100/200/300 + `cubic-bezier(0.4,0,0.2,1)`、三档阴影）。
2. 外壳：左侧栏（工作区 + 会话行 + 搜索）→ 中栏（顶栏标题/分支/步骤条 + 会话时间线 + 底部输入框）→ 右栏（文件树 / diff / 概览标签）；窗口缩放自适应；深浅主题切换。
3. 会话时间线：用户气泡、markdown（GFM、标题、列表、引用、表格、行内码、代码块 + 复制）、工具执行卡、审批卡（允许/始终允许/拒绝）、用户提问卡、错误条、空态、加载骨架。
4. 右栏：文件树（虚拟化）、diff 视图（unified/split、增删色）、变更徽标。
5. 浮层：菜单/下拉、对话框、Toast、组合框、工具提示。

**效果（Day 2）**
- 悬停/按下/焦点环（`focus-visible` 语义 + pointer 输入模态）、分段指示条 180ms、菜单/弹窗进出场 200ms、spring 悬停/按下、毛玻璃浮层（`backdrop_blur` / `system_material`）、虚拟列表滚动、空/错/loading 状态切换、reduced-motion 降级。

**不在本切片**：真实 codex app-server 联调、md2x iframe、CodeMirror 级编辑器、终端、PWA/移动、mug 托盘/菜单栏（后续）。

## 5. 里程碑

| 时间 | 内容 | 验收 |
|---|---|---|
| D0（今天） | contract v1 + workspace 骨架 + Rune 依赖可编译 | `cargo check` / `cargo test -p cdx-contract` 通过 |
| D1 | 主题 + 外壳 + 会话时间线 + 右栏 + 浮层（mock 数据） | `cargo run -p cdx-ui -- --snap out.png --scene main` 出图；深/浅两套 |
| D2 | 主要效果与交互状态 + 键盘焦点 + 空/错/loading | headless 截图回归 + 交互测试（`Runtime` pointer/key）通过 |
| D3–5 | 视觉返工 + 接真实 core + 缺口决策（md2x/编辑器） | 你用真数据走一遍 |

## 6. 验收标准

1. `cd desktop-rune && cargo check --workspace && cargo test --workspace` 通过。
2. `cargo run -p cdx-ui -- --snap <png> --scene main` 可出主界面截图（深/浅）；`--tree` 可导元素树。
3. 主界面视觉与 dsh token 表一致（色值/圆角/字号/阴影从 `theme.rs` 读取，无散落字面量；由测试断言 token 表）。
4. 窗口缩放到 1100/900/700 宽时布局不破（mock 场景测试）。
5. 交互：Tab 焦点可见、指针点击不出环、菜单/弹窗 Esc 关闭、审批卡按钮可点、输入框可输入。
6. 现有 Go/web 实现与测试零改动（`go test ./...`、`node --test public/*.test.mjs` 不受影响）。
7. 不新增 npm 依赖；Rune pin 固定在 `Cargo.toml` 的 rev。

## 7. 非目标

- 不删除/改造现有 `cmd/`、`internal/`、`public/`、`desktop/`。
- 不做 PWA/移动端、跨平台（Windows/Linux）适配。
- 不追求 md2x / 代码编辑器与现有 web 版 100% 对齐（后续迭代）。
