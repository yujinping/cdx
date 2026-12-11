# 规格：会话区「过程」折叠，只完整展示结论

> 状态：**已批准并实现** · 2026-12-11 · 只改前端（`public/`）+ README
> 范围：`#messages` 里思考、命令、文件改动、工具调用等过程条目的分组与默认收起

**一句话：** 把每轮里连续的「过程」条目（思考 / 命令 / 文件改动 / 工具 / 联网 / 团队 / 进展汇报）收进一行摘要，默认收起、点击展开；用户消息、最终答复、错误与上下文提示始终完整显示。

---

## 0. 现状与问题

现在每个条目都是独立卡片，虽然单条大多可折叠，但**每条仍占一行**：

- 思考：`✦ 思考完成 · 1234 字` 一行一条（`paintReasoning`，`app.js:5867`）。
- 命令：`运行中/完成` + 意图 + 命令预览 + 统计一行（`paintItem`，`app.js:5673`），完成后收起输出，但头部还在。
- 文件改动：一张卡 + 每个文件一行 `<details>`，≤2 个文件默认展开（`app.js:5716`）。
- 工具调用：`mcpToolCall` / `dynamicToolCall` **整段 JSON 默认全展开**（`app.js:5738`）。
- 联网搜索：查询 + 最多 8 条结果默认全展开（`app.js:5746`）。
- 团队：整块可折叠，默认展开（`paintTeam`，`app.js:5029`）。
- 过程性回复（`phase === 'commentary'`）以弱化样式整段显示（`app.js:5631`）。
- 计划 `plan` 整段列表显示（`app.js:5729`）。

一次「跑测试并修复」可能插入 20–40 个条目，最终答复被推到很下面；用户要先滚过几十行才能看到结论。

已有的可复用机制：

- `state.order` + `state.items` 是稳定的展示顺序（`app.js:5495` 附近的 `upsertItem`）。
- `openState` / `isOpen(id, dflt)` 管理展开状态（`app.js:6294`），只在当前页面会话内有效。
- `rebuildFromThread` / `mergeFromThread` 会重建并按 `state.order` 重排 DOM（`app.js:4736`、`app.js:4810`）。
- 右侧「轮次条」按 `userMessage` 节点定位（`turnGroups`，`app.js:6400`），不依赖过程条目高度。

---

## 1. 目标 / 非目标

**目标**

1. 每轮里**连续的过程条目**合并成一个「过程」组，只在会话流里占一行摘要；默认收起。
2. 摘要实时反映内容与状态：`过程 · 思考 2 · 命令 9 · 文件 4 · 用时 52s`；运行中显示当前步骤，失败显示红色计数。
3. 点击摘要展开/收起整组；组内各条目保留现有的单条折叠行为。
4. **始终完整展示**：用户消息、非 commentary 的 `agentMessage`（最终答复）、`systemError`、`systemNote`、`contextCompaction` 一行提示。
5. 工具调用与联网搜索在组内默认只显示一行（名称 + 状态 + 结果摘要），点击再展开原始 JSON / 结果列表。
6. 设置「常规」新增「会话区收起过程」（默认开启）。关闭后恢复当前逐条展示，作为逃生口。
7. 性能与滚动不回退：流式输出期间不因分组反复重排；展开/收起不打断阅读位置；轮次条、导出、产物链不受影响。
8. 长程任务不能让界面看起来卡住：运行中持续有动态反馈（活动条跟随当前步骤、每秒计时、长时间无输出提示），回合结束后才收起。

**非目标**

- 不改后端协议、不调用模型生成摘要、不改 `thread/read` / SSE 数据。
- 不删除任何过程条目的 DOM（保留给单条展开、复制、导出）；只是视觉收起。
- 不改用户消息、最终答复、审批区的样式与行为。
- 不做按类型筛选（如「只看命令」）、不做时间线搜索。
- 展开状态不跨刷新持久化（与现有 `openState` 一致）；设置开关本身持久化。
- 不改 Markdown 导出内容（仍导出完整过程）。

---

## 2. 分类

新增纯函数模块 `public/activity.js`，只依赖 item 形状，不碰 DOM，便于单测。

### 2.1 `itemRole(it) → 'focus' | 'process' | 'skip'`

| 类型 | 角色 | 说明 |
| --- | --- | --- |
| `userMessage` | focus | 用户消息，始终显示 |
| `agentMessage`，`phase !== 'commentary'` | focus | 最终答复，始终显示 |
| `agentMessage`，`phase === 'commentary'` | process | 过程性汇报，收进组 |
| `systemError` | focus | 错误必须可见 |
| `systemNote` | focus | 单行提示，不占地方 |
| `contextCompaction` | focus | 单行「上下文已压缩」 |
| `reasoning` | process | 无文本时 `skip`（现有 `paintReasoning` 会 `hidden`） |
| `commandExecution` | process | |
| `fileChange` / `imageGeneration` | process | |
| `plan` | process | |
| `mcpToolCall` / `dynamicToolCall` | process | |
| `webSearch` | process | |
| `imageView` / `ImageView` | process | AI 查看图片 |
| `team`（子智能体块） | process | 整块收进组，组内仍可展开 |
| 未知类型 | process | 保持可见但不单列在结论层 |

`skip` 用于无内容的 reasoning、空 plan：不计数、不建组。

### 2.2 `activityGroups(order, items) → [{ key, itemIds }]`

按 `state.order` 扫描：

- 连续 `process` 条目归为一组，`focus` 条目切断当前组；
- `skip` 条目忽略；
- `key = 'act:' + 组内第一个 item id`（稳定，流式追加不改变 key）；
- 只有 ≥1 个可见过程条目才产生组。

### 2.3 `activitySummary(items) → { counts, running, failed, durationMs, label }`

- `counts`：`reasoning` / `commentary` / `command` / `file`（`fileChange` 的文件数，`imageGeneration` 记 1）/ `tool` / `search` / `team` / `plan` / `other`。
- `running`：任一条目 `status === 'inProgress'` 或 `_streaming`。
- `failed`：命令 `failed/declined`、文件改动 `failed`、工具失败的数量。
- `durationMs`：优先累加各条目的 `durationMs` / `startedAtMs..completedAtMs`；没有时取组内最早开始到最晚结束的跨度。
- `label`：`过程 · 思考 2 · 命令 9 · 文件 4 · 工具 1 · 用时 52s`，只列非零项；不足 1s 不显示用时。
- `latestStep(items)`：最后一条过程条目的人话摘要（复用 `commandIntent` 的思路）：`运行测试` / `读取 foo.js` / `写入 3 个文件` / `等待子智能体` / `联网搜索：…`；用于收起且运行中的实时行。
- `activeItem(items)`：最后一条 `_streaming` 或 `status === 'inProgress'` 的过程条目；没有返回 `null`。
- `elapsedMs(items, now, turnStartedAt)`：组内最早 `startedAtMs`（缺失用 `turnStartedAt`，再缺失用 `now`）到 `now`；运行中供每秒计时，结束后用最终跨度。
- `activityLiveText({ running, active, elapsedMs, hasOutput })`：生成 `运行中：运行测试 · 1:32` / `已运行 1:32 · 暂无输出` / `思考中… · 1:32`，纯函数便于单测。

### 2.4 单测（`public/activity.test.mjs`，先红后绿）

1. 用户消息与最终答复是 focus，commentary 是 process；
2. 命令/文件/思考/工具/团队/计划都是 process；
3. 连续过程合成一组，用户消息或最终答复切组；
4. 空 reasoning、空 plan 被 skip，不计数不建组；
5. 两个组 key 等于各自首条 id，流式追加不换 key；
6. 摘要计数与 `fileChange` 多文件计数正确；
7. `running` / `failed` 判定；
8. `durationMs` 累加与跨度兜底；
9. `label` 只列非零项、用时格式；
10. `latestStep` 对各类型的文案。
11. `activeItem` 取最后一条运行中条目，没有则 `null`；
12. `elapsedMs` 随 `now` 增长，缺 `startedAtMs` 时退回 `turnStartedAt`；
13. `activityLiveText`：运行中 / 无输出超 10s / 思考中三种文案。

---

## 3. 渲染方案（不重构现有条目）

### 3.1 分组头节点

`layoutActivity()`（`app.js` 新增）在**结构变化**后运行：

- 输入：`#messages` 的直接子节点里带 `data-id` 的 `.item`；
- 用 `activityGroups(state.order, state.items)` 计算分组；
- 先移除旧的 `.item.activity` 头节点（只删头，不删条目）；
- 对每组在首条过程节点前 `insertBefore` 一个头节点：

```html
<div class="item activity" data-act-group="act:<firstId>">
  <button type="button" class="activity-head" data-act="activity-toggle"
          data-key="act:<firstId>" aria-expanded="false">
    <span class="activity-caret" aria-hidden="true">›</span>
    <span class="activity-dot" data-live="0" aria-hidden="true"></span>
    <span class="activity-label">过程 · 思考 2 · 命令 9 · 用时 52s</span>
    <span class="activity-time" hidden>1:32</span>
    <span class="activity-live">运行中：运行测试</span>
    <span class="activity-fail" hidden>失败 1</span>
    <span class="spacer"></span>
    <span class="activity-act">展开</span>
  </button>
</div>
```

- 收起：组内所有过程节点 `hidden = true`；
- 展开：恢复（保留节点自身原有的 `hidden`，例如空 reasoning 仍隐藏——用 `data-act-hidden="1"` 记录布局前的状态）；
- 头节点本身始终显示。

### 3.2 展开状态

- 新增会话内 `activityMode` Map：`act:<firstId> → 'auto' | 'expanded' | 'collapsed'`，默认 `auto`；
- `auto`：运行中按 3.3 跟随活动条，回合结束后整组收起；
- 点组头：`auto/collapsed → expanded`，`expanded → collapsed`；手动选择后不再自动跟随；
- 组内条目自己的 `openState`（命令、思考、文件 diff、团队）保持不变；
- 每次重建/合并保留 Map（key 基于 item id）；刷新页面恢复默认。

### 3.3 运行中：活动条跟随

长命令、长时间思考如果只留一行静态摘要，会让人误以为卡住。运行中的组采用「活动条」：

1. **有正在运行的条目**（`status === 'inProgress'` 或 `_streaming`）：
   - 只显示这一条，组内其他过程条目隐藏；
   - 命令卡沿用现有的自动展开输出，输出持续追加并贴底；
   - 每出现下一条运行中条目，活动条自动切过去；上一条缩回摘要并计数。
2. **回合在跑但没有运行中条目**（模型思考 / 等待）：
   - 组内全部隐藏；
   - 组头显示 `思考中… · 已用 1:32`；有 reasoning 时附最后一行预览。
3. **头部持续动**：
   - 每秒更新计时（`1:32`），从当前条目 `startedAtMs` 起算，缺失用 `state.turnStartedAt`；
   - 脉冲圆点；`prefers-reduced-motion` 时停脉冲但计时保留；
   - 命令运行超过 10 秒仍无输出：显示 `已运行 1:32 · 暂无输出`。
4. **回合结束**：活动条消失，整组收起为一行摘要；最终答复完整显示。
5. **手动覆盖**：用户展开后不再自动切换；用户收起后只保留组头，但计时、脉冲、最新步骤继续更新，不会无反馈。
6. 计时器只在页面可见时走；`visibilitychange` 回到前台立即按真实时间补算，不倒退、不跳变。

### 3.4 触发时机与性能

只在以下时机调用 `scheduleActivityLayout()`（`requestAnimationFrame` 合并）：

1. `upsertItem` 新增条目之后（已有节点更新不触发）；
2. `rebuildFromThread` / `mergeFromThread` 重排完成后；
3. 切换「收起过程」设置；
4. 点击组头；
5. reasoning/plan 从空变为有内容的第一帧（`applyDelta` 检测 `wasEmpty && !isEmpty`）；
6. 过程条目状态由 `inProgress` 变为完成/失败（活动条切换）；
7. 回合开始/结束（`state.running` 变化）。

`layoutActivity()` 先算签名 `组数|每组 key|每组计数|running|failed|每节点 hidden`，与上次相同直接返回。流式文本增量本身不触发布局；因此不会每秒重建分组。布局只改头节点 `innerHTML` 和过程节点的 `hidden` 属性，不动条目内部 DOM。

### 3.5 滚动与轮次条

- 头节点插在首条过程节点之前，收起/展开只影响头节点**下方**内容，点击位置不跳；
- 活动条从命令 A 切到 B 时高度会变：`state.nearBottom` 时贴底，否则保持当前阅读位置；
- 分组前后调用 `invalidateRailPositions()`，轮次条在下一次 `scheduleRailRender` 用新高度重算；
- 现有 `.item` 的 `content-visibility` 不变，隐藏节点仍保留在 DOM 中，导出/复制/产物链不受影响。

### 3.6 工具与搜索卡片折叠

当「收起过程」开启时：

- `mcpToolCall` / `dynamicToolCall`：头部改为按钮，收起时只显示 `状态 + 服务器·工具名 + 结果摘要（N 字节 / 首行）`；展开才渲染 JSON（沿用 `isOpen('tool:'+id, false)`）；
- `webSearch`：收起显示 `联网搜索：<query> · N 条结果`；展开才渲染命中列表（`isOpen('search:'+id, false)`）；
- 关闭「收起过程」时，这两类恢复当前默认展开的样子。

---

## 4. 设置

`public/index.html`「常规」面板新增：

```html
<label class="settings-row">
  <input id="settings-activity" type="checkbox" />
  <span class="settings-label">会话区收起过程</span>
  <span class="settings-desc">默认开启：思考、命令、文件改动、工具调用合并成一行「过程」，只完整显示你的消息与最终答复；关闭后逐条展开</span>
</label>
```

- 持久化 key：`codex-web:collapse-activity`，默认 `true`；
- `syncSettingsUi()` 回填，`change` 时 `LS.set` + 重排 `#messages`（无需重拉历史）；
- 关闭时：不插入组头、过程节点全部显示、工具/搜索卡片恢复展开；
- 多标签页通过现有 `storage` 事件同步（若现有监听只处理部分 key，则补上本 key）。

---

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/activity.js`（新） | `itemRole` / `activityGroups` / `activitySummary` / `latestStep` 纯函数 |
| `public/activity.test.mjs`（新） | 第 2.4 节 10 例 |
| `public/app.js` | `layoutActivity` / `scheduleActivityLayout`、组头点击、`upsertItem` 与重建/合并后调度、工具与搜索卡片折叠、设置回填与监听、`storage` 同步 |
| `public/index.html` | 设置项 `#settings-activity` |
| `public/style.css` | `.item.activity` / `.activity-head` / 脉冲点 / 失败计数 / 窄屏省略 |
| `README.md` | 「会话」或「设置」一节补过程折叠说明 |

---

## 6. 验收标准

1. 先写 `public/activity.test.mjs`（实现前跑红），`node --test public/*.test.mjs` 全绿。
2. 一轮里 10 条命令 + 3 段思考 + 2 次文件改动：会话流只多一行「过程 · …」，最终答复紧接其后完整显示。
3. 点「过程」展开：组内条目按原顺序出现，命令/思考/文件/团队各自的单条折叠仍可用；再点收起。
4. 运行中：活动条只显示当前步骤；命令输出持续滚动，组头脉冲点与每秒计时更新；新命令到达时计数更新，页面不整段重建、不闪烁。
   - 单条命令运行 2 分钟且无输出：计时持续走动，10 秒后显示「暂无输出」，不会像卡死。
   - 运行中手动收起：组头仍有计时与最新步骤；再展开恢复整组，不串组。
   - 切到后台再回来：计时按真实时间补算，不倒退、不跳变。
5. 有失败命令时组头显示红色「失败 N」；错误消息 `systemError` 仍直接显示。
6. 工具调用与搜索默认一行；展开后能看到完整 JSON / 结果。
7. 设置关闭「会话区收起过程」后：无组头，条目与工具卡片恢复当前展示；再开启立即恢复分组，位置不跳。
8. 历史会话重建、切换标签页回来、发送新消息后，分组正确且展开状态不串组。
9. 240px 侧栏 + 390px 视口：组头单行省略，不横向溢出；手机滚动不因收起/展开跳动。
10. `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过（后端未改）。

---

## 7. 我自己定的点（不认同可推翻）

1. **commentary 回复算过程**：它们是进度汇报，不是结论；收进组后最终答复更突出。若希望进度也常显，可把 `agentMessage` 全部设为 focus。
2. **运行中用「活动条」而不是整组收起**：只显示当前正在跑的那一条（命令输出照常滚动），已完成条目全部缩回摘要；模型思考阶段显示「思考中 + 计时」。这样既有持续反馈，又不会让几十条历史过程铺满屏幕。回合结束后整组收起。
3. **systemNote / contextCompaction 保持可见**：它们只有一行，且涉及上下文状态，藏起来反而让人困惑。
4. **失败不自动展开组**：只在组头标红；避免一次失败又把整组撑开。错误本身 `systemError` 始终显示。
5. **开关默认开启，关闭即恢复现状**：不引入第三种「半展开」模式。

---

## 8. 验收记录（2026-12-11）

- `public/activity.test.mjs` 13 例先红后绿；`node --check public/app.js`、`node --check public/activity.js` 通过。
- `node --test public/*.test.mjs`：126/126 通过。
- `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过；已安装 `/usr/local/bin/cdx`，`cdx --version` → `cdx 0.15.4 (codex web)`。
- 实现落点：`public/activity.js`（分类 / 分组 / 摘要 / 计时 / 活动条文案）；`public/app.js` 的 `layoutActivity` / `paintActivityLive` / `activityMode`，以及 `data-act-off` 折叠标记（避免 `paintItem` 重写 class 时丢失）；`public/style.css` 与设置项 `#settings-activity`（`codex-web:collapse-activity`）。
- 浏览器侧验收留待人工：多命令长任务的活动条跟随、1s 计时、10s 无输出提示、展开/收起滚动位置、240px + 390px 视口、设置开关即时生效。
