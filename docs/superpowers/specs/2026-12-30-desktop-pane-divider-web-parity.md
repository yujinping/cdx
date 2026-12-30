# Desktop 分栏分隔线（左栏 / 右栏 resizer）对齐 Web：恒 1px 细线、不随悬停/拖动变粗变蓝

> 状态：**已批准 · 已实现** · 2026-12-30 · 分支 `refactor/kernel-viva`
>
> 一句话：左栏与右栏的分隔线现在用 Viva `Splitter` 画，它悬停画 3px `Ring`、按下画 3px `Primary`
> （蓝色），而且左缝用的是 `--border` 而不是 Web `#sidebar` 的 `--border-soft` —— 所以「有粗有细、
> 还发蓝」。Web 的 `.resizer` 是**完全透明**的 7px 抓取条，画出来的只是旁边那一栏自己的 1px 边框，
> 悬停和拖动都只换鼠标形状。

## 1. 现状与证据

Web（`public/style.css`）：

- `.resizer`：`position:absolute; width:7px; background:transparent; border:0`，
  `.side-resizer { right:-4px }`、`.fp-resizer { left:-4px }`，`body.resizing` 注释「拖拽时只换鼠标形状，
  不画高亮线」；只有 `:focus-visible` 有 `outline: 2px solid var(--accent)`。
- 左缝：`#sidebar { border-right: 1px solid var(--border-soft) }`（浅 `#ededf0` / 深 `#43434d`）。
- 右缝：`.filepanel { border-left: 1px solid var(--border) }`（浅 `#e4e4e7` / 深 `#4d4d58`）。
- 拖动：`attachResizer`，`pointerdown/move/up` + `setPointerCapture`，宽度 = 拖动起点宽度 + dx（右侧取反），
  `dblclick` 恢复默认，方向键 ±16、Home 恢复默认；宽度 `Math.round` 后持久化。

Desktop（`desktop/ui` 探针实测，`Snapshot.Primitives` + `HitTest`）：

- 静止：左缝 `x=288 w=1` 颜色 `#e4e4e7`（`theme.Border`）；右缝 `x=899 w=1` 同色。→ **左缝颜色与 Web 不符**
  （应为 `--border-soft`）。
- 悬停左缝：`x=287 w=3`，色 `#2f6fed`（`theme.Ring`）；按下：`x=287 w=3`，色 `theme.Primary`。
  → **悬停/拖动时变粗（3px）发蓝**，与 Web 的「永远 1px 细线」不一致；左右两栏各自悬停不同 → 「有粗有细」。
- 根因：Viva `Splitter` 的 `PaintSplitter` 写死
  `line, thickness := theme.Border, 1; case pressed: theme.Primary, 3; case hovered: theme.Ring, 3`，
  无法按实例覆盖颜色/粗细。
- 抓取条：Viva `Splitter` 的 hit 是 8px 居中（`HitTest` 在 `285..292` 命中），Web 是 7px。

## 2. 目标与非目标

**目标**

1. 左缝恒为 1px `--border-soft`（`m.borderSoft()`），右缝恒为 1px `--border`（`theme.Border`），
   从顶到底；悬停、按下、拖动**都不改变**颜色与粗细（不再出现 3px 蓝线）。
2. 抓取条 7px、以细线为中心（左缝 `[w-3, w+4]`，右缝 `[panelLeft-4, panelLeft+3]`），与 Web
   `.resizer` 一致；光标 `col-resize`、角色 slider（沿用 Viva Splitter 的可访问语义）。
3. 保留既有交互：拖动改宽并持久化（`SetSidebarWidth` / `SetRightPanelWidth`，`Math.round` 后取整）、
   双击恢复默认（288 / 300）、方向键 ±16、Home 恢复默认、右缝右键菜单「恢复默认宽度 300」、
   窄窗口时按「会话列最少 420」收缩显示（保存的宽度在窗口变宽后回来）。
4. 键盘聚焦（`:focus-visible` 等价）时画出焦点环（沿用 Viva Splitter 的 `Ring` 50% 圆角环）。
5. 布局几何不变：左栏宽度、会话列起点、右栏左缘（`width - rightWidth`）与修复前逐像素一致。

**非目标**

- 不改 Web、不改 Viva；不引入 Web 的 460/560 宽度上限（沿用 Viva Splitter 的 420 会话下限钳制）。
- 不改侧栏 / 右栏内容与滚动条（沿用既有裁定）。

## 3. 行为

1. 新增 `desktop/ui/divider.go`：`Model.paneDivider(&m.sideDiv, dividerSpec{...})` ——
   一个 `Row().Width(1).FillHeight().Shrink(0)` 节点：
   - `Draw` 画 1px 细线（聚焦可见时先画 `Ring` 50% 的 3px 圆角焦点环，再画细线）；
   - `HitWith(vui.ID(), label, {Role: RoleSlider, Cursor: PointerCursorResizeHorizontal})` +
     `HitOutset(0, 3, 0, 3)` → 7px 抓取条；
   - 指针：`Canvas().PointerOn(id)`；`PointerDown` 记录 `startX/startW` 并 `Consume()`，第二次按下
     （`DoubleClick()`）调 `reset()`；`PointerMove && Captured` 按 `startW + (x-startX)*sign` 取整钳制后 `set`；
     `PointerUp` 结束拖动并 `Consume()`；
   - 键盘：`box.Shortcut(0,"left"/"right"/"home")`（仅聚焦在分隔线时生效）→ ±16 / 恢复默认。
2. `sidebar.go`：删掉 `vui.Splitter` + `sideSplit/sideSpan/sideSettle` 记账，改为
   `Row().Width(m.sideDisplayWidth())` + `m.paneDivider(&m.sideDiv, …)`（`sign=+1`，细线 `m.borderSoft()`）。
3. `rightpanel.go`：删掉 `syncRightSplit` + `vui.Splitter` + `rightSplit/rightSpan/rightSettle`，
   `rightPanelView` 先声明 `m.paneDivider(&m.rightDiv, …)`（`sign=-1`，细线 `t.Border`，附 `ContextMenu`），
   再声明 `Column().Width(m.rightDisplayWidth())`。
4. `shell.go`：`conversationColumn` 恒为 `Width(0).Grow(1)`（不再由 splitter Pos 定宽）。
5. `model.go`：`sideSplit/rightSplit/sideSpan/rightSpan/sideSettle/rightSettle` → `sideDiv/rightDiv dividerState`。

## 4. Ruling

- **R-59**：**不用 Viva `Splitter` 的绘制**（无法按实例改色/改粗），改为自绘 1px 细线 + `HitOutset` 抓取条 +
  `Canvas().PointerOn` 拖拽（与 Viva Splitter 内部同一套指针机制），保留其语义（slider 角色、
  `col-resize` 光标、方向键 / Home、双击、右键菜单）。
- **R-60**：左缝用 `--border-soft`、右缝用 `--border`，与 Web `#sidebar` / `.filepanel` 的边框一致；
  抓取条 `HitOutset(0,3,0,3)` = 7px 居中（Web `.resizer` 7px）。
- **R-61**：宽度钳制沿用原 `Splitter.Mins`（左栏最小 240、会话列最少 420；右栏最小 280、会话列最少 420），
  不引入 Web 的 460 / 560 上限与 45% 视口上限（桌面窗口更窄、面板常驻，行为保持与上一版一致）。
- **R-62**：拖动宽度 `math.Round` 后持久化（Web `Math.round`）；窄窗口把显示宽度压到「页面宽 − 1 − 420」，
  保存的宽度不变，窗口变宽后自动恢复（等价原 Splitter 的 clamp）。

## 5. 文件级改动

- 新增 `desktop/ui/divider.go`：`dividerState`、`dividerSpec`、`Model.paneDivider`、
  `sideDisplayWidth` / `sideColumnWidth` / `rightDisplayWidth` / `sideMaxWidth` / `rightMaxWidth`、`clampPaneWidth`。
- `desktop/ui/sidebar.go`：`sidebarView` 去掉 Splitter 记账、改用 `sideDisplayWidth` + `paneDivider`；
  `sidebarCapsule` 用 `sidebarRailWidth` 常量。
- `desktop/ui/rightpanel.go`：删 `syncRightSplit` / `rightDividerWidth`；`rightPanelView` 改用 `paneDivider` +
  `Width(rightDisplayWidth)`。
- `desktop/ui/shell.go`：`conversationColumn` 恒 `Width(0).Grow(1)`。
- `desktop/ui/model.go`：字段替换。
- 新增 `desktop/ui/divider_test.go`。

## 6. 验收标准

1. `TestPaneDividersAreOnePixelHairlines`：左缝 = 1px `borderSoft()`、右缝 = 1px `theme.Border`，整高；
   抓取 hit 为 7px 居中（`x = w-3`，`w = 7`）。
2. `TestPaneDividerHoverAndDragStayHairline`：悬停、按下、拖动中（含指针离开抓取条）缝隙仍只有 1px 同色细线，
   缝附近不出现 `Ring`/`Primary` 蓝色或 3px 宽的矩形。
3. `TestSidebarDividerDragResizesAndPersists`：从抓取条左缘（细线左 2px）按下拖 +40 → `Local.SidebarWidth` = 328
   并持久化；松开后返回「已列化」；拖回超下限钳到 240、超上限钳到 `page-1-420`。
4. `TestRightDividerDragResizesPanel`：右栏分隔线向左拖 30 → 右栏宽 330（`Local.RightPanelWidth`），
   面板左缘 = `width - 330`；超上限钳到 `span-1-420`、超下限 280。
5. `TestPaneDividerDoubleClickResetsAndKeyboardSteps`：双击左缝恢复 288、右缝恢复 300；
   聚焦后 →/← 每次 ±16、Home 恢复默认。
6. `TestPaneDividerFocusRing`：键盘聚焦（Tab）后分隔线处出现 `Ring` 半透明焦点环，鼠标点击聚焦不出现。
7. 既有测试全绿，尤其 `TestSidebarSplitterResetsOnDoubleClick`、`scrollbar_test.go` 的右栏几何断言；
   `cd desktop && gofmt -l . && go vet ./... && go test ./... && go tool viva vet` 通过。
