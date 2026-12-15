# 会话标签显示轮次数字 + 右栏变更徽标刷新时机

## 1. 现状与原因

- 顶栏标签「产物」会在文字后显示数量（`agent-tab-count`），「会话」标签只有文字、运行状态点与子智能体下拉箭头，不显示轮次。
- 分支栏已有「x 轮」统计（`updateTurnCount()`，取 `max(state.historyTurns.length, turnGroups().length)`），但只渲染到 `#stat-turns`，没有进入顶栏标签。
- 右栏「变更」标签的数量徽标（`#fp-change-count`）只在 `refreshChanges()` 完成后由 `setChangeBadge()` 更新。SSE 触发的刷新受 `scheduleChangesRefresh` 的 `fp.open` 守卫限制，右栏关闭期间不会刷新；重新打开右栏时，`openFilePanel()` 只激活当前标签，如果当前是「文件」/预览/改动标签，就不会请求 `/api/git/status`，徽标保持旧数字。
- 点击切换到「变更」标签本身会调用 `refreshChanges()`；但若打开右栏时没有激活「变更」标签，徽标要到用户主动点过去才更新。

## 2. 需求

1. 「会话」标签像「产物」标签一样在文字后显示轮次数字（同一 `.agent-tab-count` 样式），0 轮时不显示。
2. 轮次数字与分支栏「x 轮」口径一致，并随新消息、历史加载、切换/新建会话实时更新。
3. 打开右栏时（无论当前激活哪个标签），只要右栏存在「变更」或改动标签，就重新拉取一次 Git 状态以更新「变更」数字徽标。
4. 切换到「变更」标签时继续刷新变更数据与数字；点击已激活的「变更」标签也刷新。
5. 不改变 SSE 实时刷新、右栏关闭时不轮询、文件树 10 秒缓存等现有行为。

## 3. 方案

### 3.1 会话标签轮次数字

- 抽出 `sessionTurnCount()`：`Math.max((state.historyTurns || []).length, turnGroups().length)`，`updateTurnCount()` 与 `paintAgentTabs()` 共用，保证与分支栏「x 轮」始终同口径。
- `paintAgentTabs()` 的会话标签在「会话」文字后插入 `<span class="agent-tab-count"${n ? '' : ' hidden'}>${n}</span>`，位于状态点与下拉箭头之前；沿用产物标签的 `.agent-tab-count`，不新增样式。
- `updateTurnCount()` 除了更新 `#stat-turns`，同时原位同步 `#agent-tabs [data-act="tab-main"] .agent-tab-count` 的 `textContent` 与 `hidden`，这样新用户消息到达时不必重绘整条标签栏，也不会打断焦点。
- 已有调用时机（`showEmpty`、`rebuildFromThread`、`mergeFromThread`、`upsertItem` 新增 userMessage）无需再补充。

### 3.2 变更数字徽标刷新

- `openFilePanel()` 在 `activateFpTab()` 之后：若当前激活标签不是 `changes`，且右栏存在 `changes` 或 `diff` 标签，则触发一次 `refreshChanges().catch(() => {})`；若当前激活的就是 `changes`，`activateFpTab()` 已经在刷新，不重复请求。
- `activateFpTab()` 的 `changes` 分支继续调用 `refreshChanges()`（点击已激活标签也会走到这里），保证切换/重复点击「变更」标签都刷新数字。
- `setChangeBadge()` 继续作为徽标唯一写入口：更新 `gitCount`、`#fp-change-count` 文本与 `hidden`。
- 不改 `scheduleChangesRefresh` 的 `fp.open` 守卫与 400ms 防抖。

## 4. 文件级改动

- `public/app.js`：新增 `sessionTurnCount()`；`paintAgentTabs()` 输出会话轮次数字；`updateTurnCount()` 同步标签数字；`openFilePanel()` 在非 `changes` 激活标签时补一次 `refreshChanges()`。
- `public/session-tab-turn-count.test.mjs`（新增）：覆盖会话标签数量节点、0 轮隐藏、与分支栏同口径、`updateTurnCount` 原位同步。
- `public/changes-badge-refresh.test.mjs`（新增）：覆盖打开右栏触发刷新、激活「变更」时不重复请求、「变更」分支继续刷新、徽标写入口。
- 本 spec。

## 5. 验收标准

1. 顶栏「会话」标签显示当前会话轮次数（如「会话 12」），与分支栏「x 轮」一致；新消息到达后立即增加。
2. 无轮次的新会话「会话」标签不显示数字；切换会话 / 新建会话后数字立即正确。
3. 右栏关闭期间工作区产生变更后，重新打开右栏，即使当前激活的是「文件」标签，「变更」标签数字也自动更新为最新值。
4. 点击「变更」标签（含已激活时再次点击）会刷新变更列表与数字。
5. 打开右栏且当前激活「变更」时只发起一次 `/api/git/status` 请求。
6. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 6. Ruling

- 轮次口径沿用分支栏 `Math.max(historyTurns.length, turnGroups().length)`，不另起统计；这样两处数字永远一致（含历史分页时按完整历史轮数计）。
- 打开右栏的变更刷新只拉 `/api/git/status` 更新徽标与数据，不强制切换当前标签、不打断「文件」页缓存逻辑。
