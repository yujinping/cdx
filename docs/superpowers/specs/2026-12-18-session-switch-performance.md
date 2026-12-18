# 会话切换性能：先出最近一页，再按需补历史

> 状态：**已批准并实现** · 2026-12-18 · 只改 `public/` 与文档 · 不改后端接口、不改传输协议
> 目标：切到轮次很多的会话时，不再等整段历史下载完才响应；先显示最近一页，更早的轮次按需加载，重连/回前台不再整段重拉并重建 DOM。

## 1. 现状与证据

用户反馈：切换会话时卡顿，会话轮次越多越明显。代码里的实际路径（`public/app.js`）：

1. **首屏要等全部历史**：`resumeThread`（1874）先 `await rpc('thread/resume')`，再 `await fetchThreadHistory(id)`；`state.threadId = id` 和首次绘制在 1898/1907，也就是所有历史页回来后才切换画面。等待期间点击的会话行不会高亮，也没有加载反馈，看起来像点击没生效。
2. **全量串行翻页**：`fetchThreadHistory`（1837）固定 `sortDirection: 'asc'`、`limit: 100`、`itemsView: 'full'`，最多串行 30 页。500 轮会话要串行 5 个 RPC（上限 3000 轮 → 30 个），每页都带完整 item；而界面首屏实际只看最近 40 轮（`HISTORY_PAGE_TURNS = 40`，171）。
3. **一次同步重建 40 轮 DOM**：拿到全部历史后 `rebuildFromThread`（5706）清空 `#messages`，对最近 40 轮逐条 `upsertItem` → `paintItem`。每条完成的 agent 消息都同步跑 `renderMarkdown`，并对所有代码块发起 `highlightRenderedCode`（`filecm.js`，最多 2 万字符/2000 行的块都跑 `CodeMirror.runMode`）。轮次多时这里就是一个长任务。
4. **重连/回前台会再次整段重拉并清空重建**：`syncActiveThread`（1407）凡是 SSE 重连、`visibilitychange`、`online`、`pageshow`、另一标签页 idle 都会调 `thread/read` + `fetchThreadHistory`（仍是全部页）；`mergeFromThread`（5750）发现任何变化就在 5795 `$('#messages').innerHTML = ''`，再重画整个窗口。大都会话每次回前台/断线重连都会重现卡顿。
5. **没有请求序号/取消**：`resumeThread` 没有 seq 或 abort；快速点 A→B 时两个请求并发，先点但慢的 A 后返回会覆盖 B。每次切换末尾还会 `paintWorkspaces()` 整块重建侧栏。

结论：卡顿不是 SSE/REST 的传输方式造成的，而是**切换路径先做全量历史 I/O，再做全量同步渲染**；其中全量历史在首屏根本用不上。改为 WebSocket 不会解决这两个问题。

## 2. 方案

### 2.1 切换只取最近一页（尾页优先）

- 首次加载用 `thread/turns/list { threadId, limit: 40, sortDirection: 'desc', itemsView: 'full' }`，拿到最近 40 轮后**立刻**反转为升序并绘制；`nextCursor` 作为“更早一页”的游标保存。当前 app-server 的协议本身就支持 `sortDirection: desc` 与 `cursor`/`nextCursor`（已用 `codex app-server generate-json-schema` 核对）。
- 初始切换**不再自动翻完所有页**。`fetchThreadHistory` 不再用于切换路径。
- 顶部“加载更早的 40 轮”按钮在 `historyCursor` 非空时出现；点击后只取下一页（同一个 `desc` + `cursor` 请求），去重合并后按现有 `preserveScroll` 方式保持滚动锚点。加载中锁定按钮，避免连点。
- 轮次计数：只统计已加载轮次；还有更早页时显示 `40+ 轮` 形式（`sessionTurnCount` 与分支行/标签同步），不再为了显示真实总数把全量历史拉回来。
- 兼容边界：以当前 app-server 协议为准，不保留“desc 失败就全量 asc 兜底”的静默慢路径；失败按普通加载失败提示并保留上一次画面。

### 2.2 切换立即反馈，旧请求不许覆盖新选择

- `resumeThread` 增加单调序号（`resumeSeq`）和可选的 `AbortController`（`api`/`rpc` 增加可选 signal 参数，现有调用不变）；每个 `await` 之后序号不一致就直接丢弃结果。
- 点击会话行时立刻把目标行标成选中/加载中（`state.switchingTo`），消息区顶部出现细进度条（150ms 后才显示，避免快切换闪一下）；加载完成或失败再清除。
- 切换成功后才提交 `state.threadId` 和整页状态。快速 A→B 最终一定停在 B，A 的慢响应不再改画面或触发 toast。
- 首屏先渲染最近一页后再安排非关键工作：`paintWorkspaces`、`refreshArtifacts`、`scheduleArtifactGitRefresh`、`paintHeader`、`updateStatus` 在首帧之后合并执行；`restoreUsageFromServer` 维持不阻塞。

### 2.3 首屏渲染分片：先贴底显示最新回合

- 最近一页 40 轮不一次性同步画完：从最新一轮往回分批，首帧同步只画能放进约 8ms 预算的尾部回合并直接贴底；剩余已取回的回合在后续空闲帧按每批 ≤8ms 向上补插，补插时保持底部/阅读位置锚点（用 `scrollHeight` 差补偿），用户滚动或输入时立即让出主线程。
- 代码高亮从“每条消息立刻对全部代码块跑”改为可见后延迟执行：只对首屏进入视口的代码块做 `highlightRenderedCode`，其余在空闲时间分批；离开视口的块不抢主线程。
- 已渲染的 Markdown HTML 按“item id + 内容长度/状态”做小型 LRU 缓存（上限 300 项），切回刚看过的会话直接复用，不重复跑 `renderMarkdown`。

### 2.4 重连/回前台只做增量同步

- `syncActiveThread` 先只做 `thread/read` 元数据（标题、状态、用量），不再拉全部历史；确实需要补历史时（SSE 重连/回前台/另一标签页 idle）只取**最新一页**，按 item id 合并：
  - 新页与当前已加载窗口有重叠：只更新变化项、追加新项，保留已加载的更早页与 `historyCursor`；
  - 没有重叠（离开期间新增超过 40 轮）：以最新一页为准并重置游标，避免中间断层；
  - 合并使用逐项更新/追加 DOM，不再 `innerHTML = ''` 重建整段；只有切换会话或显式整段重建（压缩/恢复等）才清空。
- 同一线程同一时刻只允许一个 sync 在飞；重叠触发合并成一次，过期响应按线程 id + 序号丢弃。
- `turn/completed` 已经通过通知里的 `t.items` 更新了当前画面；保留现有行为，不新增整段重拉。

### 2.5 不做

- 不换 WebSocket，不改 `/api/rpc`、`thread/turns/list` 等后端接口或 Go 服务。
- 不引入虚拟列表库、React/Vite 或新的构建步骤。
- 不改视觉语言/样式体系（方案 C 的 `2026-12-18-dsh-visual-language-refresh.md` 仍搁置，不动）。
- 不做历史消息全文搜索等新功能。

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/app.js` | 尾页优先加载与 `historyCursor` 状态；`resumeSeq`/取消；即时选中与加载态；分片渲染；`syncActiveThread` 改为元数据 + 最新页增量合并；延迟非关键刷新；渲染缓存；`sessionTurnCount` 支持 `+` |
| `public/threadpage.js`（新建，纯函数） | `latestPageParams`、`mergeTurnPages`（按 id 去重合并、判断有无重叠）、游标/计数辅助；供 `app.js` 引用与 Node 测试 |
| `public/style.css` | 切换中的选中行、消息区顶部细进度条（延迟出现、不阻塞点击）、加载更早按钮的忙碌态；只在现有变量上做 |
| `public/threadpage.test.mjs`（新建） | 覆盖 desc 尾页参数、升序反转、去重合并、重叠/无重叠判定、游标重置、`40+` 计数 |
| `public/session-tab-turn-count.test.mjs` | 按新计数约定同步断言（有更早页时带 `+`），旧“任意历史轮数”断言不保留矛盾版本 |
| `docs/usage.md` | 第 104 行由“加载完整历史”改为“先加载最近一页，按需向前翻页” |
| 本 spec | 记录现状证据、规则与验收口径 |

后端、`internal/**`、`index.html` 结构、dom 骨架不变。

## 4. 验收标准

1. 切到 1000 轮以上的会话：首屏只等 `thread/resume` + **一次** `thread/turns/list(limit=40, sortDirection=desc, itemsView=full)`，不因更早页数增加等待；最近 40 轮在首帧后可见。
2. 点击会话行 50ms 内该行出现选中/加载态；加载超过 150ms 才出现进度条。连续快速点 A→B，最终画面停在 B，A 的迟到响应不修改标题/消息/toast。
3. 消息区只同步渲染能放进约 8ms 预算的尾部回合，其余在空闲帧补插；补插期间滚动位置不跳，输入框可立即聚焦输入。首屏不再对全部代码块同步跑 `CodeMirror.runMode`。
4. 顶部存在“加载更早的 40 轮”时点击只发一页 `desc + cursor` 请求，追加后滚动锚点不变；没有更早页时按钮不出现；`40+ 轮` 只在还有更早页时显示。
5. SSE 重连、切回前台、网络恢复、另一标签页 idle 后的自动同步：最多一次 `thread/read` + 一次最新页请求；有重叠时只增改变化项、不清空 `#messages`；不重复触发并发同步。
6. 原有能力不回退：流式输出、编辑并重发、子智能体/团队块、产物页与右栏文件变更、步骤条定位、会话切换菜单、断线恢复、移动端抽屉均按现有测试通过。
7. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过；手工用 500+ 轮会话在 Chrome Performance 录一次切换，无 >200ms 的长任务，并记录到本 spec 的验收记录。

## 5. 验收记录（2026-12-18）

- 自动化测试：`node --test public/*.test.mjs` → 429 项通过（新增 `threadpage.test.mjs` 7 项、`session-switch.test.mjs` 8 项、`mdcache.test.mjs` 5 项、`filecm-lazy-highlight.test.mjs` 2 项）。
- Go 校验：`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 已落地：尾页优先（`desc` + `limit=40`）、`historyCursor` 按需加载更早一页、`resumeSeq` + `AbortController` 防旧响应覆盖、切换即时选中与 150ms 延迟进度条、8ms 分片渲染与滚动锚点补偿、`syncActiveThread` 元数据 + 最新页增量合并（不整段清空）、Markdown HTML 300 项 LRU 缓存、代码块按视口逐帧高亮。
- 待人工验证：按验收标准 1–3、7，用 500+ 轮真实会话在 Chrome Performance 录一次切换，确认无 >200ms 长任务。
