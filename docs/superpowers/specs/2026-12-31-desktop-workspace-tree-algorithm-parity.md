# Desktop 左侧工作区树算法对齐 Web UI

> 状态：**已批准** · 2026-12-31 · 分支 `refactor/kernel-viva`
>
> 一句话：Desktop 把启动目录（boot CWD `/Users/edy`）当成当前工作区塞进真实工作区组，
> 导致左侧树顶层多出 `edy` 节点、默认展开与翻页都和 Web 不一致；按 Web 的
> `state.cwd` / `threadGroups()` / `wstree.js` / `threadwindow.js` 规则逐条对齐。

## 1. 现状与证据

用同一守护进程（`127.0.0.1:5299`）、同一份 `/api/workspaces` + `/api/threads` 数据和
1680×958 窗口做真实窗口对比（Chrome Web UI vs `/Applications/cdx-desktop.app`）：

| 项 | Web（`public/app.js`） | Desktop（当前） |
| --- | --- | --- |
| 顶层树 | `workspace` → `yujinping.top` → `cdx`（当前 cwd=cdx，`/Users/edy` 被压缩掉） | `edy 201` → `workspace`、`orca`、`bots`（boot CWD 被当成真实工作区，阻止压缩） |
| 当前工作区 | 启动 `cwdAllowed(localStorage.cwd) ? 上次 : (workspaces[0] ?? boot.cwd)`；选择工作区/添加/新建到目录持久化；打开会话 `setCwd(thread.cwd)` | `WorkDir = boot.CWD` 写死；打开会话不改；选择工作区不落盘 |
| 展开默认 | `state.expanded[path] ?? (path === cwd \|\| isAncestor(path, cwd))`；打开会话强制展开该路径及祖先；展开表持久化 | 展开表仅内存；打开会话不强制展开/祖先 |
| 加载更多 | `hasExpandedWorkspace` 只有**真实**（非 synthetic）工作区展开才算 | 展开的合成目录也算 → 子项全折叠时也自动翻页（本次对比里 Desktop 已翻到 201 条，Web 停在 105 条） |
| 搜索 | 服务端 `search` 结果直接作为候选 | 服务端结果再经本地 `FilterThreads` 二次过滤（会丢掉 current/running 保留行、preview 80 字之后命中的行） |
| 线程 cwd 顺序（决定工作区路径出现顺序） | 按 `updatedAt` 降序 | 按 `ThreadActivityTime`（updatedAt/createdAt/firstMessageAt 取最大）降序 |

数据验证：把同一份 `/api/workspaces` + `/api/threads?limit=200` 同时喂给
`public/wstree.js` + `threadGroups()` 和 `desktop/app.WorkspaceGroups()` +
`BuildWorkspaceTree()`：

- `cwd = /Users/edy/workspace/yujinping.top/cdx` 时两棵树**逐节点一致**（顶层
  `workspace` / `orca` / `bots` 三棵）；
- `cwd = /Users/edy` 时 Desktop 多出真实 `edy` 节点（`workspace`/`orca`/`bots` 挂其下），
  与桌面截图完全一致。

即：树构建本身（`wstree.js` → `workspace_tree.go`）已对齐，偏差在工作区组的数据来源与
几处外围规则。

## 2. 决策（Ruling）

- **Ruling 1：当前工作区 = Web 的 `state.cwd`**。Desktop 的 `WorkDir` 语义改成 Web 的
  当前工作区，不再固定为 boot CWD：
  - 启动（`LoadBootstrap`）：`Local.Cwd` 合法 → 用它；否则第一个已保存工作区；
    否则 `Boot.CWD`。
  - `cwdAllowed(p)`：`p` 等于 `Boot.CWD` 或任一已保存工作区路径，或位于其下
    （`base + "/"` 前缀；对应 `public/app.js` 的 `cwdAllowed`）。
  - 选择工作区（输入框下拉）、添加工作区、树行「＋」新建、打开会话都会更新并写回
    `Local.Cwd`（Web `LS.set('cwd', …)` 的等价物）。
  - `NewThread` 不改它（Web `newThread()` 不改 `state.cwd`）。
  - 移除当前工作区时切到下一个已保存工作区 → `Boot.Home` → `/`
    （Web `removeWorkspace`）。
  - `CurrentCwd()` 仍保持“当前会话 cwd 优先、否则 WorkDir”；对齐后两者相同。
- **Ruling 2：`WorkspaceGroups` 完全复刻 `threadGroups()`**：
  - 路径顺序：已保存工作区（服务端顺序）→ 当前 cwd → 线程 cwd（按 `updatedAt`
    降序、稳定）去重；
  - 隐藏工作区只在有搜索或「仅显示已归档」时忽略；
  - 候选 = `cwd == path` 的线程，**不做**额外本地过滤（服务端搜索结果是唯一来源）；
  - `pinned`/`exists` 取自已保存工作区，未保存路径默认 `false`/`true`；
  - 之后才做会话上限窗口 + 排序（已与 `threadwindow.js` 一致，不改）。
- **Ruling 3：`hasExpandedWorkspace` 复刻 `wstree.js`**：节点未展开 → 跳过；真实节点展开
  → true；合成节点 → 递归子节点。仅真实工作区展开才触发滚动到底自动翻页。
- **Ruling 4：展开状态对齐 Web 的 `ws-expanded`**：持久化到 Desktop 本地配置
  （`LocalConfig.WSExpanded map[string]bool`）；打开会话时把该会话 cwd 与树上祖先路径
  强制展开并持久化（Web `applyResumeSettings` → `expandAncestors`）；选择工作区/添加/
  「＋」新建同样展开该路径并持久化。
- **Ruling 5：「按名称」排序本轮不改**。Web 用 `localeCompare('zh', {numeric:true,
  sensitivity:'base'})` 依赖 V8/ICU；Go 标准库无中文拼音排序，`x/text/collate` 与 ICU
  的脚本/标点顺序也不一致，贸然替换只会从一种偏差换成另一种。保留现有 `compareNames`
  近似（代码里已标注为已知偏差），不在本次 spec 范围。
- **Ruling 6：不改 Web UI、不改服务端 API**；`workspaces` 数据形状已够用。

## 3. 对齐后的行为

1. 启动：当前工作区 = 上次选中的（合法）→ 首个已保存工作区 → boot CWD；树里不再因
   boot CWD 多出真实工作区节点。
2. 打开会话：当前工作区切到会话 cwd，并展开该路径及其所有树祖先（即使之前手动折叠过）。
3. 树的顶层与压缩规则与 Web 一致：cwd 在某已保存工作区下时，boot CWD（如 `/Users/edy`）
   作为合成目录被压平，顶层直接是 `workspace` / `orca` / `bots` 等分叉节点。
4. 搜索：服务端返回什么就展示什么，不再本地二次过滤；搜索时隐藏工作区重新出现。
5. 工作区路径顺序：已保存 → 当前 cwd → 线程 cwd（`updatedAt` 降序）。
6. 展开/折叠状态重启后保留。
7. 只有真实工作区展开时，列表滚到底才自动加载下一页会话。
8. 会话上限窗口、`shown/candidate` 计数、关注视图不变（已与 Web 一致）。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/platform/localconfig.go` | 新增 `Cwd string` 与 `WSExpanded map[string]bool`（JSON 字段 `cwd` / `wsExpanded`） |
| `desktop/app/state.go` | `LoadBootstrap` 按 Ruling 1 选初始工作区；新增 `CwdAllowed` 纯函数与 `SaveCwd`（写 `Local.Cwd` + `saveLocal`）；`SelectWorkspace` 持久化 |
| `desktop/app/actions.go` | `RemoveWorkspace` 在当前工作区被移除时切换 cwd（下一个工作区 → home → `/`） |
| `desktop/app/conversation.go` | `ApplyOpenThread`：`row.Cwd` 非空时更新当前工作区并持久化（Web `setCwd(thread.cwd)`） |
| `desktop/app/threads.go` | `WorkspaceGroups`：去掉 `FilterThreads`；线程 cwd 按 `updatedAt` 降序 |
| `desktop/app/workspace_tree.go` | 新增 `WorkspaceAncestors(roots, path)`（父链，供 `expandAncestors` 用；`ParentWorkspacePath` 已有） |
| `desktop/ui/sidebar.go` | `hasExpandedWorkspace` 复刻 `wstree.js`；`wsExpanded` 从 `Local.WSExpanded` 初始化并写回；新增 `expandWorkspaceAncestors` |
| `desktop/ui/commands.go` | 打开会话成功后展开该会话 cwd 及祖先并持久化 |
| `desktop/ui/composer.go` | 下拉选工作区后展开该路径（`SelectWorkspace` 已负责持久化 cwd） |
| `desktop/ui/sidebar_extra.go` / `sidebar.go` | `addWorkspaceFrom` / `newThreadIn` 展开路径并写回展开表 |

## 5. 测试计划（TDD：先写失败测试，再实现）

**`desktop/app`（新增，先红）**

1. `TestBootstrapInitialCwd`：无本地值 → 第一个已保存工作区；无工作区 → boot CWD；
   本地合法 → 本地；本地非法 → 回退。
2. `TestWorkspaceGroupsSkipsLocalSearchFilter`：`SearchQuery` 已设、`Threads` 为服务端
   过滤结果（含 current/running 保底行）时，全部原样成组，不再被 `FilterThreads` 砍掉。
3. `TestWorkspaceGroupsCwdPathOrder`：路径顺序 = 已保存顺序 → cwd → 线程 cwd
   （updatedAt 降序）。
4. `TestOpenThreadFollowsThreadCwd`：打开会话后当前工作区变成会话 cwd 并写回
   `Local.Cwd`；随后 `NewThread` 保持该 cwd。
5. `TestRemoveWorkspaceSwitchesCwd`：移除当前工作区 → 下一个已保存 → home → `/`。
6. `TestWorkspaceTreeParityFixture`：真实形状夹具（含 `/Users/edy` 祖先链）下，
   cwd 在已保存工作区时顶层不含 `edy` 的真实节点，与 `wstree.js` 的预期行序列一致。

**`desktop/ui`（新增，先红）**

7. `TestSidebarHasExpandedWorkspaceIgnoresSyntheticOnly`：只展开合成目录、真实子工作区
   全折叠 → 不触发下一页加载。
8. `TestSidebarExpansionPersists`：折叠/展开写入 `Local.WSExpanded`，重建 Model 后恢复。
9. `TestSidebarOpenThreadExpandsCwdAndAncestors`：打开某工作区的会话后该路径与祖先都展开。
10. `TestSidebarInitialTreeRootsFromCwd`：boot CWD 为 `/Users/edy`、已保存工作区在
    `/Users/edy/workspace/...` → 侧栏顶层是 `workspace` 而非 `edy`。

**回归**

- `cd desktop && go vet ./... && go test ./...`（既有无关失败 `TestFILES01`）
- 根：`go vet ./... && go test ./...`、`node --test public/*.test.mjs`
- 真实窗口验收：Chrome Web UI 与 Desktop 连同一 daemon 同尺寸对比截图（Orca computer
  use），确认顶层、展开、计数一致。

## 6. 验收标准

1. 同一 daemon、同一数据：Web 与 Desktop 左侧树的顶层节点、层级、顺序、计数一致（在
   相同展开/滚动加载状态下）。
2. 打开会话后两边都切到会话所在工作区并展开其祖先；重启后 Desktop 展开状态保留。
3. 只有真实工作区展开时才自动翻页。
4. 新增/更新测试全绿；上面列出的命令通过。
5. 构建安装 CLI + DMG 并在真实窗口截图复核（本轮不提交推送，等确认）。

## 7. 不做的事

- 不改 Web UI、不改服务端 API。
- 不精确复刻 V8 ICU 的 `localeCompare('zh')`（「按名称」保持现有近似，Ruling 5）。
- 不改关注视图、会话上限窗口与 `shown/candidate` 计数（已与 Web 一致）。
