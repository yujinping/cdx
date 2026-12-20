# CDX Rune UI：工作区与交互细节修正

> 状态：**已批准并实现** · 2026-12-20 · 分支：`feat/cdx-rune-ui` · 工作树：`cdx-worktrees/cdx-rune`
> 基于：`docs/superpowers/specs/2026-12-20-rune-ui-web-parity.md` 的审计结果
> 本 spec 修正其中「新建/分叉的事件接收」「添加工作区后的展开」「关注视图细节」「预览过期响应」四类行为，并允许为请求关联补充最小协议字段；其余已通过验收的树、菜单、Dialog、偏好和 chrome 行为保持不变。

## 1. 背景

当前实现完成了主要交互，但事件之间没有操作关联，UI 只能凭单个布尔值或 `workspace + path` 判断事件属于哪次操作。这会造成：

- 从非活动工作区分叉会话后，正文已切到新会话，活动工作区、文件树却仍留在原工作区。
- 新建或分叉后立即打开别的会话，延迟返回的新会话事件会覆盖用户最后一次选择。
- 无关的 `ThreadChanged` 会消耗等待标记；失败后标记又不会清除。
- 添加工作区失败或重复添加时，等待标记和展开偏好会残留。
- 同一路径的旧文件/Git diff 响应无法与后续请求区分。
- 关注视图不应用排序，运行中/等待会话缺少更新时间。
- 文件读取失败后仍一直显示「正在读取文件…」。

这些问题不是单独的测试遗漏，而是缺少明确的请求关联和状态归属。只靠更多启发式字段仍会产生竞态，因此本次选择带 `ActionId` 的最小协议扩展。

## 2. 方案比较

### A. 继续只在 UI 内猜事件归属

用「ID 是否已存在」「workspace 是否相同」「再来一个超时」判断。

- 成本最低，不改 contract/core。
- 并发新建、同一路径的文件响应、延迟错误仍无法可靠区分。
- 结论：不采用。

### B. 序列化操作，等待期间禁用导航

等待新建/分叉完成前禁用侧栏与工作区切换。

- 不改协议，竞态范围会缩小。
- 会让低频但正常的选择动作卡住，和「顺滑」目标冲突；文件同路径旧响应仍未解决。
- 结论：不采用。

### C. 最小请求关联 + 统一会话激活（采用）

- contract 为新建、分叉、添加工作区、读文件、Git diff 增加 `ActionId`；成功/失败事件原样带回。
- core 以「最后一次会话聚焦意图」为准：较早的新建/分叉即使稍后完成，也只更新列表，不抢回活动会话。
- UI 只在收到与当前待办匹配的成功事件时激活会话；激活统一同步工作区、文件树和正文。
- 旧事件、无关事件和失败事件都有明确归属，不再依赖猜测。

## 3. 协议与状态边界

### 3.1 ActionId

在 `cdx-contract` 新增透明字符串类型：

```rust
pub struct ActionId(pub String);
```

UI 使用进程内递增序列生成，例如 `ui-1`、`ui-2`。它只用于请求关联，不持久化，不跨进程重启复用。

以下命令新增 `action_id: ActionId`：

- `WorkspaceAdd { path, action_id }`
- `ThreadCreate { workspace_id, action_id }`
- `ThreadFork { id, action_id }`
- `ReadFile { path, action_id }`
- `GitDiff { workspace_id, path, action_id }`

以下结果带回同一个 ID：

- 新增 `Event::WorkspaceAdded { action_id, workspace }`：添加工作区成功。`WorkspacesChanged` 仍负责完整列表同步。
- 新增 `Event::ThreadCreated { action_id, thread }`：新建或分叉生成了新会话。是否成为当前会话由 core 的聚焦顺序决定，见 §3.2。
- `Event::FileRead` 与 `Event::GitDiffLoaded` 增加 `action_id`。
- `Event::Error` 增加 `action_id: Option<ActionId>`；与上述操作有关的错误必须携带原 ID，其他错误仍为 `None`。

所有新增字段两端同步发布，不要求新旧二进制互连。既有无关命令和事件不改形状。

### 3.2 最后一次会话聚焦意图生效

core 维护会话聚焦序号。处理下列命令时推进该序号：

- `ThreadOpen`
- `ThreadCreate`
- `ThreadFork`

新建/分叉在启动异步 RPC 时记录当时的聚焦序号。RPC 完成后：

1. 无论是否仍是最新意图，都把新会话加入摘要列表并发送 `ThreadsChanged`。
2. 始终发送带原 `action_id` 的 `ThreadCreated`，让 UI 可以结束对应待办。
3. 只有记录的序号仍等于当前序号时，core 才把该新会话设为内部活动会话。
4. 序号已经变化时，不得覆盖 core 的活动会话，也不得发送用于切换正文的普通 `ThreadChanged`。

因此，用户先发起分叉、随后明确打开另一个会话时，后一次打开始终获胜；较早的分叉仍会出现在列表中，但不会抢回界面。

失败时不改变活动会话，只发送带 `action_id` 的 `Error`。

### 3.3 UI 的待办与激活

UI 不再用裸 `awaiting_new_thread` / `awaiting_new_workspace` 布尔值，改为带 `ActionId` 的显式待办：

```text
PendingThreadActivation { action_id, workspace_id }
PendingWorkspaceAdd { action_id }
```

规则：

- 新的新建/分叉替换旧的待聚焦项，只允许当前 `action_id` 激活正文。
- 用户明确打开另一个会话时取消待聚焦项；后续延迟的 `ThreadCreated` 只结束对应请求，不切回该会话。
- `ThreadCreated` 只有在 ID 匹配当前待聚焦项时才能激活。普通 `ThreadChanged` 只更新已经打开的当前会话，绝不承担「接收新会话」职责。
- 连接断开、程序关闭或收到匹配的错误时清除待办，不能留下悬挂标记。
- 添加工作区只建立一个 `PendingWorkspaceAdd`；独立 `WorkspacesChanged` 不会清除或满足它。

激活一个会话必须经过同一个状态转换方法，原子完成：

1. 按 `thread.workspace_id` 设置 `active_ws`；
2. 工作区变化时清空文件树展开、所选文件、文件预览和 Git diff，并加载新工作区根目录；
3. 展开该工作区路径及祖先；
4. 设置 `active_thread`、正文、`scene`，清空正文 item 索引；
5. 清掉对应待办。

新建调用本身不再提前修改 `active_ws` 或 `active_thread`。工作区行可以立即展开，但旧正文、旧选中会话保持到新会话真正激活；失败时不发生工作区/正文切换。

## 4. 行为修正

### 4.1 添加工作区

- 发送 `WorkspaceAdd` 前不展开输入文本，也不写偏好文件。
- 收到匹配的 `WorkspaceAdded` 后，用 core 返回的真实 `Workspace.path` 展开该路径及祖先，再保存偏好。
- 重复添加一个已存在的工作区也视为成功：展开 core 返回的现有工作区路径，但不创建重复节点。
- 匹配的 `Error` 只显示错误并清除待办；不得产生任何展开偏好。core 保存工作区失败时只发送关联
  `Error`，不得再发送 `WorkspaceAdded`。
- 路径解析仍以 core 为准，UI 不解析 `~`、符号链接或卷根。

### 4.2 关注视图

- 当前「按名称」排序必须作用到关注视图的「等你处理」「运行中」「刚完成未看」三组；使用与工作区树相同的无 ICU 自然排序。
- 「已读」组保持 `attention_read_queue` 的最近阅读顺序，与 Web 一致，不随名称排序重排。
- 每条关注条目始终显示更新时间；运行中或等待处理时，状态标记与更新时间同时存在，不再互相替代。
- 空标题统一显示为「未命名会话」，搜索仍只匹配原始 `ThreadSummary.title`。

### 4.3 文件与 Git diff 请求

- `select_file` / `select_changed_file` 每次生成新 `ActionId`，并把对应预览置为 `Loading { action_id }`。
- `FileRead` / `GitDiffLoaded` 只有 `action_id` 等于当前选择时才可写入；路径和工作区校验继续保留，但不再单独承担过期判断。
- 同一路径 A → B → A 的旧响应必须被拒绝，因为它携带旧 `action_id`。
- 匹配的读取错误把预览置为 `Failed { message }`，在预览区显示错误，不只依赖 Toast；不得继续显示加载态。
- 切换文件立即进入新的加载态；切换工作区清空所有请求状态。

### 4.4 文件预览内存上限

- UI 仅保留并渲染当前文件的前 **256 KiB** 文本，截断点落在合法 UTF-8 边界。
- 原文件超过上限时显示明确提示「仅显示前 256 KiB，文件共 X」，并保留原始大小展示。
- 二进制和实际读取失败使用各自独立状态。超过 core 的 2 MiB 读取限制时显示读取错误，不截断成误导性的空内容。

### 4.5 工作区树与性能

- 路径为 `/` 的真实工作区在树视图必须保留为可见节点；仍不显示合成的总根。
- 构建工作区树时先按 `workspace_id` 建一次线程索引，再为每个工作区取候选，避免每个工作区都扫描整份线程列表。
- 搜索标题、排序标签和数字段在比较前一次准备，比较器内部不创建字符串或字符数组。
- 仅保留节点需要的 ID、路径、名称和计数；不得缓存完整 `ThreadSummary`、文件树或正文。

### 4.6 顶部动作视觉

- `ws-new-thread` 与 `ws-add` 必须使用不同图标：前者表达新对话/编辑，后者表达向工作区列表添加目录。
- 保留各自稳定 key、无障碍 label 与点击区域；不新增文字换行，不扩大侧栏头部高度。

## 5. 文件级改动

- `desktop-rune/crates/cdx-contract/src/lib.rs`：新增 `ActionId`、命令字段和关联事件/错误字段。
- `desktop-rune/crates/cdx-core/src/actor.rs`：传递 `ActionId`，维护会话聚焦序号，发送 `WorkspaceAdded` / `ThreadCreated` / 关联错误。
- `desktop-rune/crates/cdx-core/src/mock.rs`：同步新命令、事件，便于 UI 测试覆盖成功与交错顺序。
- `desktop-rune/crates/cdx-ui/src/state.rs`：待办状态、统一会话激活、匹配事件、预览 loading/ready/failed、256 KiB 截断。
- `desktop-rune/crates/cdx-ui/src/workspace_tree.rs`：最小线程索引、无比较期分配的排序键、真实根工作区、关注视图排序输入。
- `desktop-rune/crates/cdx-ui/src/view/sidebar.rs`：关注条目始终显示更新时间、空标题回退、不同头部图标。
- `desktop-rune/crates/cdx-ui/src/view/inspector.rs`：失败态、截断提示，只接受当前 action 对应结果。
- `desktop-rune/crates/cdx-ui/src/view/widgets.rs`：新增新对话/添加目录图标。
- 对应 contract/core/state/interaction 测试。
- 不改 Go/Web 实现、`public/`、打包流水线或偏好文件格式。

## 6. TDD 测试清单

先补下列失败测试，再实现：

1. **ActionId 往返**：新增命令、成功事件、关联错误、文件/diff 事件全部保留同一个 ID；普通错误仍可无 ID。
2. **跨工作区分叉**：活动在 A，分叉 B 的会话；匹配 `ThreadCreated` 后 `active_ws == B`，文件树切到 B，A 的文件选择与预览被清空。
3. **最后一次聚焦获胜**：分叉未完成时打开另一会话，旧分叉只进入列表，不改变正文和活动工作区；新打开成功。
4. **无关事件不消费待办**：等待新建期间收到当前或其他已有会话的普通 `ThreadChanged`，待办保留；匹配的 `ThreadCreated` 才激活。
5. **关联失败**：新建/分叉失败清掉匹配的待办、不改变当前工作区；无关 `Error(None)` 不清它。
6. **添加工作区**：成功前不写展开偏好；收到真实路径后才写入并展开；失败、无关 `WorkspacesChanged`、重复路径都不留下悬挂标记。
7. **文件/diff 关联**：A → B → A 后，旧 A 响应被拒绝；错误事件显示内联失败态；同路径的新响应正常显示。
8. **预览上限**：多字节 UTF-8 文件在 256 KiB 边界安全截断，显示原大小和截断提示；二进制与读取错误不混淆。
9. **关注视图**：按名称排序作用于前三组但不重排已读队列；运行中与等待条目同时显示时间和状态。
10. **根工作区与性能纯函数**：`/` 真实工作区在树视图保留；索引结果与旧逐工作区扫描一致；自然排序结果保持一致。
11. **回归**：工作区树/上限/搜索/菜单/Dialog/偏好现有测试全过；`cargo test --workspace` 与工具构建通过；既有截图场景不退化，并走查关注排序、失败预览和两种顶部动作图标。

## 7. 验收标准

1. 从任意工作区分叉或新建后，正文所属工作区、侧栏选中项、文件树和检查器始终一致。
2. 用户最后一次会话选择不会被较早的异步结果覆盖；失败或断线后没有残留等待状态。
3. 添加工作区失败不产生偏好写入；成功只展开 core 返回的实际路径。
4. 关注视图的排序、时间、空标题和状态标记与约定及 Web 一致。
5. 文件/Git diff 不显示同一路径的历史响应，读取失败不再永久加载；大文本保留内存有明确上限。
6. 构建工作区树的扫描复杂度不再随「工作区数 × 会话数」增长；文件预览比较不再持续分配字符串。
7. `cargo test --workspace`、`cargo build -p cdx-ui --features tooling` 与帧/截图走查通过。

## 8. 非目标与 Ruling

- **非目标**：不做全文虚拟化、文件编辑、Markdown 渲染、附件预览、归档筛选、拖拽排序或新的快捷键。
- **Ruling 1**：为可靠关联允许修改 `cdx-contract` / `cdx-core`；只增加本 spec 列出的字段和事件，不顺带扩展其他协议。
- **Ruling 2**：用户明确打开会话、新建或分叉时，以最后一次聚焦意图为准；较早完成的异步操作仍保存到列表，但不抢焦点。
- **Ruling 3**：新建本身不提前切换活动工作区；只有成功激活完整会话时才统一切换。
- **Ruling 4**：关注视图的「已读」组保留阅读队列顺序，不应用名称排序；其余三组应用当前排序。
- **Ruling 5**：文件预览只保留前 256 KiB；这不是完整文件读取器，超大文件提示用户用编辑器打开。
- **Ruling 6**：UI 不自行解析工作区路径；任何展开偏好都只能使用 core 返回的路径。
