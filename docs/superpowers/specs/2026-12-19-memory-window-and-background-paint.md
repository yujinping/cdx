# 性能与体验优化：历史窗口、增量绘制、后台暂停、度量、提醒与搜索

> 状态：**已批准 / 已实现（自动化测试通过，待手工验收）** · 2026-12-19 · 改 `public/`、`internal/web`（新增只读接口 `/api/diag`、`/api/thread-changes`、`/api/thread-search`）与文档
>
> 目标：长会话反复「加载更早」不再让内存和渲染成本无限上涨；后台标签不再为看不见的画面做 Markdown/高亮/DOM 工作；给出可直接复现的内存读数；同时把侧栏重绘、完成提醒、会话内搜索与键盘操作这批性能/体验优化一并交付。

## 1. 现状与证据

1. **同一份历史存了三到四份。**
   - `state.historyTurns` 保留整页原始 `turn.items`（`syncHistoryTurns`，`app.js:5831`），其中含每条消息全文、命令输出等。
   - `state.items` 再存一份规范化条目（`upsertItem`，`app.js:6692`）。
   - `#messages` 里每个条目有完整 DOM（`paintItem`，`app.js:6790`）。
   - `markdownHtmlCache`（`app.js:176`）再留最多 300 份渲染后的 HTML 字符串，且只按条数上限，不按字符数。
2. **已加载窗口无上限。** `loadEarlierTurns`（`app.js:1916`）每点一次在 `historyTurns` 前面加 40 轮，没有淘汰。且它对 `rebuildFromThread(..., { preserveScroll: true })` 做整窗同步重建（`app.js:5929` 起）：第 5 页时是把已有 160 轮 + 新 40 轮全部清空重画，翻得越多越慢。`collectAllSessionChanges`（`app.js:3537`）也每次遍历整个历史。
3. **后台标签仍在做绘制。** SSE 事件（`app.js:1296` 起）在 `document.hidden` 时照常 `applyDelta` → `schedulePaint` → `paintItem`，后者会跑 `markdownHtml`、`highlightRenderedCode`（CodeMirror.runMode）、`scheduleFileLinkify`。现有 `visibilitychange` 监听（`app.js:5303`、`7302`、`10004`）只在回到前台时补同步/刷新活动条，不阻止后台绘制。
4. **没有可量化读数的入口。** 只能靠 DevTools 手挖；服务端（cdx + app-server）的常驻内存也没有任何可查看处。

## 2. 目标行为

- 当前已加载的历史轮次有上限（默认 120 轮 = 3 页）。超过时从**最新一端**淘汰已加载轮次（含 `historyTurns`、`state.items`、`state.order`、DOM、该轮次的 Markdown 缓存项、团队块与产物缓存），保留用户正在看的旧端；底部出现「回到最新」入口，点击后以最新一页重建窗口。
- 「加载更早 40 轮」只绘制新拿到的那一页并前插，不再整窗重建；滚动锚点不变。
- 标签页在后台时，事件仍写入内存状态，但不做 Markdown 渲染、代码高亮、文件链接处理、DOM 写入和滚动调整；回到前台一次性按 8ms 分片补画有变化的条目，再走现有的一次 `thread/read` + 最新页同步。
- 浏览器控制台可调用 `window.cdxDiag()` 得到当前窗口规模与缓存大小；`GET /api/diag` 返回 cdx 与 app-server 子进程的 RSS、PID、线程数（只读，不返回会话内容）。
- 以上都不改变既有消息展示、编辑重发、产物/文件变更、团队块、流式输出、断线恢复和移动端行为（在“已加载窗口”范围内）。

## 3. 方案

### 3.1 窗口上限与淘汰（`public/threadpage.js` 纯函数 + `app.js` 执行）

- 新常量 `HISTORY_WINDOW_TURNS = 120`，与 `HISTORY_PAGE_TURNS = 40` 并列。现有会话多在 30–60 轮结束，正常情况下永不触发；它是长会话的兜底上限，不改变普通会话的行为。
- 纯函数 `trimWindowTurns(turns, { limit, running, activeTurnId })`：按「旧 → 新」顺序，超过 `limit` 时从**尾部（最新）**裁掉；`running === true` 或 `activeTurnId` 所在轮次不裁（返回 `trimmed: []`），宁可在运行期间暂时超限，也不拆掉正在流式写入的轮次。返回 `{ turns, trimmed }`。
- 触发点只有 `loadEarlierTurns` 成功之后；`resumeThread` 的尾页重建、`syncActiveThread` 的合并维持现有行为，不做裁剪（它们本来只拿最新一页）。
- 裁剪执行 `dropTurns(ids)`：
  - `state.historyTurns`、`state.order`、`state.items`（按条目的 `_turnId`）；
  - `#messages` 中对应 `[data-id]` 节点，以及 `team:<turnId>` 团队块；
  - `state.absorbed` 中指向被裁条目的映射；`artifactCache` 中该 `turnId` 的条目和挂起的 `relinkTimers`；
  - `markdownHtmlCache` 中键前缀为该条目 `id + ':'` 的项。为此给 `createLruCache`（`public/mdcache.js`）增加 `deleteWhere(predicate)`，并保持现有 `get/set/has/delete/clear/size/limit` 不变。
- 裁剪后 `state.historyTailTrimmed = true`。切换会话、`resumeThread`、点「回到最新」时清空。
- **「回到最新」**复用现有底部回底按钮位置：`historyTailTrimmed` 时该按钮常显，文案为「回到最新」；点击走 `resumeThread(state.threadId)` 的尾页路径重置窗口、清 `historyTailTrimmed` 并贴底。未裁剪时不出现。
- 自动同步（`syncActiveThread`）在 `historyTailTrimmed` 时只做 `thread/read` 元数据 + `thread/read` 带来的计数变化，**不合并最新页**（否则会把用户正在看的旧窗口整窗换掉）；「回到最新」按钮带一个小圆点表示有更新，下一次回到最新时自然看到。
- 轮次显示：`turnCountText` 的 `+` 条件从 `historyCursor != null` 扩为 `historyCursor != null || historyTailTrimmed`；`sessionTurnCount` 仍取已加载轮数与可见分组的较大者。
- 已知取舍（Ruling，已按 B 定稿）：窗口裁剪只影响浏览器内存里的消息，不影响「本会话文件变更」统计——该统计改为由服务端按整个会话聚合（见 3.6），始终是全量，与加载/裁剪了哪些轮次无关。导出继续走现有 `fullSessionItems`。

### 3.2 去掉 `historyTurns` 里的原始条目副本

- 渲染/合并完成后，`state.historyTurns` 只存轮次元数据 `{ id, status }`（新增纯函数 `slimTurns(turns)`），不再保留 `turn.items`。条目内容只存在 `state.items` 一份（加 DOM）。
- 需要用到条目的地方改从 `state.items` 取：`collectAllSessionChanges`（`app.js:3537`）改为只看 `state.items`；`fullSessionItems` 在服务端取不到时才回退已加载条目（用 `state.order`，本就是现状后半段）。
- `mergeLatestTurns`、`mergeOlderTurns`、`windowedTurns` 只依赖 `id`/`status`，签名不变；`mergeFromThread` 的入参始终是刚取回的原始页，不依赖 `historyTurns` 里的 items。
- 单条命令输出在 `state.items` 里仍是完整 `aggregatedOutput`（复制/导出要用），本次不截断；只消除重复副本。

### 3.3 「加载更早」改为增量前插

- 从 `rebuildFromThread` 里抽出单个轮次的渲染 `mountTurn(turn, prevTurnId, { prepend })`（复用现有 `upsertItem` + 节点定位逻辑，保持 `_turnId/_prevTurnId` 记录）。
- `loadEarlierTurns` 成功后只对 `mergeOlderTurns` 新增的轮次调用 `mountTurn(..., { prepend: true })`，插在消息区第一个子节点之前；用 `scrollHeight` 差值补偿 `scrollTop`，保持当前阅读位置；随后按 3.1 执行裁剪。
- 不再在 `loadEarlierTurns` 里调用 `rebuildFromThread`。`historyRenderToken` 仍用于切换会话时中断前插循环（若新增轮次多，按 8ms 预算分片，同 `RENDER_FRAME_BUDGET_MS`）。

### 3.4 后台标签暂停绘制

- 新增门控函数 `paintSuspended()`：`typeof document !== 'undefined' && document.hidden`。
- `applyDelta`、`upsertItem`、`mergeFromThread`、`absorbTeamItem` 在门控为真时：只更新 `state`，不调用 `schedulePaint`/`paintTeamPaint`/`scheduleActivityLayout`/`scheduleScroll`/`scheduleRailRender`，把条目或轮次 id 记入 `pendingPaint`（`Set`，上限 2000，超过只记一个 `allDirty` 标记）。
- `visibilitychange` 到可见时：先按 8ms 分片处理 `pendingPaint`（条目已被裁剪/不存在则跳过；流式条目走追加文本路径，完成条目走 `markdownHtml` + 可见高亮），清空集合，再走 `app.js:10004` 既有的回前台同步逻辑。隐藏期间仍保持 SSE 连接与状态合并，不丢数据。
- 也跳过隐藏时由定时器触发的 `paintItem` 重绘（`schedulePaint` 计时器到期时二次检查门控，是则转入 `pendingPaint`）。

### 3.5 最小度量

- 浏览器：新增 `public/diag.js`（纯函数 `diagSnapshot(state, cache, doc)`），在 `app.js` 暴露 `window.cdxDiag = () => diagSnapshot(...)`，返回 `{ threadId, turns, items, domItemNodes, documentNodes, markdownCache: { entries, chars }, htmlCacheChars, trimmed }`；只读、不落盘。`createLruCache` 增加 `chars()`（累计值字符串长度）供其使用。
- 服务端：`GET /api/diag`（沿用现有鉴权与 CSP/no-store 头）返回 `{ ok: true, cdxRssBytes, appServer: { pid, rssBytes }, goroutines, uptimeMs, threads }`。RSS 通过读子进程 PID 后执行 `ps -o rss= -p <pid>` 得到（KB × 1024）；取不到时字段为 `null`，不影响其他字段。`threads` 取 `appserver.Client` 已跟踪的 `ThreadState` 数量，不新增会话内容缓存。
- 文档 `docs/usage.md` 增加一小节：「内存与性能观察」写清两个入口的用法和一次手工对比步骤（同一会话依次加载 1/3/5 页后记录 `cdxDiag()` 与 DevTools Memory 快照）。

### 3.6 会话文件变更改为服务端全量聚合

- 新增只读接口 `GET /api/thread-changes?threadId=<id>`：服务端通过现有 `appserver.Client.Call` 调用 `thread/turns/list`（`limit: 100, sortDirection: asc, itemsView: full`，按 `nextCursor` 翻页，上限 30 页，与前端 `fetchAllThreadTurns` 一致；单次请求超时 10s）遍历整个会话，只抽出 `type == "fileChange"` 条目里的 `changes[].path/kind` 与条目 `status`，按路径去重（与 `collectChanges` 相同：后出现的覆盖先出现的，按路径排序），返回 `{ ok: true, changes: [{ path, kind, status }], complete: bool }`。`complete` 在翻到末页时为 `true`，达到页数上限或读取失败时为 `false`（此时仍返回已聚合部分，前端不把它当权威）。
- 聚合结果按 `threadId` 在服务端内存里缓存（只存路径/类型/状态这类小字段，不存消息正文），设置短 TTL（30s）；收到 `turn/completed`/`turn/started` 通知时清除对应线程的缓存——服务端已有接收通知的 `Client.Sink`，在这里顺带按 threadId 失效即可，不新增订阅。
- 前端 `renderSessionChanges` / 变更徽标改为读取该接口的结果（请求在打开右栏「文件变更」或会话切换后触发，和现有 `scheduleChangesRefresh` 同一时机），不再用 `collectAllSessionChanges` 去扫 `historyTurns`/`state.items`。当前会话里尚未落库的流式 `fileChange` 条目（不在服务端 rollout 里）在结果上按路径合并进列表，避免刚改的东西要等落库才显示。
- `collectChanges` 与 `changeKind` 保持原样，前端只换数据来源；`collectAllSessionChanges` 若无其他调用者则删除（`renderSessionChanges`、徽标、产物页若共用则都改读聚合结果）。
- 这样文件变更列表始终覆盖整个会话，与窗口 120 轮上限和裁剪完全解耦；服务端只在被请求时扫一次 rollout/turn 列表，开销与普通一次 `turns/list` 全量翻页相同，不常驻。

### 3.7 侧栏会话列表改为增量更新

- 现状：`paintWorkspaces()`（`app.js:1678`）每次 `box.innerHTML = 全部重建`，被 25+ 处直接调用，其中 `thread/started`、`thread/name/updated`、`thread/status/changed` 等线程级通知会让一次运行中的会话持续触发整棵侧栏重建。
- 新增纯函数模块 `public/wstree.js`：`rowKey(node)` 返回稳定节点键（工作区路径 / 会话 id），`diffRows(prevKeys, nextKeys)` 返回 `{ removed, added, moved, kept }`，供增量绘制与测试使用。
- `paintWorkspaces` 改为：先算新 `wsTree`，与上一次渲染的 `wsTree` 比较；仅对新增/内容变化的节点重建 HTML 并替换对应 DOM 节点，未变化的节点保留原节点（保住展开状态、滚动位置、焦点与 hover）。整个函数包在一个 `schedulePaintWorkspaces()` 里用 `requestAnimationFrame` 合并同帧多次调用；原有直接调用点全部改调 `schedulePaintWorkspaces()`（首屏引导等需要同步结果的路径调用 `paintWorkspacesNow` 并保留原名导出）。
- 行内容签名包含该行可见的所有字段（标题、分支、轮次、状态/关注、用量胶囊、选中态）；签名不变就不碰 DOM。`state.viewMode` 切换或搜索词变化时走整棵重建（一次性，不频繁）。
- 验收：500 个会话、展开 3 个工作区，一个线程状态变化只替换 1 个节点；连续 20 条线程通知合并到 1 帧内完成。

### 3.8 不可见标签页不做全局 UI 绘制

- 与 3.4 同一门控 `paintSuspended()` 覆盖全局 UI：`document.hidden` 时 `upsertThread`/元数据仍写入 `state`，但 `schedulePaintWorkspaces`、`paintHeader`、`updateStatus`、`paintConn` 只标记 `uiDirty = true`，不写 DOM；`visibilitychange` 可见时先 `paintWorkspaces`/`paintHeader`/`updateStatus` 各一次，再走 3.4 的待绘条目与现有同步。
- 不做「选主标签页」：每个标签页仍是完整副本，只是后台不做绘制；活跃标签无感知。

### 3.9 回合完成提醒（标题、favicon、可选桌面通知）

- 触发条件：`turn/completed` 到达且（`document.hidden` 或该 thread 不是当前会话）。用现有 `state.running` 变化之外直接以 `turn/completed` 为准，避免漏掉非当前会话的完成事件。
- 页面标题：有未读完成时前缀 `●` 与数量（如 `●2 cdx`）；用户切到该会话或标签页可见且该会话为当前会话时清除该会话的未读。未读集合只放在内存（`state.doneUnread: Set<threadId>`），刷新页面不保留。
- favicon：有未读时把 `<link rel="icon">` 切到带红点的 `favicon-attention.svg`（新增一个静态 SVG 文件，沿用现有 `favicon.svg` 造型加角标），全部读完切回 `favicon.svg`。文件本身不内联脚本，符合现有 CSP。
- 桌面通知：默认关闭，在「设置/偏好」里加一个开关（存 `localStorage`）；首次打开时请求 `Notification.permission`，被拒绝或浏览器不支持时开关回到关闭并提示。仅在 `document.hidden` 时发一条通知（标题=会话名，正文=最后一轮最终回答前 120 字），点击聚焦并切到该会话；页面内已有 toast 时不重复发。
- 多标签页：每个标签页各自维护未读；同一完成事件被两个标签同时收到时各自提示属可接受（不新增跨标签协调），但通知的 `tag` 用 `threadId` 让浏览器合并同类通知。

### 3.10 会话内搜索（覆盖未加载、已裁剪的历史）

- 新增只读接口 `GET /api/thread-search?threadId=<id>&q=<text>&limit=50`：服务端按 `usage.go` 的 `rolloutPathForThread` 定位会话 rollout 文件，逐行解析，收集 `userMessage`/`agentMessage` 的文本（含 reasoning 不入结果），做大小写不敏感的子串匹配，返回 `{ ok: true, matches: [{ turnId, itemId, role, snippet, ts }], truncated: bool }`，`snippet` 为命中位置前后各 40 字的纯文本（控制字符折叠）；报错返回 `{ ok: false, error }`。不读 app-server、不写盘、不缓存全文，单次请求扫描上限 100MB（超过返回 `truncated` 并停止）。
- rollout 缺失或格式无法识别时返回 `ok: true, matches: [], available: false`，前端提示「该会话暂不支持全文搜索」；不阻塞 UI。
- 前端：在消息区焦点（非输入框）按 `Cmd/Ctrl+F` 打开会话内搜索条（顶部浮层，替换浏览器查找；`Esc` 关闭并恢复焦点），输入防抖 200ms 后请求；结果列表显示角色、轮次、片段，点击后：
  - 目标轮次在当前窗口：直接滚动到该条目并闪一下高亮（`.item.flash`，1.2s 后移除）；
  - 不在窗口：先看当前 `historyCursor` 能否向前翻到（最多 5 页，每页 40 轮，命中即停），到头仍没有（已裁剪或在更早处）则用 `resumeThread` 重置到最新窗口后向前翻，最多 10 页；仍找不到提示「该消息在当前会话的较早位置，请加载更早历史」。
  - 搜索条打开时输入法、Esc、上下选择结果等按键不触发 3.11 的全局快捷键。
- 不做：消息正文内逐字 `<mark>` 高亮、正则/大小写敏感选项、跨会话搜索。

### 3.11 键盘操作

- `Cmd/Ctrl+K`：会话快速切换浮层（输入过滤 `state.threads` 的标题与 cwd，↑/↓ 选择，Enter 打开，Esc 关闭）；在任意焦点下可用，输入框内也可用（先拦截，关闭后恢复原焦点）。
- `Alt+↑` / `Alt+↓`：按侧栏当前可见顺序（`wsTree` 展平后的会话 id 列表）切到上一个/下一个会话；到达边界不循环；侧栏收起或输入框聚焦时不触发。纯函数 `neighborSession(ids, currentId, delta)` 放 `public/shortcuts.js` 并测试。
- `Esc`：关闭搜索条/快捷切换浮层/右栏预览（仅当这些浮层打开时拦截，否则维持现有行为）。
- 现有快捷键与输入行为不变：新增处理只在 `keydown` 中未命中现有处理器、且不处于 `input/textarea/[contenteditable]`（3.10 的搜索条和 3.11 的快捷切换除外）时生效；不覆盖浏览器默认的刷新、地址栏等。
- 文档：`docs/usage.md` 列出这四个快捷键。

### 3.12 错误持久化与重试

- 现在 RPC 失败、`turn/completed` 失败等只弹几秒 toast。新增消息区顶部可关闭的错误条（单条，新的覆盖旧的）：显示失败原因 + 可选「重试」按钮（仅对可重试操作，如读取会话、拉取历史、发送消息失败时出现，点击重放最近一次失败调用；不自动重试）。
- 错误条只在成功后自动消失（对应操作成功）或用户点 ×/Esc；切会话时清空。`toast` 保留给轻量提示（复制成功等），两者不重复显示同一错误。
- 失败回合在消息流里已有状态展示则保持现状，不重复做错误条；仅当 `turn/completed` 状态为 failed 且当前窗口没有对应失败提示时，才把失败原因写入错误条。
- 未读/错误不写 localStorage（刷新即清），不做错误上报。

## 4. 非目标

- 不引入虚拟列表库、React/Vite、WebSocket 或新的构建步骤；不引入服务端会话内容缓存。
- 不改变 `thread/turns/list` 协议参数、`HEALTH`/`PING` 通知与 SSE 通道。
- 不截断 `state.items` 中的命令输出或消息文本；不改变导出内容。
- 不做跨会话的已加载历史缓存（切换会话仍重建窗口）。
- 不把会话文件变更持久化到 cdx 自己的存储里；每次请求从 app-server 的会话数据聚合，TTL 只是短缓存。
- 不做消息正文内搜索关键字逐字高亮；不做正则搜索、跨会话搜索；不做桌面通知的系统级历史。
- 不做侧栏虚拟滚动（增量更新 + 现有渲染即可）；不做跨标签选主。
- 不把 WebView/Wails、xterm、Monaco 纳入本次范围。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/threadpage.js` | 新增 `HISTORY_WINDOW_TURNS`、`trimWindowTurns`、`slimTurns` |
| `public/threadpage.test.mjs` | 覆盖裁剪（从最新端、保留旧端、运行中不裁）、`slimTurns`、`+` 计数与裁剪标记 |
| `public/mdcache.js` / `public/mdcache.test.mjs` | `deleteWhere`、`chars()` |
| `public/diag.js`（新建）/ `public/diag.test.mjs`（新建） | 诊断快照纯函数与测试 |
| `public/app.js` | `historyTailTrimmed` 与 `dropTurns`；`loadEarlierTurns` 增量前插；`historyTurns` 瘦身；后台绘画门控与 `pendingPaint`；`window.cdxDiag`；「回到最新」入口与按钮状态；会话文件变更改读 `/api/thread-changes` 并合并未落库条目 |
| `public/style.css` | 「回到最新」按钮态与更新圆点（只用现有变量） |
| 静态断言测试（新增 `public/history-window-render.test.mjs`） | 断言 `loadEarlierTurns` 不再调用 `rebuildFromThread`、后台门控接入 `schedulePaint`/`applyDelta`、`markdownHtmlCache` 使用 `deleteWhere` |
| `internal/web/diag.go`（新建）/ `internal/web/diag_test.go`（新建） | `/api/diag` 只读接口与测试（假 `ps` 输出、pid 缺失、鉴权） |
| `internal/web/threadchanges.go`（新建）/ `internal/web/threadchanges_test.go`（新建） | `/api/thread-changes`：翻页聚合 `fileChange`、按路径去重、TTL 缓存与通知失效、`complete` 标记；测试用假 `Client.Call` 数据 |
| `internal/web/server.go` | 注册 `/api/diag`、`/api/thread-changes` 路由；`Client.Sink` 里按 threadId 失效变更缓存；`appserver.Client` 增加只读 `PID()` 与 `TrackedThreads()` |
| `internal/appserver/client.go` | 只读 `PID()`、`TrackedThreads()`（无新状态） |
| `public/wstree.js`（新建）/ `public/wstree.test.mjs`（新建） | `rowKey`、`diffRows`、`treeFlatten`（侧栏增量绘制与 `Alt+↑/↓` 的会话顺序） |
| `public/shortcuts.js`（新建）/ `public/shortcuts.test.mjs`（新建） | `neighborSession(ids, currentId, delta)` |
| `public/favicon-attention.svg`（新建） | 带红点角标的 favicon，未读完成时切换 |
| `internal/web/threadsearch.go`（新建）/ `internal/web/threadsearch_test.go`（新建） | `/api/thread-search`：rollout 解析、大小写不敏感匹配、`snippet`、`truncated`/`available` 边界；测试用临时 rollout 文件 |
| `public/app.js`（同上一行，追加） | `schedulePaintWorkspaces` 增量绘制与 25+ 调用点切换；全局 UI 的 `uiDirty` 门控；完成提醒（标题/favicon/Notification）；会话内搜索条与跳转；快捷切换与会话快捷键；错误条 |
| `public/style.css`（追加） | 搜索条、结果列表、快捷切换浮层、错误条、`.item.flash`、未读标题样式 |
| `docs/usage.md`（追加） | 快捷键表、会话内搜索、桌面通知开关、错误条 |
| `docs/usage.md` | 内存与性能观察小节；「加载更早」说明更新 |
| 本 spec | 验收记录 |

`AGENTS.md` 等全局独占文件不改。是否把本 spec 记入 `CHANGELOG.md`/`RELEASE_NOTES.md` 由发布流程决定，本次不改。

## 6. 测试与验收标准

1. `node --test public/*.test.mjs`：新增用例证明——超过 120 轮从最新端裁且保留旧端；运行中不裁；裁剪后 `pendingPaint`/缓存/团队块无残留引用；`slimTurns` 后 `mergeLatestTurns`/`mergeOlderTurns` 仍按 id 工作；隐藏时不排绘制、可见时 8ms 分片补画。
2. `go test ./...`：`/api/diag` 在假 `ps` 输出下返回正确字节数；取不到 app-server PID 时字段为 `null` 且 200；未鉴权请求被现有中间件拒绝。`/api/thread-changes` 用假分页数据验证：多页合并、路径去重后者覆盖前者、非 fileChange 条目被忽略、达到页数上限时 `complete=false`、`turn/completed` 后缓存失效重新拉取。
2b. 前端测试：裁剪 120 轮后「文件变更」仍显示被裁轮次里的路径（数据来自 `/api/thread-changes`），且未落库的流式 `fileChange` 仍能合并进列表。
3. 手工（500+ 轮会话）：连续点「加载更早」到第 5 页，已加载轮次稳定在 120，`cdxDiag().turns` 不随点击继续上升；每次前插期间长任务 < 100ms；滚动锚点不跳。
4. 手工：切到后台 60 秒再回前台，期间 `cdxDiag()` 的 `domItemNodes` 不变、`pendingPaint` 最终清空，回前台 1 帧内同步完成并显示最新状态。
5. 手工：打开两个会话各 5 页，记录 `cdxDiag()` 与 `/api/diag` 的 RSS 前后对比并写入本 spec「验收记录」；对比 VS Code/Chrome 任务管理器观察到的渲染进程内存。
6. 侧栏增量：`wstree.test.mjs` 证明内容不变的节点键保留、只替换变化行、顺序移动正确；静态断言 `paintWorkspaces` 不再直接写 `box.innerHTML = 整棵`（整棵重建仅限视图切换/搜索词变化路径）。
7. 提醒：隐藏标签页收到 `turn/completed` 后标题带 `●` 与数量、`<link rel=icon>` 切到带角标 SVG；切到该会话后清除；桌面通知在开关关闭或权限未授予时不发送；两个标签同时收到同一完成事件不抛错。
8. 搜索：`threadsearch_test.go` 覆盖中英文大小写不敏感匹配、snippet 截断、rollout 缺失返回 `available:false`、超大文件 `truncated:true`；前端静态断言 `Cmd/Ctrl+F` 仅在非输入框聚焦时打开搜索条。
9. 快捷键：`shortcuts.test.mjs` 覆盖边界不循环、当前会话不在列表时的行为；手工确认输入框内按 `Alt+↑/↓` 不切会话、`Cmd/Ctrl+K` 在输入框内可用。
10. 错误条：静态断言 RPC 失败路径调用统一错误上报入口、成功/切会话后清空；手工模拟连接中断后出现错误条并可重试。
11. 既有能力不回退：`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx`，原有测试全过；手工抽查流式输出、编辑重发、团队块、产物/文件变更、断线恢复、移动端抽屉、导出。

## 7. 风险与回退

- 裁剪只影响浏览器里的消息窗口：文件变更统计已改为服务端全量接口（3.6），导出仍走全量；验收用 500 轮会话核对裁剪前后文件变更列表一致，并在 `docs/usage.md` 写明。
- `historyTailTrimmed` 时自动同步不合并最新页：回到最前/最新通过按钮完成，避免阅读位置被重置。
- 后台门控漏画风险：所有状态写入仍在，`pendingPaint` 为空时可见后仍会走一次同步；若发现漏项，回退门控只需让 `paintSuspended()` 恒为 `false`。
- 每个改动点独立：3.1/3.3 属同一渲染路径一起交付；3.4 与 3.5 可单独回退，互不依赖；3.7/3.8 只影响绘制时机，回退到 `paintWorkspaces` 整棵重建即可；3.9/3.11/3.12 独立可摘。
- 3.10 依赖 Codex 的 rollout 文件布局：布局变化或文件不存在时降级为「暂不支持」，不影响其它功能；不把解析失败与「没有命中」混淆。
- 3.11 快捷键可能与浏览器/输入法冲突：仅在非输入焦点生效（`Cmd/Ctrl+K` 除外），不拦截系统保留组合；如需改键后续再开设置。
- 本批体量较大，按 3.1–3.5、3.6、3.7–3.8、3.9–3.12 四个可独立验收的切片依次交付，每片都要测试全绿后再进下一片。

## 8. 验收记录（2026-12-19）

- `node --test public/*.test.mjs`：464 通过 / 0 失败。
- `go vet ./...`：通过。
- `go test ./...`：通过（`internal/web` 全量 17.6s，含 `threadchanges`、`threadsearch`、`diag`）。
- `go build -o cdx ./cmd/cdx`：通过。
- 已按用户 Ruling 采用 B：新增只读聚合接口 `/api/thread-changes`，文件变更始终按整个会话全量聚合，与浏览器 120 轮窗口无关。
- 尚未执行的手工验收：500+ 轮会话连续加载更早的稳定性与长任务、后台 60 秒 `domItemNodes` 观察、两个会话 5 页的 `cdxDiag()`/`/api/diag` RSS 对比、桌面通知点击、真实断网重试、500 会话侧栏增量帧、移动端抽屉与既有流式/团队块/产物导出抽查。需在本地重启后手工确认。
