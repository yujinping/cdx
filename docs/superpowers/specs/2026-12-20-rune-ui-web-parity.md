# CDX Rune UI：工作区树、视图选项与交互响应对齐 Web UI

> 状态：**已批准 · 实现完成，待人工验收**（2026-12-20）
> 日期：2026-12-20 · 分支：`feat/cdx-rune-ui` · 工作树：`cdx-worktrees/cdx-rune`
> 只读参考：`public/wstree.js`、`public/sidemenu.js`、`public/threadwindow.js`、`public/attentionview.js`、`public/app.js`
> 关联：`2026-12-20-rune-ui-chrome-pane-toggles.md`、`2026-12-20-rune-ui-chrome-polish.md`、`2026-12-20-cdx-rune-core.md`
> 本 spec 取代 `2026-12-20-rune-ui-chrome-pane-toggles.md` 中「不持久化左栏开关」一项；其余 chrome、交通灯和断点规则不变。

## 1. 目标

让 Rune 原生 UI 在**导航、展开/收起、视图切换、工作区和会话操作、文件/更改预览**这些高频交互上，与 CDX Web UI 的动作和结果一致：

- 点击工作区行是展开/收起，不再隐式切换工作区；树按目录层级展示，合成目录只在分叉处出现。
- 左栏提供与 Web 一致的「视图选项」：按工作区 / 按工作区树 / 关注，每工作区会话上限，最近更新 / 按名称排序，刷新会话。
- 新建会话、工作区操作、会话操作、搜索，以及右栏文件/更改预览都产生真实结果，不保留只弹 Toast 的占位按钮。
- 视图、展开、左右栏开关等界面偏好重启后保留。

范围限定在 `desktop-rune/crates/cdx-ui`；不改 Go/Web 实现，不改 `cdx-contract`，不新增服务端协议。

## 2. 交互规则

### 2.1 工作区树模型

新增纯模块 `workspace_tree.rs`，把 `Workspace` + `ThreadSummary` 推导成只包含 ID 和计数的视图模型，渲染层再按 ID 查标题，不在每帧克隆整份会话。

```text
WorkspaceNode
  path            节点路径，也是展开状态和元素 key
  name            最后一级目录名（真实工作区优先用 Workspace.name）
  workspace_id    Some = 真实工作区；None = 合成目录
  pinned          真实工作区的置顶标记
  threads         本层会话 id，按当前排序/上限后的结果
  children        子节点
  shown_total     子树当前显示数
  candidate_total 子树过滤后、应用上限前的总数
```

规则与 `public/wstree.js` 一致：

1. 路径先规范化（统一 `/`、去掉重复和尾部分隔符，保留卷根）；按目录边界判断祖先，`/a` 是 `/a/bc` 的祖先，`/a` 不是 `/ab` 的祖先。
2. 真实工作区即使没有会话也保留；同一条路径只出现一次。
3. 目录中间层是合成节点。合成节点只有一个子节点时压平；不显示合成的总根或卷根；只在真正分叉处显示目录。
4. 渲染顺序始终是：**子目录在前，本层会话在后**。合成节点本身没有会话。
5. `shown_total` / `candidate_total` 递归汇总本层和子节点。只在候选数大于当前显示数时把计数显示为 `shown/candidate`，否则只显示一个数字。
6. 只有真实工作区有 `＋` 和 `⋯`；合成节点整行点击只负责展开/收起。

三种显示方式：

| 模式 | 行为 |
|---|---|
| 按工作区（扁平） | 每个工作区一个顶层节点，不做路径嵌套；仍可展开/收起本工作区的会话。 |
| 按工作区树 | 默认模式。使用上面的路径树规则。 |
| 关注 | 不显示工作区树，按四组展示会话（见 §2.4）。 |

搜索在所有模式下先做：对 `ThreadSummary.title` 做不区分大小写的包含匹配，保留仍能到达匹配会话的工作区/祖先节点；本地过滤，不发 `SearchThreads` 后覆盖整份快照。搜索无结果时显示「没有匹配的会话」。

### 2.2 展开/收起

- `State.workspace_expanded: HashMap<String, bool>` 保存用户显式选择；未命中的路径按默认规则：`path == active_ws` 或它是 `active_ws` 的祖先时为展开，否则收起。
- 工作区行整行点击（包括点击箭头）切换该节点；切换只影响展开状态，**不调用 `select_workspace`**，不改变 `active_ws`，不打开会话。
- 收起节点同时隐藏子目录和本层会话；箭头随状态在右/下之间切换。
- 打开会话、在某个工作区新建会话、添加工作区后，把该路径及所有祖先设为展开。
- 活跃工作区只有真实工作区那一行有选中强调；合成祖先即使处于活动路径上也不显示活跃强调。折叠的祖先不显示活动边或活动底。
- 工作区行上的 `＋`、`⋯`，以及会话行上的 `⋯` 都属于行内动作：点击它们不能同时触发展开/收起或打开会话。
- 窄窗图标轨（`sidebar-rail`）保持原有「点击切工作区」行为，不受本规则影响。

### 2.3 视图选项菜单

侧栏头部把原 `ws-refresh` 换成 `ws-view-menu`（标签「视图选项」）；刷新移入菜单。菜单内容按 Web 的顺序：

1. **显示方式**：按工作区 / 按工作区树 / 关注，单选，默认 `tree`。
2. **每个工作区会话上限**：一级只占一行，显示 `启用上限` 或 `已启用 · N 条`。点击进入同一浮层的二级面板「每个工作区显示数量」，选项 `5 / 10 / 15 / 20`，底部「关闭上限」。默认 `{enabled:false, count:10}`；一级首次开启沿用 10；选数量即启用；关闭只把 `enabled` 设回 false，保留数量。
3. **排序方式**：最近更新 / 按名称，默认最近更新。最近更新保持 core 返回顺序；按名称对标题做不区分大小写、数字连贯的自然排序（空标题为「未命名会话」），不承诺中文拼音序。
4. **刷新会话**：发送 `Command::ThreadList { workspace_id: None, query: "" }`，不发送 `Bootstrap`，不重启 core。

上限只作用真实工作区的**本层会话**，不限制整个树；关注视图不应用上限。实现顺序固定为：搜索过滤 → 本层上限 → 排序 → 组装树。上限开启时，按当前顺序保留前 N 条；当前会话若在候选中但落在窗口外，替换掉最后一个非当前项，仍不超过 N 条。搜索后匹配到的旧会话也应能进入窗口。

不渲染「隐藏已归档 / 仅显示已归档」两项：当前 contract 的 `ThreadSummary` 没有归档字段，`ThreadList` 也固定查未归档列表；显示这两个选项会变成假操作。归档列表与筛选另立 contract 切片。

### 2.4 关注视图

复用 Web `attentionview.js` 的分组和优先级，会话只出现在第一个命中的组：

1. **等你处理**：`WaitingApproval` / `WaitingInput`。
2. **运行中**：`Running`。
3. **刚完成未看**：`unread`，且不是当前会话。
4. **已读**：内存中的最近查看/完成队列，最多 3 条，排除已进入前三组的会话。

点条目打开会话。打开未读会话、当前会话收到 `TurnEnded` 后，把该 ID 追加进已读队列并去重、截到 3 条；队列不跨进程持久化。条目显示会话标题、工作区名、未读/运行标记和更新时间；空态文案「现在没有需要关注的会话」。搜索会先过滤候选人选。

### 2.5 新建会话与工作区/会话操作

侧栏头部新增 `ws-new-thread`（「新对话」）：在当前 `active_ws` 新建；没有活动工作区时选第一个；一个工作区都没有时打开「添加工作区」对话框。行为复用 `ThreadCreate`，发送后等 `ThreadChanged` 再把新会话设为当前，不预造摘要。

工作区行：`＋` 在该工作区新建会话（先设为 `active_ws`、展开该行及祖先，再发命令）；`⋯` 打开菜单：

- 置顶 / 取消置顶 → `WorkspacePin`。
- 从列表移除 → 先确认，说明「不会删除磁盘文件，会话仍保留在历史中」，确认后发 `WorkspaceRemove`。
- 合成目录没有该菜单。

会话行：`⋯` 打开菜单，按 Web 顺序只保留本切片可实现的动作：

- 重命名 → 输入框预填原标题；去空白后为空或未变化则不发送；确认发 `ThreadRename`。成功后标题以 core 事件为准。
- 分叉会话 → `ThreadFork`；把待接收的新会话标记为当前，收到新 `ThreadChanged` 后打开。
- 压缩上下文 → 二次确认，说明会生成摘要并可能消耗模型用量；确认后发 `ThreadCompact` 并提示「正在压缩上下文…」，错误由 core 的 `Error` 覆盖提示。
- 归档 → `ThreadArchive`；当前会话被移除后清空正文，显示空白新会话态，不自动创建服务端会话。
- 删除… → 危险确认，明确不可恢复，确认后发 `ThreadDelete`；当前会话处理同上。

所有确认/重命名使用统一 Dialog；`dialog-confirm` / `dialog-cancel`、Enter/Esc、点击遮罩取消都要工作。取消不产生任何命令。同一时刻只允许一个菜单或一个对话框；打开另一个先关闭前一个。

### 2.6 右栏预览与视图

保留现有「文件 / 更改 / 概览」三标签和分段控件，不新增第四标签：

- **文件**：目录行继续展开/加载；文件行选中后，在树下方显示该文件的预览区（`file_preview`）。文本用等宽字体、可滚动、显示大小；二进制显示「二进制文件，无法预览」；请求未返回时显示加载态。切换文件立即更新选中项，旧请求返回时若路径不等于当前选择必须丢弃。
- **更改**：列表仍来自当前会话的文件变更。点击文件发 `GitDiff`；预览优先显示 `git_diff_preview`（同样校验工作区与路径，忽略过期响应），未返回时用会话自身 `FileChange` hunk 兜底。显示文件名和增删计数；无文本差异显示二进制/无差异提示。
- **概览**：保持当前会话、仓库和运行时信息。
- 右栏 `inspector-menu` 的「更多菜单（Day 2）」占位 Toast 删除，换成真实菜单：刷新文件（对当前根发 `ListFiles`）、刷新 Git 状态（有活动工作区时发 `GitStatus`）、关闭检查器。没有可执行项时禁用对应菜单项。
- 切换会话或工作区时，沿用当前标签；换工作区时清空文件树展开、所选文件与两类预览，避免串目录显示。

### 2.7 侧栏开关与界面偏好持久化

沿用顶栏左右栏开关和 resizer，不新增 Web 式左上胶囊按钮。以下偏好写入 `rune-ui-prefs.json`（v1），退出重开保持：

```text
view_mode             ""/workspace/tree/attention，默认 tree
sort                  updated/name，默认 updated
session_limit         {enabled, count}；count 仅 5/10/15/20，非法回退 10
workspace_expanded    path -> bool（显式覆盖）
sidebar_open          默认 true
inspector_open        默认 true
inspector_tab         files/changes/overview，默认 files
```

- 文件位于 core 使用的状态目录，路径解析复用 `cdx_core::Config::state_dir()` 的优先级，UI 不自行重写环境变量规则。文件权限 0600，临时文件 + rename 原子写；缺失、损坏或未知字段回退默认值，不阻止启动。
- 每次用户切换上述项即保存；保存失败保持内存态并只提示一次，不打断操作。测试与截图场景不写用户目录。
- `read_queue`、搜索文本、菜单开合、当前会话不持久化。原有不持久化 `sidebar_width` / `inspector_width` / 主题偏好保持现状。

## 3. 性能与状态边界

- 树/关注/排序/上限由纯函数计算，单个节点只保存路径、ID 和计数；渲染时用一次建好的 ID→`ThreadSummary` 索引查标题，不克隆完整会话正文或文件树。
- 任何菜单动作只改 `State` 和发送一个 `Command`；保存偏好只写一个很小的 JSON 文件，不做网络/目录扫描。
- 文件内容只保留当前所选一份；Git diff 只保留当前所选一份；工作区树不缓存完整文件树。
- 界面状态立即反映展开、排序、筛选和标签切换；会话列表、标题、归档、删除、分叉、新建仍以 core 的 `Event` 为权威，不在 UI 预造服务端结果。

## 4. 文件级改动

- 新增 `desktop-rune/crates/cdx-ui/src/workspace_tree.rs`：路径规范化、祖先判断、树构建/压缩、会话窗口、排序、关注分组及纯单测。
- 新增 `desktop-rune/crates/cdx-ui/src/preferences.rs`：偏好结构、默认/校验、JSON 读取与原子写及临时目录测试。
- 新增 `desktop-rune/crates/cdx-ui/src/view/sidebar_menu.rs`：视图选项、上限二级面板、工作区菜单、会话菜单、检查器菜单及其 Dialog 的渲染/动作。
- 修改 `desktop-rune/crates/cdx-ui/src/state.rs`：展开/视图/上限/排序/已读队列状态；创建/重命名/分叉/压缩/归档/删除方法；偏好加载保存；处理 `WorkspacePin` 等事件结果与过期预览响应。
- 修改 `desktop-rune/crates/cdx-ui/src/view/sidebar.rs`：树/扁平/关注渲染、行内动作、搜索与稳定 key。
- 修改 `desktop-rune/crates/cdx-ui/src/view/shell.rs`：把 overlay layer 传入侧栏，并挂载统一菜单/确认/重命名 Dialog。
- 修改 `desktop-rune/crates/cdx-ui/src/view/inspector.rs`：文件预览、Git diff 预览、过期响应保护、真实更多菜单。
- 修改 `desktop-rune/crates/cdx-ui/src/view/topbar.rs`、`view/toolbar.rs`：左右栏/标签切换改走保存偏好的 State 方法。
- 修改 `desktop-rune/crates/cdx-ui/src/main.rs`：生产启动从 `Config::state_dir()` 装载偏好；Esc 按浮层层级关闭（先对话框，后菜单）。
- 修改 `desktop-rune/crates/cdx-ui/Cargo.toml`：加入 workspace 的 `serde` / `serde_json`，测试用 `tempfile`。
- 修改 `desktop-rune/crates/cdx-ui/src/state_tests.rs`、`interaction_tests.rs`：补下列测试并更新被本契约替代的旧断言。
- 不改 `public/`、`cmd/`、`internal/`、`cdx-contract`、`cdx-core` 或打包流水线。

## 5. TDD 测试清单

1. **树纯函数**：扁平模式不嵌套；树模式压平单子合成目录、分叉处保留合成目录、不输出总根；子目录排在本层会话前；`/a` 不误判为 `/ab` 祖先；计数含子树；搜索和上限先后顺序正确；上限保留当前会话且不超 N；名称排序稳定。
2. **关注分组**：四组优先级不重复；当前未读不进「刚完成未看」；已读队列去重、限 3；空态。
3. **偏好**：默认值；非法数量回退 10；读写往返；损坏文件回退；重启装载 view/sort/limit/expand/sidebar/tab。
4. **State**：行切换展开不改 `active_ws`；打开会话/新建/添加展开祖先；无工作区点新对话打开添加框；各工作区/会话动作只发对应 `Command`，取消不发；归档/删除当前会话清空正文；未读打开与 `TurnEnded` 更新已读队列；过期 `FileRead` / `GitDiffLoaded` 被忽略。
5. **Headless Runtime 交互**：点击 `ws-node-*` 整行收起/展开且箭头同步；点击 `thread-*` 打开但不误触折叠；`ws-node-new-*` / `ws-node-menu-*` 不触发行本身；视图菜单切三种模式、上限二级面板、排序和刷新命令；工作区菜单和会话菜单能打开、取消/确认；`inspector-menu` 不再显示占位 Toast；文件预览文本/二进制和更改 diff 渲染。
6. **回归**：既有 toolbar/inspector/topbar/resizer/theme 测试随新行为更新后全过；`cd desktop-rune && cargo test --workspace`；`cargo build -p cdx-ui --features tooling`；`--snap` 的 main/light/dark/empty/changes/overview 不退化，并增加 tree-collapsed、view-menu、attention、thread-menu、file-preview 场景供人工走查。

## 6. 验收标准

1. 左侧工作区行点哪里都只展开/收起；收起后子目录和本层会话消失，其他工作区不受影响；当前工作区/会话所属祖先在打开会话后自动展开。
2. 三种显示方式、会话上限、排序、刷新与 Web 的结果一致（归档筛选除外，原因见 §2.3）。上限截断时计数为 `shown/candidate`。
3. `ws-new-thread`、工作区 `＋`、工作区 `⋯`、会话 `⋯` 都产生真实命令或确认框；没有占位 Toast、空点击或误触发折叠。
4. 文件点击后能看到内容或明确的二进制/加载状态；更改点击后能看到真实 Git diff 或会话 diff；切换选择不会显示过期内容。
5. 收起左栏、切换右栏标签、切换视图/排序/上限、展开工作区后重启应用，状态保持。
6. `cargo test --workspace` 和工具构建全过；真实应用人工走查上述场景，无卡顿和无响应。

## 7. 非目标与 Ruling

- **非目标**：工作区拖拽排序、右键原生菜单、在访达显示、在终端打开、复制路径、导出 Markdown/JSON、复制 resume 命令、归档列表/筛选、会话全文/预览搜索、附件预览与 Markdown 文件操作。需要平台剪贴板/Shell API 或 contract 新字段的部分另立切片。
- **Ruling 1**：`ThreadSummary.updated_at` 是「刚刚/N 分钟前」这类展示字符串，不能可靠排序；「最近更新」和上限窗口都以 core 返回顺序为准。
- **Ruling 2**：Rune 不引入 ICU；「按名称」使用稳定的不区分大小写自然排序，不承诺与浏览器 `localeCompare('zh')` 的拼音顺序逐字一致。
- **Ruling 3**：搜索只在 UI 本地按标题过滤，避免 `SearchThreads` 用全局替换覆盖当前快照；搜索预览/全文需先给 contract 增字段。
- **Ruling 4**：归档筛选不显示假开关，等 contract 能区分未归档/已归档列表后再做。
- **Ruling 5**：右栏不复制 Web 的动态多标签体系，保留现有固定三标签；文件预览在同标签内展开，以降低状态与内存复杂度，但点击和结果反馈保持一致。
- **Ruling 6**：当前 Rune 桌面打包目标为 macOS 13+，路径规范化按 POSIX 根 `/` 处理；本端不解析 `~` 或符号链接，添加工作区的实际路径以 core 返回为准，收到 `WorkspacesChanged` 后展开该实际路径及祖先。Windows 盘符/UNC 卷根不在本切片范围，待启用 Windows 打包时另立 spec。
- **Ruling 7**：Esc 按视觉层级从最上层关闭，即先关闭当前对话框再关闭菜单；正常交互同一时刻只允许一个菜单或一个对话框，此顺序仅用于状态残留时仍保持模态层优先。
