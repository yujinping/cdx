# CDX Rune 真实服务端 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 将 `cdx-core` 从 `MockCore` 补成完整真实服务端，并接入 `cdx-ui`，通过自动化与真实 `codex app-server` 烟雾验证。

**Architecture:** `Core` 以命令/事件队列暴露 `CoreHandle`；actor 串行化状态变更，非阻塞地向 `codex app-server` 读写 newline-delimited JSON-RPC；文件与 Git 命令进入独立 worker。UI 以 `Arc<dyn CoreHandle>` 注入，通过 Rune `Waker` 唤醒、批量归并事件；工作区兼容 `~/.codex-web/workspaces.json` v2。

**Tech Stack:** Rust 2024、`std::thread` + `mpsc` + `Mutex/Condvar`、`serde_json`、Rune pin `daff516c`；不引入 async runtime。

**Spec:** `docs/superpowers/specs/2026-12-20-cdx-rune-core.md`

## Global Constraints

- Contract 只加不破；既有变体不改名、不改字段语义。
- `WorkspaceId` 为规范化绝对路径。
- 只常驻一个完整线程正文；文件树懒加载。
- 自动测试只用临时 `CODEX_HOME` 与临时 state dir，不读写用户数据。
- 不修改 `cmd/`、`internal/`、`public/`、`desktop/`。
- 先写失败测试，再写最小实现；每步运行对应测试。
- 不自动提交/推送。

---

### Task 1: Contract additive 扩展

**Files:**
- Modify: `desktop-rune/crates/cdx-contract/src/lib.rs`
- Test: `desktop-rune/crates/cdx-contract/tests/contract.rs`

**Interfaces:**
- Produces: `UserInputAnswer`、`Command::RespondUserInputAnswers`、`Event::{ItemUpserted, ItemRemoved, RequestResolved, FileRead, GitStatusLoaded, GitDiffLoaded, ThreadRemoved}`。

- [ ] 在 `contract.rs` 的 `every_command_roundtrips`/`every_event_roundtrips` 加入每个新变体的具体样本，并新增 `legacy_item_updated_still_roundtrips`。
- [ ] 运行 `cargo test -p cdx-contract`，确认因缺失变体失败。
- [ ] 在 `lib.rs` 增加 `UserInputAnswer`、命令与事件变体，保持既有变体原样。
- [ ] 重新运行 `cargo test -p cdx-contract`，全部通过。

### Task 2: Core 基础类型、协议编解码与内存 transport

**Files:**
- Create: `desktop-rune/crates/cdx-core/src/{handle.rs,protocol.rs,transport.rs}`
- Modify: `desktop-rune/crates/cdx-core/src/lib.rs`, `desktop-rune/crates/cdx-core/Cargo.toml`
- Test: `desktop-rune/crates/cdx-core/tests/protocol.rs`

**Interfaces:**
- Produces: `JsonRpcId`（保留 number/string 原始值及 map key）、`JsonRpcMessage`、`encode_line`、`parse_line`、`Transport { send_line, recv_line, close }`、`MemoryTransport`。
- Produces: `Core::spawn(Config) -> Arc<Core>`，`Config { codex_bin, state_dir, codex_home, notifier, transport_factory, clock }`；`Core` 实现 `CoreHandle`。

- [ ] 测试 number/string id 互不碰撞、请求/响应/通知/错误解析、未知字段忽略、64 MiB 行上限错误、`MemoryTransport` 关闭后 recv 返回 EOF。
- [ ] 运行 `cargo test -p cdx-core --test protocol`，确认编译/断言失败。
- [ ] 实现 `protocol.rs`/`transport.rs` 与最小 `Core` 生命周期（不含业务命令），使测试通过。
- [ ] 运行 `cargo test -p cdx-core`。

### Task 3: 工作区持久化、文件系统与 Git

**Files:**
- Create: `desktop-rune/crates/cdx-core/src/{persist.rs,files.rs,git.rs}`
- Test: `desktop-rune/crates/cdx-core/tests/local_ops.rs`

**Interfaces:**
- Produces: `Store::load/save/add/remove/rename/pin/list`（读写 `workspaces.json` v2 + `rune-state.json`）；`normalize_path`、`workspace_id_for_path`。
- Produces: `list_dir(root, dir) -> Result<FileNode, String>`；`read_file(root, path) -> Result<FileReadData, String>`；`git_status(root) -> Result<Option<GitStatus>, String>`；`git_diff(root, path) -> Result<FileDiff, String>`；`parse_unified_diff(path, text) -> FileDiff`。

- [ ] 在临时目录写 `workspaces.json` v2 样本，测试 load/规范化/去重/hidden/原子写与坏 JSON 回退；测试重命名 sidecar 不覆盖 Go 字段。
- [ ] 在临时目录构造文件树与 git 仓库，测试单层懒列（目录优先、忽略 `.git`、上限）、ReadFile 二进制/2 MiB/路径逃逸、GitStatus 非仓库与分支、GitDiff 跟踪/未跟踪/二进制、unified diff hunk 行号。
- [ ] 运行 `cargo test -p cdx-core --test local_ops` 确认失败。
- [ ] 实现 `persist.rs`/`files.rs`/`git.rs` 至测试通过。
- [ ] 运行 `cargo test -p cdx-core`。

### Task 4: app-server 映射与 JSON-RPC 客户端

**Files:**
- Create: `desktop-rune/crates/cdx-core/src/{mapping.rs,client.rs}`
- Test: `desktop-rune/crates/cdx-core/tests/mapping.rs`, `desktop-rune/crates/cdx-core/tests/client.rs`

**Interfaces:**
- Consumes: Task 2 的 protocol/transport。
- Produces: `AppServerClient`（启动/握手/请求 id/超时/通知/反向请求/EOF/重启）；`map_thread`、`map_turn`、`map_item`、`map_thread_status`、`map_turn_status`、`map_approval_response`、`map_user_input_response`。

- [ ] 用真实 schema 的 JSON 片段测试 userMessage/agentMessage/reasoning/commandExecution/fileChange（含 hunk 解析）、turn/thread 状态、审批旧/新 method 的 decision payload、多 question 答案、thread/list 字段与相对时间。
- [ ] 用 `MemoryTransport` 测试 initialize、请求响应关联、number/string id、超时、通知与反向请求分发、超大行、EOF 失败 pending、重启退避、Shutdown 不重连。
- [ ] 运行 `cargo test -p cdx-core --test mapping --test client` 确认失败。
- [ ] 实现 `mapping.rs` 与 `client.rs`，使测试通过。
- [ ] 运行 `cargo test -p cdx-core`。

### Task 5: Core actor 完整 Command 实现

**Files:**
- Create: `desktop-rune/crates/cdx-core/src/actor.rs`
- Modify: `desktop-rune/crates/cdx-core/src/{lib.rs,handle.rs}`
- Test: `desktop-rune/crates/cdx-core/tests/commands.rs`

**Interfaces:**
- Consumes: Task 2-4。
- Produces: 全部 `Command` 的真实行为与事件流；FIFO per-thread 消息队列；active thread 单缓存；审批/输入 pending；重连重开；文件/Git 2-worker。

- [ ] 编写 `FakeAppServer` 测试驱动，覆盖 `Bootstrap`/工作区命令/线程列表/打开/加载历史/创建/重命名/归档/删除/分叉/压缩/发送/中断/审批/用户输入/权限/模型/Git/文件/搜索/Shutdown。
- [ ] 覆盖失败路径：未知请求、超时、旧 ThreadOpen 响应丢弃、多问题旧命令拒绝、审批重复/未知 id、重连后 pending 清空、慢 Git 不阻塞通知。
- [ ] 运行 `cargo test -p cdx-core --test commands` 确认失败。
- [ ] 实现 actor 与 handle，所有命令和事件按 spec 落地。
- [ ] 运行 `cargo test -p cdx-core`。

### Task 6: UI 接入真实 Core 与性能路径

**Files:**
- Modify: `desktop-rune/crates/cdx-ui/src/{state.rs,main.rs}`
- Modify: `desktop-rune/crates/cdx-ui/src/view/{timeline.rs,sidebar.rs,shell.rs}`（仅事件/稳定 key/文件树合并所需）
- Test: `desktop-rune/crates/cdx-ui/src/interaction_tests.rs` + `desktop-rune/crates/cdx-ui/src/state_tests.rs`

**Interfaces:**
- Consumes: Task 1 contract、Task 5 `cdx_core::Core`。
- Produces: `Arc<dyn CoreHandle>` State；`WakeSlot` + `AppSpec::setup`；512 事件/帧预算与同 item delta 合并；`ItemUpserted/ItemDelta/ItemRemoved/TurnEnded/RequestResolved/FileRead/Git*` 处理；文件树懒合并。

- [ ] 新增 `ScriptedCore` 测试：Ready 异步自动选线程、ItemUpserted/Delta/TurnEnded 归并、512 budget、ThreadsChanged 分工作区合并、FilesChanged 仅当前工作区懒合并、非 active 流不存正文、审批不重复发送、Waker 触发、Drop 发 Shutdown。
- [ ] 运行 `cargo test -p cdx-ui` 确认新增测试失败。
- [ ] 改造 `State` 与 `main`：移除生产 mock 定时器；`--scene/--snap/--tree` 使用 mock；真实启动用 `Core`；接入 setup/shutdown。
- [ ] 调整视图稳定 key 与文件树渲染，保持现有截图一致。
- [ ] 运行 `cargo test -p cdx-ui`。

### Task 7: 真实 app-server 烟雾与最终自验

**Files:**
- Create: `desktop-rune/crates/cdx-core/tests/real_app_server.rs`
- Update: spec 验收记录（只在验证通过后）

- [ ] 用临时 `CODEX_HOME`、临时 cwd、临时 state dir 启动真实 `codex app-server`，执行 initialize、thread/list、thread/start、thread/rename、thread/archive、thread/delete、Shutdown，并断言进程退出。
- [ ] 运行 `cargo test --workspace`。
- [ ] 运行 `cargo build -p cdx-ui --features tooling`。
- [ ] 运行 `cargo test -p cdx-core --test real_app_server -- --ignored --nocapture`。
- [ ] 生成 `--snap` 截图检查 main/light/dark 不退化；检查无残留 `codex app-server` 子进程。
- [ ] 记录自验结果，通知用户人工验收。
