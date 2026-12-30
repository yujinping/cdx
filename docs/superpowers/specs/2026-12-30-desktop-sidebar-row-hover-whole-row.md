# Desktop 侧栏行悬停高亮对齐 Web（整行、圆角、同一过渡）

> 状态：**已批准 · 已实现** · 2026-12-30 · 分支 `refactor/kernel-viva`
>
> 一句话：侧栏工作区树的行悬停高亮原来是行内 Ghost 按钮自己的 hover 底（内缩 26px 的小药丸、
> 没有过渡），行级 `Hover(Background)` 又只在指针落在行自己的 hit 上才生效（`Hover` 只看自身 state），
> 所以 hover 不是整行、离开时内层瞬间消失而外层淡出；本轮让整行成为唯一高亮面。

## 1. 现状与证据（截图 + 计算样式对比）

Web（`e2e/web` Playwright，1440×900，`zz-hover-shot` 量取）：

- `.ws-row`（工作区行）：`x=12 w=271 h=35.375 radius=8`，hover `background: rgb(244,244,245)`，
  文字色不变 `rgb(63,63,70)`。
- `.ws-threads .thread-item`（会话行）：`x=36 w=247 h=33.375 radius=7`，hover
  `background: rgb(244,244,245)`，文字色 `rgb(113,113,122)` → `rgb(24,24,27)`。
- `.thread-item:hover { background: var(--panel-2); color: var(--text) }`，`.ws-row:hover { background: var(--panel-2) }`。

Desktop（`-tags vivahead` headless 截图 `/tmp/hover-desktop-ws.png`、`/tmp/hover-desktop-thread.png`
＋ `Snapshot.Primitives`）：

- 工作区行 hover：只画了内层 `vui.Button(...).Ghost()` 的 hover 底 `{X:21 Y:142.5 W:238.9 H:26 radius=9}`，
  不是整行（行是 `{X:12 Y:138 W:260 H:33}`）；行级 `Hover(Background)` 根本没有画出来。
- 会话行 hover：只画了内层 Ghost 按钮的 hover 底 `{X:36 Y:177 W:199 H:32 radius=7}`，不含右侧时间戳
  与 `⋯` 区域；行上没有 hover 底。
- 根因：
  - Viva `Hover(look)` 只在该元素**自身** ID 被 hover 时生效（`base/style.go` `resolve`：
    `source = n.ID; hover = canvas.Hovered()==source`）；只有 `StateFrom(container)` 才把
    `stateWithin` 算进去。行上的 `Hover(Background)` 没有 `StateFrom(row)`，所以指针在名字按钮上时
    行自身 state=false → 行底色不画。指针移到行的 padding/gap（自身 hit）时行底色才淡入，和按钮
    内层底色闪进闪出叠在一起 → 「hover 后和离开的一瞬间不一致」。
  - 内层 `Ghost` 按钮的 hover 底由 button recipe 直接给出且没有 `Transition`，离开时瞬间消失；
    行底色有 `Transition` → 两套节奏。
  - 行没有 `Radius`：Web `.ws-row` radius 8、`.thread-item` radius 7。
  - 会话行 active 底也在内层按钮上（`btn.Background(rowActive).Border(...)`），Web 是整个
    `.thread-item`。

## 2. 目标与非目标

**目标**

1. 工作区行 hover：整行（含左右 padding、计数 / `⋯` / `＋` 区域）一层 `panel-2` 底色、圆角 8，
   进入 / 离开只有这一层在 `Transition` 下淡入淡出；行内按钮不再有独立 hover 底。
2. 会话行 hover / active：整块 `.thread-item`（从引导线右侧到行右缘，含时间戳与 `⋯` 区域）
   一层底色，圆角 7；hover 时文字色升到 foreground（对齐 Web `:hover { color: var(--text) }`）；
   行内按钮不再有独立 hover 底。
3. 关注视图会话行同理（整行底色、圆角 8，active 在行上）。
4. 几何与修复前一致：名字 / 标题 / 时间戳 / 计数 / 操作按钮的 x、y、宽高不变（Web 侧同等）。

**非目标**

- 不改行高（工作区 33 / 会话 34；Web 是 35.375 / 33.375 的既有差异不在本轮）、不改滚动条槽位、
  不改点击/菜单行为、不改 Web、不改 Viva。

## 3. 行为

1. 行（`Stack`）自身 `StateFrom(row)`：hover 态含所有后代（`stateWithin`），仍是整行 hit
   （`HitWith` presentational）。`Transition()` + `Hover(Look{}.Background(panel-2))`。
2. 工作区行：`Radius(8)`；内层名字按钮加 `.Hover(Look{}.Background(gfx.Color{}))` 压掉 Ghost
   recipe 的 hover 底（`Focus` / 文本色 / 键盘行为不变）。
3. 会话行结构调整为「外层 `Row`（`PadLeft(16+depth*14)` + `Gap(7)`）= 1px 引导线 + 内层 `Stack`
   item」：item 即 Web 的 `.thread-item` 盒（`Grow(1)`、`Height(34)`、`Radius(7)`），
   `StateFrom(item).Hover(Background)` 与 active 的 `Background/Border` 都落在 item 上；
   item 内内容行 `PadLeft(8).PadRight(8)`（原在按钮 `PadX(8)`，文字 x 不变），按钮
   `.Hover(Look{}.Background(gfx.Color{}))` 压掉内层 hover 底；标题文字
   `StateFrom(item).Hover(Look{}.Color(t.Foreground))`（active 本来就是 foreground）。
4. 关注视图会话行：`Radius(8)`、`StateFrom(row).Hover(Background)`、active 底色/边框从按钮移到行；
   按钮压掉自身 hover 底；标题文字 hover 升到 foreground。

## 4. Ruling

- **Ruling 1**：用 `row.StateFrom(row)` 让行级 hover look 跟随 `stateWithin`（Viva 里 `Hover`
  只认自身 state，`StateFrom` 才看后代），不自己维护 hover 布尔。
- **Ruling 2**：压掉内层 Ghost 按钮 hover 底用 `.Hover(Look{}.Background(gfx.Color{}))`
  （look 在 recipe 之后 apply，透明色覆盖 recipe 的 hover 底），不换成非按钮元素，保留按钮语义 /
  键盘 / focus ring。
- **Ruling 3**：会话行拆出 item `Stack`（引导线在外层 Row），使高亮盒与 Web `.thread-item` 同一
  左缘（x=36）；按钮 `PadX(8)` 移到内容行 `PadLeft(8)/PadRight(8)`，文字位置不变。
- **Ruling 4**：hover 文字颜色只在会话行 / 关注行补 `foreground`（Web `.thread-item:hover`），
  工作区行文字色保持 `text-dim`（Web `.ws-row:hover` 不改文字色）。
- **Ruling 5**：行高、滚动条 12px 槽位不动（沿用既有裁定）；Web 35.375/33.375 与桌面
  33/34 的高度差记为已知差异。
- **Ruling 6**：`.thread-item` / `.ws-row` / 关注行在 Web 是整块可点（padding 也响应点击）。
  高亮盒改为整行后，按钮不再盖住行内 padding，补 `item.Clicked()` / `row.Clicked()`
  → `openSidebarThread` / `toggleWorkspaceExpanded`（`Clicked` 只认命中自身 ID，与子按钮不重复触发），
  避免整行化反而缩小点击区。

## 5. 文件级改动

- `desktop/ui/sidebar.go`：`sidebarWorkspaceRow`、`sidebarThreadRow`、`sidebarAttentionThreadRow`。
- `desktop/ui/sidebar_test.go`：新增整行 hover / 唯一高亮层 / 圆角 / 文字色回归测试。

## 6. 验收标准

1. `TestSidebarWorkspaceRowHoverCoversRow`：hover 工作区行（并推进过渡）→ 该行纵向区间内
   恰好 1 块 panel-2 底色，矩形覆盖名字按钮与 `＋` 按钮（含左右 padding，不是内层药丸），
   `Radius == 8`。
2. `TestSidebarThreadRowHoverCoversRow`：hover 会话行 → 恰好 1 块 panel-2 底色，覆盖标题按钮与
   `⋯` 按钮、`Radius == 7`、高度 == 行高；hover 后标题文字色 = foreground。
3. `TestSidebarAttentionRowHoverCoversRow`：关注视图 hover 会话行 → 整行底色、`Radius == 8`。
4. 既有 `TestSidebarThreadRowActionsStayHovered`、`TestSidebarWorkspaceRowActionsStayHovered`、
   `TestSidebarRestActionsDoNotShiftMeta`、`TestSidebarWorkspaceRowVisualOrder` 等全绿。
5. 几何核对（修复前后 name/title/timestamp/count/actions 的矩形不变），
   `cd desktop && gofmt -l . && go vet ./... && go test ./... && go tool viva vet` 通过。
