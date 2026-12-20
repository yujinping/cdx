# CDX Rune 真实服务端（cdx-core）完整实现

> 状态：**待批准**（批准后才写实现）
> 日期：2026-12-20 · 分支：`feat/cdx-rune-ui` · 工作树：`cdx-worktrees/cdx-rune`
> 依据：`docs/superpowers/specs/2026-12-20-cdx-rune-native.md`、`desktop-rune/crates/cdx-contract/src/lib.rs`、Go 版 `internal/appserver/client.go` / `internal/web/*` 与本机 `codex app-server` 0.179.0 协议 schema。

## 1. 目标与边界

把 `cdx-core` 从纯 `MockCore` 补成真实服务端：在进程内通过 `CoreHandle` 接收 `Command`、产出 `Event`，唯一进程外边界是 `codex app-server`（JSON-RPC over stdio）；同时把 `cdx-ui` 从写死的 `MockCore` 切到可注入的真实 `CoreHandle`。

完成后必须能：读取并维护与 web 版兼容的工作区；列出/打开/创建/重命名/归档/删除/分叉/压缩会话；发送消息、流式展示回复与工具执行、中断；响应审批与用户输入；读写文件树/文件内容、查看 Git 状态与 diff、搜索会话；后台进程异常退出后恢复；关闭应用时收敛子进程。

非目标：不改 Go/web 实现（`cmd/`、`internal/`、`public/`、`desktop/`）；不引入 HTTP/SSE/async runtime；不实现 contract 中没有对应 `Item` 的 plan/MCP/webSearch 专用渲染；不做跨平台适配；不做 Codex 协议版本自动探测（按当前 schema 做兼容解析，未知字段忽略）。

## 2. Ruling（实现前固定）

1. **Contract 只做 additive 扩展**：既有变体不改名、不改字段语义；为无返回通道的命令补事件、为流式 item 补稳定 ID。见 §3。
2. **WorkspaceId = 规范化绝对路径**：展开 `~`、绝对化、`canonicalize`（失败回退 `clean`），与 app-server 的 `cwd` 直接匹配，不引入自造哈希 ID。
3. **只常驻一个完整线程**：core 只保存全部 `ThreadSummary`；完整 `Turn/Item` 只缓存当前打开的线程，切换时释放旧线程正文。文件树按目录懒加载。
4. **不阻塞协议循环**：app-server 读/写、命令调度、文件/Git 任务分属不同线程；慢 Git/扫描不影响审批响应与流式通知。
5. **共享 web 状态目录**：读写 `$CODEX_WEB_STATE_DIR/workspaces.json`（或 `~/.codex-web`），兼容 version 2；桌面独有显示名放 sidecar，不污染 Go schema。
6. **UI 由事件唤醒**：使用 Rune `AppSpec::setup` 提供的 `Waker`，不做 60fps 空轮询；模拟回复逻辑只保留在 mock/截图场景。
7. **真实联调不碰用户数据**：自动测试只用临时 `CODEX_HOME` 与临时 state dir；用户真实数据在人工验收阶段才读取/写入。

## 3. Contract additive 扩展（`cdx-contract`）

现有 `Event::ItemUpdated { thread_id, item }` 没有 `item_id`，而 `Item` 自身无 ID，无法对应 `ItemDelta`；`ReadFile`/`GitStatus`/`GitDiff` 没有返回事件；多问题 `requestUserInput` 无法用单个字符串表达。按 Ruling 1 只加新变体：

```rust
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct UserInputAnswer {
    pub id: String,
    pub answers: Vec<String>,
}

pub enum Command {
    // 既有 RespondUserInput 保留：仅用于单问题；多问题时返回 Error，要求用下面的命令
    RespondUserInputAnswers {
        request_id: String,
        answers: Vec<UserInputAnswer>,
        skipped: bool,
    },
}

pub enum Event {
    // 流式权威事件：按 (thread_id, turn_id, item_id) upsert；delta 只追加到已有 item
    ItemUpserted { thread_id: ThreadId, turn_id: TurnId, item_id: ItemId, item: Item },
    ItemRemoved { thread_id: ThreadId, turn_id: TurnId, item_id: ItemId },
    RequestResolved { request_id: String },
    FileRead { path: String, content: Option<String>, binary: bool, size: u64 },
    GitStatusLoaded { workspace_id: WorkspaceId, status: Option<GitStatus> },
    GitDiffLoaded { workspace_id: WorkspaceId, path: String, diff: FileDiff },
    ThreadRemoved { id: ThreadId },
}
```

- 既有 `ItemUpdated` 保留但真实 core 不再发送；UI 同时识别旧事件以兼容 mock/旧测试。
- `FilesChanged { workspace_id, root: FileNode }` 的 `root` 明确为“本次 `ListFiles` 请求目录的节点”（`dir==""` 时为工作区根节点）；`FileNode.path` 统一为规范化绝对路径，`FileDiff.path` 统一为工作区相对路径。
- contract 测试补上述所有变体的 serde 往返与旧变体兼容断言。

## 4. 目录与组件

```
desktop-rune/crates/cdx-core/src/
  lib.rs          Core / Config / 导出
  handle.rs       CoreHandle 实现：命令队列、事件队列、notifier
  actor.rs        核心 actor：命令串行化、线程状态、pending 请求、重连状态
  protocol.rs     JSON-RPC 2.0 编解码、id 规范化、行长度上限
  transport.rs    Transport trait；StdioTransport（子进程）；测试用内存 transport
  client.rs       initialize、请求超时、通知/反向请求分发、stderr 环形缓冲
  mapping.rs      app-server JSON -> contract Thread/Turn/Item/状态/审批
  persist.rs      workspaces.json v2 + rune-state.json；原子写
  files.rs        ListFiles / ReadFile（限根目录、2 MiB、二进制检测）
  git.rs          GitStatus / GitDiff（git CLI，8s 超时）
  mock.rs         保留
desktop-rune/crates/cdx-ui/src/
  state.rs        Arc<dyn CoreHandle>、事件归并、流式 item 索引、懒加载文件树
  main.rs         AppSpec.setup 唤醒、关闭时 Shutdown、mock/真实启动选择
  view/**         仅改事件驱动所需：稳定 item key、文件树合并、审批 pending 态
```

依赖：`serde_json`；dev 依赖 `tempfile`。图片 data URL 落盘用 `base64`（0600 临时文件，会话结束清理）；不引入 tokio。

## 5. Core 生命周期与线程模型

- `Core::spawn(Config) -> Arc<Core>` 启动一个 actor 线程。`Config` 含 `codex_bin`、`state_dir`、`codex_home`、`notifier: Option<Arc<dyn Fn() + Send + Sync>>`、可注入的 `TransportFactory` 与 `Clock`。UI 传 `notifier` 指向自己的 `WakeSlot`。
- `CoreHandle::send`：只把 `Command` 放入无界命令通道，永不做 I/O。`drain`：从互斥 `VecDeque<Event>` 取走全部事件。事件入队时如果队列由空变非空，调用 `notifier`。
- actor 不阻塞在 RPC 上：写出请求后把 `request_id -> PendingOp` 放入表；读线程把响应、通知、反向请求都送回 actor 通道。超时由 actor 的定时 tick 检查（请求默认 30s；fork/compact 60s；turn/start 30s；本地 git 8s；shutdown 2s）。
- 本地 `ListFiles`/`ReadFile`/`GitStatus`/`GitDiff` 提交给 2 个固定 worker，结果回 actor；协议通知/审批不被大仓库扫描挡住。
- `Bootstrap` 幂等：首次加载 store → `ConnectionState::Connecting` → 启动/握手 app-server → 拉 `thread/list`；成功发 `Ready(StateSnapshot{Connected})`；失败发 `Ready(StateSnapshot{Disconnected, threads:[]})` + `Error`，后台按 1s→2s→…→30s 重试，成功后发 `ConnectionState::Connected` + 最新 `ThreadsChanged`。重复 `Bootstrap` 重发当前快照，不重复起子进程。
- `Shutdown` 幂等：禁止自动重连，失败所有 pending，向 stdin 发 EOF/终止子进程，join 读/写线程（超时后 kill），最后发 `ConnectionState::Disconnected` 并退出 actor。`Core`/`State` 的 Drop 兜底发送 Shutdown。
- 事件队列合并连续的同 item `ItemDelta`，避免 token 级事件撑大内存；队列增长超过 64k 时保留每个 item 的合并 delta 与最终 `ItemUpserted`，不丢最终状态。

## 6. `codex app-server` 桥接

### 6.1 启动与握手

- 命令：`<CDX_CODEX_BIN 或 PATH 中的 codex> app-server`；`PATH` 前缀补 `/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin`；`CODEX_HOME` 若设置则确保存在；继承其余环境。`CODEX_API_KEY` 未设置时，按 Go 版兼容逻辑从 `~/.zshrc` 只读解析 `export CODEX_API_KEY=...`（不执行 shell、不记录日志）。
- newline-delimited JSON-RPC 2.0。写线程串行化 stdin；读线程按行读取，单行上限 64 MiB，超限视为协议错误并重启。stderr 单独读取，仅保留最后 64 KiB 供错误附加信息，不逐行发 UI。
- 握手：`initialize`，`clientInfo { name: "codex-web", title: "CDX", version: 当前 crate 版本 }`，`capabilities { experimentalApi: true, requestAttestation: false }`；等待响应后才允许业务 RPC。
- 请求 id 用 `serde_json::Value` 原始值保存，内部 map key 区分 number/string；响应原样匹配。反向请求/通知提取 `threadId` 兼容 `threadId`、`conversationId`、`thread_id`；`thread/started` 从 `thread.id` 提取。
- 子进程 EOF/非零退出：pending RPC 立即失败；清空该会话的 pending 审批/输入；发 `ConnectionState::Disconnected`；按 1s 指数退避到 30s 重启。重连成功重新握手、刷新线程列表，并重新打开当前线程；旧 session 的请求响应一律丢弃。

### 6.2 Command → RPC / 本地实现

| Command | 行为 |
|---|---|
| `Bootstrap` | 见 §5。 |
| `WorkspaceList` | 读 store，重算 `thread_count`，发 `WorkspacesChanged`。 |
| `WorkspaceAdd{path}` | 校验目录存在、规范化、去重、从 hidden 移除、原子保存；刷新该 cwd 线程；发 `WorkspacesChanged`，必要时 `ThreadsChanged`。 |
| `WorkspaceRemove{id}` | 从 store 移除并把规范化路径加入 hidden；移除该工作区线程并释放若为 active；发 `WorkspacesChanged`/`ThreadsChanged`，对被移除的线程各发 `ThreadRemoved`。 |
| `WorkspaceRename{id,name}` | 写 `rune-state.json` 的 `workspaceNames[path]=name`；发 `WorkspacesChanged`。 |
| `WorkspacePin{id,pinned}` | 写 `pinned/pinnedAt`，pinned 在前保持其余相对顺序；发 `WorkspacesChanged`。 |
| `ThreadList{workspace_id,query}` | `thread/list`：`limit=100`, `sortKey="updated_at"`, `sortDirection="desc"`, `archived=false`, `searchTerm=query|null`, `cwd` 过滤（若有 workspace）。最多翻 5 页/500 条；发 `ThreadsChanged{workspace_id, threads}`。 |
| `ThreadOpen{id}` | 生成 open generation（丢弃旧响应）；`thread/resume {threadId, excludeTurns:true}`，失败回退 `thread/read {threadId}`；再 `thread/turns/list {threadId, limit:40, sortDirection:"desc", itemsView:"full"}`，反转成旧→新并缓存 nextCursor；发 `ThreadChanged`。 |
| `ThreadLoadEarlier{id,count}` | 用该线程 cursor 调 `thread/turns/list`（`limit=clamp(count,1,100)`，desc）；去重前置合并；无 cursor 发 `Error`；发 `ThreadChanged`。 |
| `ThreadCreate{workspace_id}` | `thread/start {cwd: workspace.path}`；初始化“新会话” summary/空 thread；发 `ThreadsChanged` + `ThreadChanged`。 |
| `ThreadRename{id,title}` | `thread/name/set {threadId,name}`；更新本地 summary/thread；发 `ThreadsChanged`（当前线程再发 `ThreadChanged`）。 |
| `ThreadArchive{id}` | `thread/archive {threadId}`；从默认列表移除缓存；发 `ThreadsChanged` + `ThreadRemoved`。 |
| `ThreadDelete{id}` | `thread/delete {threadId}`；同上。 |
| `ThreadFork{id}` | `thread/fork {threadId, lastTurnId:null}`；按 `ThreadOpen` 拉首屏；发 `ThreadsChanged` + `ThreadChanged`（新线程）。 |
| `ThreadCompact{id}` | `thread/compact/start {threadId}`；后续由通知驱动；失败 `Error`。 |
| `SendMessage{thread_id,text,images}` | 文本 `{type:"text",text,text_elements:[]}`；路径图 `{type:"localImage",path}`；data URL 解码成 0600 临时文件后同样发 `localImage`。线程空闲则 `turn/start`；线程运行中则按线程 FIFO 入队，`turn/completed` 后发下一条。`turn/start` 遇 `thread not found` 先 `thread/resume` 重试一次。 |
| `Interrupt{thread_id}` | 从本地运行态取 turnId，调 `turn/interrupt {threadId,turnId}`；无运行 turn 发 `Error`。 |
| `RespondApproval{request_id,decision}` | 用 §6.4 表回应原始反向请求，发 `RequestResolved`；未知 id 发 `Error`。 |
| `RespondUserInput{request_id,answer}` | 仅当该请求只有 1 个 question 时回 `{answers:{qid:{answers:[answer]}}}`；多问题发 `Error` 并保留 pending。 |
| `RespondUserInputAnswers{request_id,answers,skipped}` | 组装 `{answers:{id:{answers:[...]}}}`；`skipped` 时回空 answers；发 `RequestResolved`。 |
| `SetPermissionMode{thread_id,mode}` | 更新 per-thread 设置，下一次 `turn/start` 生效。映射见 §6.5。 |
| `SetModel{thread_id,model}` | 更新 per-thread 设置，下一次 `turn/start` 生效；空串拒绝并发 `Error`。 |
| `GitStatus{workspace_id}` | worker 执行 git，发 `GitStatusLoaded`。 |
| `GitDiff{workspace_id,path}` | worker 执行 git 并解析 unified diff，发 `GitDiffLoaded`。 |
| `ListFiles{root,dir}` | worker 懒列单层，发 `FilesChanged`（见 §8）。 |
| `ReadFile{path}` | worker 读取，发 `FileRead`。 |
| `SearchThreads{query}` | `thread/list` 带 `searchTerm=query`，发 `ThreadsChanged{workspace_id:None}`（标题/preview 搜索，不承诺全文）。 |
| `Shutdown` | 见 §5。 |

### 6.3 通知与状态映射

- `thread/started`：更新/插入 summary；`thread/name/updated` 更新 title；`thread/readState/changed` 更新 `unread`（`firstUnread != null`）；均发 `ThreadsChanged`。
- `thread/status/changed`：`active`+`waitingOnApproval`→`WaitingApproval`；`active`+`waitingOnUserInput`→`WaitingInput`；`active`→`Running`；`idle`/`notLoaded`→`Idle`；`systemError`→`Error`。有待处理审批/输入时以 pending override 为准。发 `ThreadStatusChanged`。
- `turn/started`：确保 active thread 中有该 turn（`status=Running`），发 `TurnStarted` + `ThreadStatusChanged(Running)`；用户发送时同时发一次 `ThreadChanged`（带 `Turn.user`）。
- `item/started`、`item/completed`：转换后按 id upsert；最终 `item/completed` 覆盖草稿。先发 `ItemUpserted`，再发 delta。
- `item/agentMessage/delta`、`item/commandExecution/outputDelta`、`item/reasoning/summaryTextDelta`、`item/reasoning/textDelta`：只发 `ItemDelta`；首个 delta 前必须已有 `ItemUpserted`/`ThreadChanged` 建立 item。reasoning 优先 summary，缺省用 text。
- `item/fileChange/patchUpdated`：解析 `changes` 为 `Vec<FileDiff>`，发 `ItemUpserted(FileChange)`。
- `turn/completed`：同步该 turn 最终 items；状态 `completed`→`Completed`、`interrupted`→`Cancelled`、`failed`→`Failed`；发 `TurnEnded`，并更新 summary；发 `ThreadChanged`（若 active）和最终 `ThreadStatusChanged`（有 pending 保持 Waiting*，否则 Idle/Error）。随后启动该线程的 FIFO 下一条消息。
- `error`：发 `Error`；若有 turnId，把 `Item::Error` upsert 到该 turn。

### 6.4 反向请求（审批/输入）

- `item/commandExecution/requestApproval` / `item/fileChange/requestApproval`：Allow→`{decision:"accept"}`；AllowAlways→`{decision:"acceptForSession"}`；Reject→`{decision:"decline"}`。
- 旧名 `execCommandApproval` / `applyPatchApproval`：Allow→`{"decision":"approved"}`；AllowAlways→`{"decision":"approved_for_session"}`；Reject→`{"decision":{"denied":{"rejection":""}}}`。
  （实现期 Ruling 校正：`codex app-server 0.179.0` 的 `ExecCommandApprovalResponse.json` / `ApplyPatchApprovalResponse.json` 要求顶层 `{"decision": ReviewDecision}`，Go web 版同样包一层；原草案的裸值会被 schema 拒绝。）
- `item/permissions/requestApproval`：保存原始 `permissions`；Allow→`{permissions,scope:"turn"}`；AllowAlways→`{permissions,scope:"session"}`；Reject→`{permissions:{},scope:"turn"}`。
- 审批请求（含旧名）先发 `ApprovalRequested` 与合成 `ApprovalRequest` item，再等待 `RespondApproval`。
- `item/tool/requestUserInput`：保存 question id 列表；`prompt` 为各 question 用换行连接；发 `UserInputRequested` 与合成 item；响应格式 `{answers:{qid:{answers:[...]}}}`。
- 其他 `ServerRequest`（`mcpServer/elicitation/request`、`item/tool/call`、`attestation/generate`、账户 token 刷新）一律回 JSON-RPC `-32601` 并 `Error`，不能让 app-server 悬挂。
- 每个 pending 请求用内部 `req-<session>-<n>` 作为 contract `request_id`，保存原始 JSON id/method/params/thread/turn；pending item 写入当前 running turn（线程未打开时在下次 `ThreadOpen` 合成）。解决后发 `RequestResolved` + `ItemRemoved`。

### 6.5 权限与模型

- `ReadOnly` → `sandbox:"read-only"`, `approvalPolicy:"on-request"`, `sandboxPolicy:{type:"readOnly"}`。
- `WorkspaceWrite` → `sandbox:"workspace-write"`, `approvalPolicy:"on-request"`, `sandboxPolicy:{type:"workspaceWrite"}`。
- `FullAccess` → `sandbox:"danger-full-access"`, `approvalPolicy:"never"`, `sandboxPolicy:{type:"dangerFullAccess"}`。
- `ThreadOpen` 的 resume 响应中的 `model`/`sandbox`/`approvalPolicy` 回填 per-thread 设置；`SetModel`/`SetPermissionMode` 只改本地设置并用于下一次 `turn/start`，无需额外 RPC。

## 7. Item / Thread / Turn 转换

- `userMessage.content`：文本合并为 `Turn.user`，不重复生成 `Item::UserMessage`；若含图片，则 `Turn.user=None` 并生成 `Item::UserMessage { text, images }`（图片路径/临时文件）。
- `agentMessage.text` → `Item::AgentMessage`；`reasoning` → `Item::Reasoning`。
- `commandExecution` → `Item::CommandExecution { command, output: aggregatedOutput, exit: exitCode, running: status=="inProgress" }`。
- `fileChange.changes` → `Item::FileChange`：`path/kind/diff` 解析 unified diff；`@@` hunk、old/new 行号、Add/Del/Ctx、增删计数、Binary 检测；无 diff 时计数 0、`hunks=[]`。
- `plan`、`contextCompaction`、`webSearch`、MCP/dynamic tool、sleep 等无 contract 对应项的 item：安全忽略（不 panic、不误映射）；如果后续要显示，另开 contract/additive 与 UI spec。
- `ThreadSummary.workspace_id`：按规范化 `cwd` 匹配 workspace（配置优先，前缀最长匹配；否则发现为 workspace，受 hidden 抑制）。`updated_at` 用 `updatedAt/recencyAt` 转中文相对标签（刚刚/N 分钟前/N 小时前/N 天前）；`branch` 取 `gitInfo.branch`；`unread` 取 readStates。
- `Thread.git` 在 `ThreadOpen` 后由本地 git 查询；先发 `ThreadChanged` 不等 git，随后 `GitStatusLoaded` 填充，避免打开会话被 git 阻塞。

## 8. 持久化、文件与 Git

- 状态目录优先级：`CDX_STATE_DIR` → `CODEX_WEB_STATE_DIR` → `~/.codex-web`；目录 0700。`workspaces.json` 读取 v2（`path/addedAt/pinned/pinnedAt` + `hidden`），坏 JSON 回退空且不崩。写临时文件后同目录原子 rename，文件 0600。
- 桌面独有 `workspaceNames` 存 `rune-state.json`（结构 `{ "version": 1, "workspaceNames": { "<abs path>": "<name>" } }`），不改 Go 文件。
- `ListFiles {root,dir}`：root 必须是已知工作区目录；dir 是 root 下相对目录（不得 `..`/逃逸）；只列单层：目录在前、隐藏项靠后、大小写不敏感；跳过 `.git`/`.DS_Store`；若是 git 仓库用 `git check-ignore` 尽力过滤忽略项；每目录上限 2000 条。发 `FilesChanged { workspace_id: 由 root 匹配到的工作区, root: node }`，node.path 为请求目录的绝对路径。
- `ReadFile {path}`：必须是已知工作区内的规范化路径（解析父目录 symlink 防逃逸）；2 MiB 上限；含 NUL 或非 UTF-8 → `binary=true, content=None`；成功 `content=Some`；错误发 `Error`。
- `GitStatus`：`rev-parse --show-toplevel` 判断仓库；branch=`rev-parse --abbrev-ref HEAD`（detached 用 `HEAD`）；dirty=`status --porcelain` 非空；ahead/behind=`rev-list --left-right --count @{upstream}...HEAD`，无 upstream 为 0；非仓库发 `status=None`，不是致命错误。
- `GitDiff`：path 按工作区相对路径处理（绝对路径先剥前缀）；支持 staged/worktree/untracked（未跟踪按 /dev/null 合成新增）；解析为 `FileDiff`；二进制检测；路径以 `--` 传给 git，禁用外部 diff 配置（`GIT_EXTERNAL_DIFF=`、`--no-color`）。

## 9. UI 整合与性能

- `State.core: Arc<dyn CoreHandle>`；`State::new(core, scene)` 通用。`main_state()` 默认用真实 `Core`；参数含 `--scene`/`--snap`/`--tree` 时使用 `MockCore`，保证截图与测试不启动真实 app-server。保留 `State::new_mock` 供测试。
- 构造时不再同步 `pump()` 假设 `Ready` 已到；发 `Bootstrap` 后由事件驱动。`Ready` 到达且无 active thread 时选第一条；`ThreadChanged` 到达才显示正文。`ThreadOpen` 不再强制打开 `th-rune-ui`。用户触发 `ThreadCreate` 时置 `awaiting_new_thread`，接受随后的新 `ThreadChanged` 并设为 active。
- `State::setup(&mut self, waker: Waker)` 存入 `WakeSlot`，并让真实 `Core` 的 notifier 调用它；`poll()` 只 drain/apply，不做 mock 定时器。`State` 内部保留未处理事件队列，单帧最多应用 512 个事件，余量留待下一帧（`tx.wake_after(0)`），同一批的同 item delta 合并后再返回 `true`。
- 事件归并：`ItemUpserted` 按 `(turn_id,item_id)` upsert 并维护 id→(turn,item) 索引；`ItemDelta` 追加到对应 item；`ItemRemoved` 删除；`TurnEnded` 更新状态；`RequestResolved` 清 pending。忽略非 active 线程的正文流，只更新 summary/status，保证内存。
- `ThreadsChanged { workspace_id: Some }` 合并该工作区线程；`None` 才全量替换。`ThreadRemoved` 清 active；`FilesChanged` 校验 workspace 后按 path 合并节点（根节点替换整树，子目录替换 children），展开空目录时发 `ListFiles` 懒加载。
- 文件树生产路径不再读 `fixtures::file_tree()`；`State.files_root: Option<FileNode>`，`expanded`/`selected_file` 保持；打开工作区发 `ListFiles {root,dir:""}`。Changes 页继续用 `thread.changed_file_list()`；选中文件可用 `GitDiff`/`ReadFile` 结果更新预览（若 UI 尚未有预览入口，本切片只保证事件进入 State）。
- 审批卡记录 pending request id，点击后禁用按钮，直到 `RequestResolved` 或错误；`ApprovalRequested`/`UserInputRequested` 不再重复发 `ThreadOpen`。
- 模型/权限保持乐观显示，真实值由下一次打开线程的 resume 响应回填。移除生产路径中的 `needs_mock_reply`/`tick`/`finish_turn`；mock 的延迟回复由测试专用驱动。
- `AppSpec::setup` 注入 Waker；关闭/退出 hook 与 `State::Drop` 发 `Shutdown`，避免残留 codex 子进程。

## 10. 错误与安全

- 用户可见错误用中文，附 RPC/操作名但不含 token、完整 shell rc、文件内容。重连期间的重复错误 2s 内去重。
- 所有文件系统入口做根目录约束与 symlink 解析；`GitDiff`/`git` 参数防注入；子进程不继承额外敏感变量；stderr 环形缓冲只保留 64 KiB。
- 不记录消息正文/审批详情/API key；状态目录/临时图片文件权限 0600。
- 所有通道/receiver 关闭后 actor 安全退出；重复 `Shutdown`、重复 `Bootstrap`、进程重复崩溃均幂等。

## 11. TDD 与测试计划（实现顺序）

1. **Contract 测试**：为 §3 新变体补 serde 往返与兼容测试（先失败）。
2. **协议/transport 单测（内存 transport）**：握手、id number/string、超时、通知分发、反向请求、超大行、EOF 重启、Shutdown 不重启、pending 失败。
3. **映射单测**：用户/agent/reasoning/命令/文件变更/审批/输入的 JSON 样本与 item 状态转换；unified diff 解析、binary、hunk 行号；thread status/turn status 映射；relative time。
4. **Actor 命令集成测试（FakeAppServer）**：覆盖 §6.2 每个 Command 的成功/错误路径；ThreadOpen generation 丢弃旧响应；只缓存 active thread；按线程 FIFO 发送；审批/输入的旧/新 response 格式；多问题拒绝/详细答案；重连后重开线程。
5. **持久化/文件/Git 测试（tempdir）**：workspaces.json v2 读写/损坏回退/原子写/hidden/符号链接去重；ListFiles 懒加载/上限/忽略；ReadFile 2MiB、二进制、逃逸拒绝；git 仓库/非仓库/untracked/二进制 diff。
6. **UI State 单测（ScriptedCore）**：异步 Ready 自动选线程；Ready 前不打开硬编码线程；ItemUpserted/Delta/TurnEnded 归并；budget 分批与合并；ThreadsChanged 分工作区合并；FilesChanged 懒合并；非 active 流不占正文；重复审批不重复发送；Waker 触发。
7. **Rune 交互/截图回归**：现有 `interaction_tests.rs` 全过；`--scene main/light/dark/...` 仍用 MockCore 出 PNG，视觉不变。
8. **真实 app-server 烟雾测试（`cdx-core`，`--ignored`，临时 `CODEX_HOME`/state/cwd）**：启动并握手、`thread/list`、`thread/start`、`thread/rename`、`thread/archive`、`thread/delete`、退出回收子进程；不读取用户 `~/.codex`，不做需要账号的 turn。

## 12. 验收标准

1. `cd desktop-rune && cargo test --workspace` 全部通过（含新增 contract/core/UI 测试）；`cargo build -p cdx-ui --features tooling` 通过。
2. FakeAppServer 测试覆盖全部 `Command`，且 `Bootstrap`/`Shutdown`/重连/审批/用户输入/多线程状态/本地文件与 git 均有失败用例与成功用例。
3. 真实 `codex app-server` 烟雾测试通过，退出后无残留子进程；测试目录在 `/tmp`，未触碰用户 `~/.codex` 与 `~/.codex-web`。
4. Rune 截图与交互回归通过：`main/light/dark/loading/empty/error/changes/overview/...` 不退化；生产启动不再依赖 mock 定时器。
5. 人工验收（真实本机）：工作区与 web 版一致显示；已有会话可见并能打开；发送消息流式显示，turn 结束状态正确；审批/拒绝/中断可用；新建/重命名/归档/删除/分叉/压缩可用；文件树懒加载、文件内容、Git 状态/diff 可用；关闭应用后 `ps` 无残留 `codex app-server`。

## 13. 文件级改动与所有权

- `cdx-contract/src/lib.rs`（串行先改）：§3 additive 变体 + 测试。
- `cdx-core/src/**`（主实现）：§4-§8。
- `cdx-ui/src/{state.rs,main.rs}` 与必要视图（在 contract/core 稳定后）：§9。
- `desktop-rune/Cargo.toml`（全局独占，最后加 `serde_json`/`base64`/dev `tempfile`）：依赖。
- 不改 `internal/**`、`cmd/**`、`public/**`、`desktop/**`。

## 14. 待人工确认

批准本 spec 后按 TDD 从 contract additive → protocol/transport → actor → files/git → UI 接入 → 真实烟雾测试实施；全部自验通过后通知人工验收，不自动提交/推送。

## 15. 自验记录（2026-12-20，分支 `feat/cdx-rune-ui`）

- `cargo test --workspace`：全部通过
  - `cdx-contract`：contract 测试 7 passed
  - `cdx-core`：lib 11（mock 8 + EventQueue 3）、client 6、commands 17、local_ops 21、mapping 35、protocol 6，real_app_server 1 ignored
  - `cdx-ui`：45 passed（interaction_tests 32 + state_tests 8 + 视图 5）
- `cargo build -p cdx-ui --features tooling`：通过，无 warning。
- `cargo test -p cdx-core --test real_app_server -- --ignored --nocapture`：通过（临时 `CODEX_HOME`/state/cwd，使用本机 `/Users/yujinping/.local/bin/codex`；覆盖 Bootstrap→Ready、thread/create、rename、archive、delete、Shutdown）；测试前后 `pgrep -f "codex.*app-server"` PID 集合一致，无新增残留子进程。
- `--snap` 截图回归：`main/light/dark/loading/empty/error/changes/overview/dialog/composer/search/pending/new-thread/waiting` 全部退出码 0 且产出非空 PNG；人工查看 `main/light/pending/error` 布局与主题无退化。
- EventQueue 溢出压缩（spec §5）：新增 3 个单测——70k 交替 delta/status 时队列始终低于 64k 阈值、压缩后每 item 单条合并 delta 且保留末尾 `ItemUpserted`；`ItemUpserted` 两侧 delta 不被跨段合并；`ThreadStatusChanged` 仅保留最新。
- 待人工验收（真实本机数据）：工作区/会话与 web 版一致显示、打开会话、发送与流式、审批/拒绝/中断、新建/重命名/归档/删除/分叉/压缩、文件树与 Git 预览、关闭后无残留 `codex app-server`。
