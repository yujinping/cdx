# 规格：子智能体（团队）与思考过程在 cdx 界面中的解析与呈现

> 状态：已实现（v0.9.7）· 2026-12-09 · 目标版本 cdx（codex-cli 0.174–0.175，app-server v2）

**一句话：** 把 `collabAgentToolCall`、`subAgentActivity`、`reasoning/thinking` 这三类当前会掉进「原始 JSON 卡片」或「一坨折叠文字」的 item，收敛成**一个团队块 + 协作卡片 + 成员状态行 + 分段思考块**四件套，主时间线不被 N 个子智能体刷屏。

---

## 1. 背景与现状（有据可查）

### 1.1 协议事实

本机 `codex-cli 0.175.0` 的 app-server v2 `ThreadItem` 联合类型（与上游 `schema/typescript/v2/ThreadItem.ts` 一致）已经包含：

```
collabAgentToolCall | subAgentActivity | reasoning | plan | webSearch | imageView
| sleep | imageGeneration | enteredReviewMode | exitedReviewMode | contextCompaction
| mcpToolCall | dynamicToolCall | fileChange | commandExecution | agentMessage | userMessage
| functionCallOutput | hookPrompt
```

原始记录（rollout JSONL）用的是核心枚举的 PascalCase 形态，字段为 snake_case：

```json
{"type":"CollabAgentToolCall","id":"call_08a7...","tool":"spawn_agent","status":"completed",
 "sender_thread_id":"01a250a9-...","receiver_thread_ids":["01a250b0-..."],
 "receiver_agents":[{"thread_id":"01a250b0-...","agent_nickname":"Leibniz"}],
 "prompt":"You are a talented backend/platform engineer ...","model":"deepseek-v4.1-flash-1017",
 "reasoning_effort":"high","agents_states":{"01a250b0-...":"pending_init"}}

{"type":"SubAgentActivity","model":"deepseek-v4.1-flash-1017","reasoning_effort":"high",
 "id":"call_efdbb0b5e4c64683b741b354","kind":"started",
 "agent_thread_id":"01a25afb-6a9c-...","agent_path":"/root/smoke_a"}

{"type":"Reasoning","id":"rs_3eeb...","summary_text":[],
 "raw_content":["The user wants to enable the \"smart team\" ..."]}
```

### 1.2 cdx 现状（代码位置）

| 位置 | 现状 |
| --- | --- |
| `onNotification()` 的 `switch(method)` | 只处理 `item/started`、`item/completed`、`agentMessage/delta`、`reasoning/summaryTextDelta`、`reasoning/textDelta`、`commandExecution/outputDelta`、`plan/delta`、`fileChange/patchUpdated` |
| `paintItem()` 的 `switch(it.type)` | 覆盖 `userMessage / agentMessage / reasoning / commandExecution / fileChange / plan / mcpToolCall / dynamicToolCall / webSearch / imageView / systemError / systemNote / contextCompaction`，**其余走 `default` 分支把 JSON 截断 1500 字塞进卡片** |
| `mergeItem()` | 只对 `agentMessage / commandExecution / reasoning` 做「取更长者」的合并 |
| `TOOL_ITEM_TYPES` | 只含 `commandExecution / fileChange / mcpToolCall / webSearch / imageGeneration`，团队工具耗时不计入工具区间 |
| `item/reasoning/summaryPartAdded` | **未处理**（OpenAI 模型的摘要分段会被无分隔地拼在一起） |
| `agentMessage.text` | 直接当 markdown 渲染；**deepseek 会把思维链以 ` 标签写进正文**，于是界面上出现裸标签（实测见 §3.6） |

因此今天的实际表现是：`collabAgentToolCall`、`subAgentActivity` 各出一张写着
`collabAgentToolCall` / `subAgentActivity` 的**裸 JSON 卡片**；一次 4 个子智能体的任务会在主时间线里插入十几张这样的卡片。

---

## 2. 目标 / 非目标

**目标**

1. `collabAgentToolCall` 9 种工具全部有语义化呈现，可展开看 prompt 与子智能体回报。
2. `subAgentActivity` 以「成员状态行」呈现，同一成员的多次活动归并为一行，不刷屏。
3. 一个回合内所有团队活动被收进一个可折叠的「团队块」，头部给出成员与状态汇总。
4. `reasoning`（思考）升级为分段、流式、带耗时/字数、摘要与原文可分的折叠块；`agentMessage.phase === "commentary"` 的过程性输出视觉降级。
5. live 推送与 `thread/read` 历史回放走**同一套归一化与渲染**，刷新页面结果一致。
6. 未识别类型仍有兜底，但已支持类型绝不再落到 JSON 兜底。

**非目标（本期不做）**

- 不把子线程的消息流合并进父线程时间线（会打乱因果顺序、重复计费口径）。
- 不新增后端 RPC、不改 SSE 协议、不新增前端依赖（保持 Go 静态资源 + 原生 ES Module）。
- 不做团队块的持久化偏好（默认展开，跟随 DOM 即可）。
- 不处理侧栏里子线程会话的过滤（见 §12 备注）。

---

## 3. 术语与数据契约

### 3.1 `collabAgentToolCall`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | 本次调用 id（每次调用唯一） |
| `tool` | enum | `spawnAgent` `sendInput` `resumeAgent` `wait` `closeAgent` `sendMessage` `followupTask` `interruptAgent` `listAgents`（原始记录为 `spawn_agent` 等 snake_case） |
| `status` | enum | `inProgress` `completed` `failed` `interrupted`（原始记录为 `in_progress`...） |
| `senderThreadId` | string | 发起方线程（正常情况下 = 当前线程） |
| `receiverThreadIds` | string[] | 目标子线程 |
| `prompt` | string\|null | 派活/传话正文，可能上千字 |
| `model` / `reasoningEffort` | string\|null | 仅 spawn 类有 |
| `agentsStates` | map | `threadId → CollabAgentState{status,message}`；**旧格式为 `threadId → "pending_init"` 或 `{completed: "..."} / {errored: "..."}`** |
| `receiverAgents` | array? | 仅核心记录有：`{thread_id, agent_nickname}` |

### 3.2 `subAgentActivity`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | string | **不稳定**：started 用 `call_xxx`，completed 用 `subagent-completed-<uuid>` |
| `kind` | enum | `started` `interacted` `interrupted` `completed` |
| `agentThreadId` | string | 归并键 |
| `agentPath` | string | `/root/smoke_a`，嵌套子智能体为 `/root/smoke_a/xxx` |
| `model` / `reasoningEffort` | string\|null | 仅 `started` 有值 |

### 3.3 `reasoning`（思考）

| 字段 | 说明 |
| --- | --- |
| `summary` | 摘要段数组（OpenAI 模型有内容；本机 deepseek 恒为空） |
| `content` | 原始思维链数组（本机 deepseek 的实际内容） |
| 事件 | `item/reasoning/summaryPartAdded`（段首）、`summaryTextDelta`、`textDelta` |

### 3.4 正文里的 ` thinking` 片段（实测新增）

deepseek-v4.1-flash 把思维链直接写进 `agentMessage.text`，并且**不设置 `phase`**。真实样本：

```
"text": " thinkingWait, I need to check the other agent's report. …  两个子智能体已并行执行完毕…"
"text": "tag_1</thin>I should verify the read_config claim myself …"   ← 残缺闭合标签
```

规则：

| 场景 | 处理 |
| --- | --- |
| `<think …>…` 闭合 | 拆成「思考」与「回答」两段，思考默认折叠 |
| 只有开标签、没有闭合（流式中） | `open=true`，开标签之后的内容全部算思考，且显示「思考中…」 |
| 只有孤立 `</think>` / `</thin>` | 当噪声删掉，其余仍按回答渲染 |
| 完全没有 think 标记 | 走原有快速路径，行为不变 |

### 3.5 `agentMessage.phase`

`commentary | partial_answer | final_answer | null`。`null` 保持现状（当最终回答）。

### 3.6 归一化规则（团队 item，写在 `team.js`）

```
normalizeAgentItem(item):
  type   = camel(item.type)                    # SubAgentActivity → subAgentActivity
  tool   = camel(item.tool)                    # spawn_agent → spawnAgent
  status = camel(item.status)                  # in_progress → inProgress
  agentStates = Object.entries(item.agentsStates||{}).map(([tid, v]) =>
      typeof v === 'string' ? { status: camel(v), message: null } : { status: camel(v.status), message: v.message ?? null })
```

- `camel()`：`snake→camel`，已是 camel 的原样返回。
- 归一化在 `upsertItem()` 入口统一执行一次，`state.items` 里只存归一化后的形状。

---

## 4. 交互与视觉设计（本 spec 的组织决定）

### 4.1 三层结构

```
┌ 主时间线 ─────────────────────────────────────────────┐
│  用户消息                                             │
│  ✦ 思考过程（思考块，§4.5）                            │
│  💬 Codex 回答                                        │
│  ┌ 团队块 2 个成员 · 运行中 1 / 完成 1 ────── [收起] ┐ │
│  │ ◐ smoke_a  deepseek-v4.1-flash-1017 · high  · 运行中 │
│  │ ✓ smoke_b  完成 · 3.2s                             │
│  │ ┌ 派生 · smoke_a        [运行中]                  │ │
│  │ │ You are a talented backend/platform engineer…    │ │
│  │ └──────────────────────────────────────────────────┘ │
│  │ ┌ 等待 2 个子智能体     [完成] · 4.1s              │ │
│  │ │ ✓ smoke_a 回报 312 字  ✓ smoke_b 回报 88 字      │ │
│  │ └──────────────────────────────────────────────────┘ │
│  └────────────────────────────────────────────────────┘ │
└────────────────────────────────────────────────────────┘
```

**为什么不给每个 `subAgentActivity` 单独出卡：** 一次 spawn + wait + close 会产生 3 个 collab 卡、每个子智能体 2 个 activity 项，4 个子智能体就是 14 条；父线程真正的思考与回答会被淹掉。所以 activity 只做**状态更新**，collab 才出卡。

### 4.2 团队块 `.team-block`

- 归属：`turnId`（`turn/started` 时重置）
- 排序：成员按 `agentPath` 字典序，子级按 `/` 深度缩进（每级 12px）
- 头部：`团队 · {n} 个成员` + 状态点（`运行中 x` / `完成 y` / `失败 z`）+ 折叠按钮
- 成员从哪来：`subAgentActivity.started` 或 `collabAgentToolCall.receiverThreadIds` 任一来源都能建成员（**不能假设 spawn 卡一定存在**——本次实测的回合里只有 `wait` 卡没有 `spawn` 卡）
- 折叠态只留头部一行，避免长会话滚动成本

### 4.3 协作卡片 `.item collab`

| tool | 标题 | 副行 | 展开内容 |
| --- | --- | --- | --- |
| `spawnAgent` | `派生 · {成员名}` | prompt 首行（≤80 字） | 完整 prompt（markdown）、model/effort、目标线程 |
| `followupTask` | `追加任务 · {成员名}` | prompt 首行 | 同上 |
| `sendMessage` | `发送消息 · {成员名}` | `不触发回合` 小字 | 正文 |
| `sendInput` / `resumeAgent` | `补充输入 / 恢复 · {成员名}` | — | 正文 |
| `interruptAgent` | `中断 · {成员名}` | — | — |
| `closeAgent` | `结束 · {成员名}` | 回收状态 | — |
| `wait` | `等待 {n} 个子智能体` | 耗时 + 各成员状态点 | 每个成员的**回报正文**（markdown，懒渲染） |
| `listAgents` | 压缩成一行 `.agent-line` | `查询团队成员（n）` | 不展开 |

- 状态 pill 复用现有 `.pill` 的 `ok / bad / wait / warn` 四色，映射：`completed→ok`、`failed→bad`、`inProgress→wait`、`interrupted→warn`。
- 耗时优先用 item 自带的 `startedAtMs/completedAtMs`；缺失才用 `stats.openTools` 的客户端计时。
- 回报正文来自 `agentsStates[i].message`（可能是数 KB markdown）：**默认折叠，展开时才 `renderMarkdown`**，与现有 `fillFileDiff` 的懒渲染策略一致。

### 4.4 成员行 `.agent-line`

| kind | 呈现 |
| --- | --- |
| `started` | `◐ smoke_a · 运行中 · deepseek-v4.1-flash-1017 · high`（首次出现才新建行） |
| `interacted` | 不新增行，更新行尾 `· 最近活动 {t}s 前`（节流 1s） |
| `completed` | `✓ smoke_a · 完成 · {dur}`，行尾挂「查看回报」按钮（有 message 时） |
| `interrupted` | `⊘ smoke_a · 已中断` |

- 归并键：`agentThreadId`（**不是 item.id**）。
- 成员名解析顺序：`receiverAgents.agent_nickname` → `agentPath` 最后一段 → `agentThreadId.slice(0,8)`。

### 4.5 思考块 `.item reason`（升级）

结构：

```
✦ 思考中…  ▍<最后一行预览 120 字>                     [展开]
✦ 思考完成 · 6.2s · 1.4k 字 · 3 段                     [展开]
```

- 流式（`_streaming`）：折叠态只显示**最后一行**预览（一行 CSS 省略号，不重排全文）；展开态向尾部追加，`pre` 式自动滚底。
- 展开后分段渲染：
  - `summary` 非空 → `摘要` 小节（`renderMarkdown`）
  - `content` 非空 → `原始思维链` 小节（`renderMarkdown`）
  - 两者都有 → 先摘要后原文，中间 `<hr>`
- `item/reasoning/summaryPartAdded` → 插入段落分隔（新段 + 可选小标题），避免多段被无分隔拼接。
- 空文本：**不再生成 0 高度节点**（现状 `if (!text) node.innerHTML = ''` 会留下一个占位 item），改为整项隐藏（`hidden`），有内容再显示。
- 头部不加「赞/踩」等无后端支撑的按钮；只保留复制。

### 4.5.1 正文里的思考（`.think-block`）

- 位置：消息气泡内部，思考在上、回答在下
- 折叠态：`✦ 思考过程 · 58 字`，流式时显示末行预览 + 「思考中…」
- 展开态：思考正文 markdown 渲染，最大高度 300px 内部滚动
- 流式优化：结构不变时只更新文本节点，不重排整段 markdown
- 回答区在流式期间用纯文本，结束后一次性 markdown 渲染

### 4.6 过程性回答

`agentMessage.phase === 'commentary'`（以及 `partial_answer`）时：

- 气泡改为 `.item agent.commentary`：无头像行、字号 13px、`--muted` 文字色、左侧 2px 竖线
- 仍走 markdown 渲染与流式追加，只是视觉降级，避免和最终答案抢层级
- `phase` 缺失或 `final_answer` → 维持现状

### 4.7 底栏与速度统计

- 底栏 `stats` 增加 `团队 ×2`（当前活跃子线程数，来自成员行状态集结；不显示并发上限，避免读配置耦合）
- `TOOL_ITEM_TYPES` 增加 `collabAgentToolCall`：`wait` 期间主线程在等子智能体，这段不应计入「生成速度」的分母
- `subAgentActivity` 不计入工具时间，也不计入 `statsActivity()`（避免把子智能体的活动当成父线程在吐字）

---

## 5. 状态机

```
subAgentActivity.kind
  (无) ──started──▶ running
  running ──interacted──▶ running (touch lastActiveAt)
  running ──completed──▶ completed (记录 dur、message)
  running ──interrupted──▶ interrupted

collabAgentToolCall.status
  inProgress ──completed──▶ completed
  inProgress ──failed──▶ failed
  inProgress ──interrupted──▶ interrupted
```

- 冲突规则：`collabAgentToolCall.status` 只决定**卡片**状态；成员行状态只由 `subAgentActivity` 与 `agentsStates[].status` 决定，两者不一致时以 `subAgentActivity` 为准（它更靠近真实生命周期）。
- 幂等：同一 `agentThreadId` 重复 `started` 不新建行；`turn/completed` 重放全部 items 时不得产生重复卡片（按 `item.id` 去重，已存在则只更新）。

---

## 6. 数据流与实现落点

```
app-server v2 notification
  └─ handleEvent → onNotification(method, params, threadId)
       ├─ item/started   → normalizeAgentItem → upsertItem({final:false})
       ├─ item/completed → normalizeAgentItem → upsertItem({final:true})
       └─ reasoning/summaryPartAdded → applyDelta(itemId,'summaryPart','\n\n',...)

upsertItem → mergeItem → state.items.set → paintItem
                                      └─ 团队相关：ensureTeamBlock(turnId) / ensureAgentRow(agentThreadId)
```

| 函数 | 改动 |
| --- | --- |
| `normalizeAgentItem()`（新增） | 类型/工具/状态 camel 化、`agentsStates` 双格式抹平 |
| `upsertItem()` | 入口调用归一化；团队类 item 先 `adoptIntoTeam()` 再决定是否独立渲染 |
| `paintItem()` | 新增 `case 'collabAgentToolCall'`、`case 'subAgentActivity'`；改写 `case 'reasoning'`；`case 'agentMessage'` 增加 phase 分支 |
| `mergeItem()` | 新增团队字段合并：`prompt` 取更长、`agentsStates` 按 key 合并、`status` 终态覆盖 |
| `TOOL_ITEM_TYPES` | 增加 `collabAgentToolCall` |
| `turn/completed` | 先 `finalizeTeamBlock()` 再收尾，保证「团队块」状态与回合一致 |
| `style.css` | `.team-block` `.agent-line` `.collab` `.reason-*` `.agent.commentary` 及 light 主题覆盖 |
| `internal/web/*` | **不改**（后端已是纯透传，`ThreadIDOf` 已能从 params 取 `threadId`） |

---

## 7. 历史回放与幂等

- `thread/read` 返回的 `turns[].items[]` 与 live 通知共用 `upsertItem`，团队块以 `turn.id` 为作用域，因此**刷新页面后团队块仍在且顺序一致**。
- 历史里的 item 可能来自旧版本 codex（PascalCase + snake_case），归一化必须兼容，见 §3.5。
- 回放时 `agentsStates[].message` 可能很大：列表页只渲染成员行，回报正文懒加载（点击展开时才 markdown 化）。

---

## 8. 性能与无障碍

- 成员行更新节流 1s（`interacted` 可能密集）。
- 团队块内容用 `content-visibility: auto`，与现有会话条目一致。
- 思考块折叠时**不渲染 body DOM**（现状已是条件渲染，保持）。
- 团队块头部 `role="status" aria-live="polite"`，只在「成员数/状态汇总」变化时更新文本，避免逐 delta 播报。
- 所有可展开控件用原生 `<button aria-expanded>`，键盘可达；颜色不作为唯一状态信号（同时有文字标签）。

---

## 9. 兼容与降级

| 场景 | 行为 |
| --- | --- |
| 旧版 core 记录（snake_case / `{completed:"..."}`） | 归一化后正常渲染 |
| `receiverAgents` 缺失（v2） | 用 `agentPath` 末段命名 |
| `prompt` 缺失（wait/close） | 副行留空，不显示「null」 |
| `agentsStates` 为空（如本次实测的 `wait`） | 卡片显示「未返回成员状态」，成员行沿用 activity 状态 |
| 未知 `tool` 值 | 卡片标题用原始值，不崩 |
| 未知 item 类型 | 维持 JSON 兜底卡片（仅此一处） |
| 无 `startedAtMs` | 用客户端计时兜底 |

---

## 10. 任务拆分

**P0（本期必须）**

1. `normalizeAgentItem` + `mergeItem` 团队字段合并
2. `subAgentActivity` → 成员行 + 团队块骨架（含 `turnId` 作用域与幂等）
3. `collabAgentToolCall` 卡片（9 种 tool，wait 特化，回报懒渲染）
4. `reasoning` 升级（分段、耗时、折叠预览、空项隐藏、`summaryPartAdded`）
5. `TOOL_ITEM_TYPES` 与底栏 `团队 ×n`
6. 样式与 light 主题
7. 验收脚本化手测（见 §11）

**P1（紧随其后）**

8. `agentMessage.phase` → commentary 视觉降级
9. 团队块折叠记忆（同一 turn 内记住展开状态）
10. 卡片「复制对话摘要」（成员 + 状态 + 回报首段）

**P2（探索，需先验证）**

11. 点成员 → `thread/read` 打开子线程只读视图。**前置验证**：对未加载的子线程调用 `thread/read` 是否 200、是否会污染 `state.threads`；失败则降级为 toast「请在侧栏打开该会话」。
12. 侧栏过滤 `subagent:` 来源的会话（`state_5.sqlite` 里 `rollout DB sources` 已区分 `subagent:thread_spawn`），避免子线程占满会话列表。

---

## 11. 验收标准

全部通过才算完成：

1. `node --check public/app.js`、`go test ./...`、`go build ./cmd/cdx` 均通过。
2. 用 `codex --enable multi_agent_v2`（或 `[features.multi_agent_v2] enabled=true`）跑一次「两个子智能体并行」任务：
   - 出现 1 个团队块、2 条成员行、≥1 张协作卡片（spawn/wait/close 视模型行为）
   - **没有**任何标题为 `collabAgentToolCall` / `subAgentActivity` 的 JSON 卡片
   - `wait` 卡片展开后能看到各成员状态；`agentsStates.message` 有值时显示回报正文（0.175.0 的 wait 不带该字段，此时退回成员状态行，属预期）
3. 刷新页面（`thread/read` 回放）后，团队块、成员行、卡片数量与文案与刷新前一致，无重复。
4. 思考项：流式时折叠态只显示末行预览且不抖动；展开后按「摘要/原文」分段；空内容不留下空白节点。
5. 正文含 ` 的消息：界面上不出现裸标签，思考折叠、回答正常。
6. 纯前端构造一份旧格式 payload（`{"type":"CollabAgentToolCall","tool":"spawn_agent","agents_states":{"t1":"running"}}`）灌入 `upsertItem`，渲染正常（可在控制台手测）。
7. 移动端 375px 宽下团队块不横向溢出；深色/浅色主题对比度可读。

---

## 12. 风险与未决问题

1. **`subAgentActivity` 的 id 不稳定**（started/completed 不同 id）——已通过 `agentThreadId` 归并规避，但 `state.order` 里仍会多出 id 占位，需要在 `adoptIntoTeam()` 时把它们标记为 `_absorbed`，不渲染独立节点。
2. **子线程会出现在侧栏**：同一 cwd 下 `thread_spawn` 的子会话也是独立 thread，目前会占列表位置。本期不动，列为 P2-12。
3. **deepseek 无 `summary`**：思考块永远走「原始思维链」路径，UI 必须保证「只有 content」时标题不写「摘要」。
4. **`wait` 时长可能数分钟**：若用户中途切走再回来，靠 `startedAtMs` 恢复计时；不要依赖 `performance.now()` 的跨会话连续性。
5. **待确认（需要产品拍板）**：
   - 团队块默认展开还是折叠？（当前设计：展开成员行、折叠回报正文）
   - 思考块默认展开还是折叠？（当前设计：跟随现有 `isOpen(id,false)`，即折叠）
   - 是否要在用户消息下方显示「本轮派生了 2 个子智能体」的一句话摘要？（当前设计：不显示，靠团队块头部）


---

## 附录：验收记录（2026-12-09，本机 codex-cli 0.175.0 + deepseek-v4.1-flash-1017）

用 `codex multi_agent_v2` 真实跑了两轮「两个子智能体并行」任务，用 Chrome headless（CDP，无额外依赖）读回界面状态：

| 检查项 | 结果 |
| --- | --- |
| 团队块 | 1 个，`团队 · 2 个成员 / 完成 2` |
| 成员行 | `count_files 完成 · 7.3s`、`read_config 完成 · 6.2s` |
| 协作卡片 | 2 张 `等待 2 个子智能体`（0.175 的 wait 不带 receiverThreadIds，标题退回成员数） |
| 裸 JSON 卡片 | 0 |
| 正文 think | 识别出 `.think-block`（58 字），页面 innerText 中不再出现 ` 标签 |
| 刷新 / 回放 | 团队块、成员、卡片数量与文案一致，无重复 |
| 标签页切回（`syncActiveThread({merge:true})`） | 团队块仍在 DOM 原位置，无重复、无异常 |
| 旧格式数据（核心记录 PascalCase + snake_case + `agents_states:"running"`） | 昵称 `Leibniz`、prompt、2 个目标、markdown 回报全部正确 |
| 响应式 | 375px 无横向溢出（team-block scrollWidth 337 / clientWidth 337） |
| 主题 | 深色 / 浅色均可读 |
| 单测 | `node --test` 26 项通过；`go vet` / `go test` / `go build` 通过 |
