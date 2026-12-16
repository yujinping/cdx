# 左栏「关注」视图：只显示需要我处理的会话

> 状态：**已实施** · 2026-12-16 · 前端 `public/` + 一个服务端设置字段
> 一句话：复用左栏「视图选项 → 显示方式」，新增第三个模式「关注」；该模式下工作区树整体替换为按状态聚合的会话清单：等我的、在跑的、刚跑完还没看的、已读的（条数在设置里配，0–9，FIFO）。

## 1. 目标

同时跟进多个工作区时，左栏的工作区树太长，找「现在该看哪个会话」要靠眼睛扫。新增一个聚合视图，回答四个问题：

1. 哪个会话在等我（审批 / 回话）——`meta.awaiting`
2. 哪个会话正在运行——`meta.running && !meta.awaiting`
3. 哪个会话刚做完我还没看——`meta.unread && !meta.running`
4. 哪个会话我刚看完——已读队列（条数可配，默认 3，最多 9，FIFO）

没在以上状态的会话在这个视图里不出现。

## 2. 非目标

- 不改后端接口、不新增接口；不改 `/api/state`。
- 不改「按工作区」「按工作区树」两种模式的行为。
- 不做已读状态持久化：刷新页面后「未看」「已读」清空，与现有 `.unread-dot` 语义一致；只持久化已读条数这个设置项。
- 已读条数走 `/api/settings`（服务端 `settings.json`），所有浏览器/设备看到同一个值，不存 `localStorage`。
- 不做新面板/新侧栏/新页面；不替换工作区树，只作为一个可切换的显示方式。

## 3. 入口与持久化

- 复用现有菜单 `#btn-view → #ws-menu` 的「显示方式」组（`sidemenu.js` 的 `menuHtml`），在「按工作区」「按工作区树」之后加第三项单选框 **关注**（`act: 'view'`, `value: 'attention'`）。
- `localStorage` 的 `ws-view` 允许值扩为 `workspace | tree | attention`；其它值仍回退 `tree`。刷新后保持。
- 切到「关注」立即重绘 `paintWorkspaces()`；切回其它模式照旧。

## 4. 会话归类与渲染

输入为现有 `threadGroups()`（只是取 cwd）、`state.threadMeta` 与页面内存里的已读队列 `state.readQueue`。按优先级分四组：

| 分组 | 条件 |
| --- | --- |
| 等你处理 | `meta.awaiting` |
| 运行中 | `meta.running && !meta.awaiting` |
| 刚完成未看 | `meta.unread && !meta.running && ThreadID !== state.threadId` |
| 已读 | 在 `state.readQueue` 中 |

规则：

- 一个会话只进一个组，按上表顺序取第一个命中的（已读的会话若又开始新回合，先移出队列，归入「运行中」）。
- 当前正在看的会话仍在「等你处理」「运行中」里显示（看板要能跳回）；「刚完成未看」排除当前会话（与现有 `.unread-dot` 一致：`unread && t.id !== state.threadId`）。
- 前三组组内顺序沿用 `threadGroups()` 的会话顺序（服务端 `updated_at` 倒序）。
- 每组标题形如「等你处理 2」「运行中 1」「刚完成未看 3」「已读 2」；为 0 的组不显示。
- 行内容：工作区名（cwd 的目录名，`title` 为完整路径）+ 会话标题；复用现有 `.thread-item` 的行高、`.unread-dot`、`.spin` 等视觉元素。点击行打开该会话（走现有 `[data-id]` 点击处理）。
- 四组都为空时显示一行空状态：「现在没有需要关注的会话」。
- 该视图下不渲染工作区行、折叠、置顶、拖拽、`＋`、`⋯` 工作区菜单；顶部「新对话」按钮、视图选项菜单、搜索框照常可用。
- 状态实时：`turn/completed`、`turn/started`、`thread/status/changed` 等已会调用 `paintWorkspaces()`，无需额外轮询。

### 4.1 已读队列（`state.readQueue`，页面内存，只存线程 ID）

- **入队**：会话的一回合完成且结果已被看到时，排到队尾。
  - 完成时正在看这个会话（`turn/completed` 且 `current`）→ 直接入队；
  - 完成时不在看（进「刚完成未看」）→ 用户点开该会话、`meta.unread` 被清掉时入队，同时从「刚完成未看」消失。
- **出队**：该会话开始新回合（`turn/started`）时移出队列（此时归入「运行中」）；超过「已读条数」上限时移除队首最早的；刷新页面清空。
- **重复入队**：已在队列中的会话再次入队时先移除旧位置再排到队尾。
- 最多 N 条（N = 设置里的已读条数，见 4.2）；显示按进入顺序（队首先，先进先出）。
- 只记录本页打开期间完成的会话；打开一个早就空闲的历史会话不入队。

### 4.2 设置项：已读条数

- 位置：设置对话框「常规」页，放在「工作区置顶上限」之后；控件用现有定制的 `settings-select` 下拉（不是原生 `<select>`），id `settings-read-limit`，选项为整数 0–9，默认 3。
- 说明文案：「关注」视图里保留最近已读的会话条数；0 不显示已读分组。
- 存储：`/api/settings` 的服务端字段 `attentionReadLimit`（`settings.json`，与 `pinnedMax` 同一套存取）；默认 3，服务端钳制到 0–9；非整数 POST 返回 400。所有设备共享一个值。
- 生效：保存后本页立即重绘左栏（与「置顶上限」相同，先 POST 再更新 `state.settings`）；其它设备/标签页刷新或重新加载设置后拿到新值。改小时队列立刻截断到新上限；设为 0 时「已读」分组及其标题都不出现，也不再入队（队列清空，改回 >0 后重新累积）。
- 不影响「等你处理 / 运行中 / 刚完成未看」三组。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/attentionview.js`（新） | 纯函数：输入线程列表 + meta + 当前会话 ID + 已读队列 + 条数上限，输出四组有序条目（组 key/label、会话、工作区名），上限 0 时不含「已读」组；含入队/出队/去重/截断的纯函数便于测试 |
| `public/attentionview.test.mjs`（新） | 归类优先级（awaiting 优先于 running）、unread 排除当前会话、已读队列入队/重复入队移到队尾/超上限淘汰队首/新回合出队/上限 0 不显示、上限改小立即截断、每组顺序、空集合 |
| `public/sidemenu.js` | `menuHtml` 的 view 组加「关注」单选 + 图标；JSDoc 类型扩为 `'workspace'\|'tree'\|'attention'` |
| `public/sidemenu.test.mjs` | 新选项存在、`aria-checked` 三种状态互斥、默认仍 tree |
| `public/index.html` | 设置「常规」页新增「已读条数」行（`settings-read-limit` 定制下拉） |
| `public/settings.test.mjs` | 新设置行存在且用 `settings-select`；0–9 选项、默认 3 的校验 |
| `public/app.js` | `viewMode` 读取接受 `attention`；已读条数读写 `state.settings.attentionReadLimit`（缺省 3，钳制 0–9），保存走 `POST /api/settings`；设置对话框渲染/回写该下拉；`state.readQueue` 及 `turn/completed`、`turn/started`、查看会话时的入队/出队调用；`paintWorkspaces()` 在 `attention` 时调用聚合渲染（组标题 + `.thread-item` 行 + 空状态）；`initViewMenu` 透传 `view` |
| `public/style.css` | 聚合组标题、计数、空状态样式（沿用现有变量） |
| `internal/web/store.go` | `AppSettings` 加 `AttentionReadLimit int`（json `attentionReadLimit`）；默认 3；`LoadSettings`/`SaveSettings` 读写并钳制 0–9（新 `ClampAttentionReadLimit`） |
| `internal/web/server.go` | `handleSettings` POST 接受 `attentionReadLimit`（整数，缺失/非法 400），写入并进 `settings.update` 审计；GET 响应随结构体返回 |
| `internal/web/server_test.go` | POST/GET 往返、默认 3、0 合法、越界钳制、非整数 400 |
| 本 spec | — |

## 6. 验收标准

1. 「视图选项 → 显示方式」出现三项：按工作区 / 按工作区树 / 关注；选「关注」后左栏不再显示工作区树，只剩聚合会话；刷新后保持。
2. 有待审批会话时出现在「等你处理」，且不会同时出现在「运行中」；批准后移动到「运行中」；跑完且非当前会话出现在「刚完成未看」。
3. 当前会话跑完不进「刚完成未看」，直接进「已读」；点开其它会话的未看条目后，该行从「刚完成未看」消失并出现在「已读」。
4. 「已读」最多 N 条，按进入顺序排列；超过 N 条时最早的那条消失；同一会话再次入队时排到队尾；已读会话开始新回合后移出「已读」进入「运行中」。
5. 设置「常规」页有「已读条数」0–9 下拉，默认 3；保存后写入服务端 `settings.json` 并由另一个浏览器/设备读到同一个值；本页立即生效；设为 0 时「已读」分组及其标题都不出现；设为 2 时队列立即只留最近 2 条。
6. 四个分组按优先级排列，空组不显示；全部为空显示空状态文案。
7. 点击条目能打开对应会话；「按工作区」「按工作区树」行为与改动前一致。
8. `node --test public/*.test.mjs`、`go test ./...`、`go vet ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 7. Ruling

- 复用现有「显示方式」菜单作为视图切换，不新增独立按钮或面板。
- 「还没看」「已读」沿用页面内存态，不持久化；刷新即清空。
- 正在查看的会话仍在「等你处理 / 运行中」里显示；只从「刚完成未看」排除。
- 「已读」= 本次打开页面期间回合完成且已被看到的会话；只进过「刚完成未看」并被点开、或完成时正在看，才会入队。FIFO 淘汰队首，显示按进入顺序。
- 已读条数存服务端 `/api/settings` 的 `attentionReadLimit`（所有设备统一），不存 `localStorage`；默认 3，合法范围 0–9，0 表示隐藏「已读」分组及标题。
- 「关注」视图的选择（`ws-view`）仍是设备级 `localStorage`，与已读条数不同。

## 8. 实施记录

- 已实现：视图菜单第三项「关注」、聚合分组与空状态、内存已读队列，以及服务端 `attentionReadLimit` 设置和设置页「已读条数」0–9 下拉。
- 验证：`node --test public/*.test.mjs`（354 项）、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
