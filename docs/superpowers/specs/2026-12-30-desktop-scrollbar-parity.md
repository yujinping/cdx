# Desktop 滚动条与 Web UI 对齐

> 状态：**已批准 / 已实现** · 2026-12-30 · 分支 `refactor/kernel-viva`
>
> 一句话：Web UI 的滚动区都是常显的 12px 自定义滚动条（4px 圆角滑块）；Desktop 的 Viva
> `List` / `Scroll` 不声明就不画滚动条，侧栏工作区树等滚动区目前完全没有滚动条——本轮补齐。

## 1. 现状与证据

- Web `public/style.css:1729` 全局样式：
  - `::-webkit-scrollbar { width: 12px; height: 12px }`
  - `::-webkit-scrollbar-thumb { border-radius: 12px; border: 4px solid transparent; background-clip: content-box }`
  - 视觉上是 **4px 宽的圆角滑块、距右边缘 4px**；自定义 `::-webkit-scrollbar` 让 Chrome 用经典
    常显滚动条（不靠悬停才出现），颜色 `--scroll-thumb`（深色 `rgba(255,255,255,.16)` / 浅色
    `rgba(24,24,27,.16)`），悬停 `--scroll-thumb-hover` 变亮，轨道透明。
  - Web 里故意隐藏滚动条的只有 `.agent-tabs`、`.rail-track`（水平条），不属本轮范围。
- 真实窗口截图（1680×958）：Web 侧栏工作区树右缘可见 4px 圆角滑块
  （`/tmp/cdx-ui-parity-light-web-new.png`），Desktop 同位置没有（`/tmp/cdx-ui-parity-light-desktop-new.png`）。
- 原因：Viva 的 `vui.List` / `vui.Scroll` / `vui.Tree` 只有调用 `.Scrollbars()` / `.AlwaysScrollbars()`
  才绘制滚动条；`desktop/ui` 现有 9 处滚动容器（`sidebar.go` 的 List、`chat.go` 的 List、
  `rightpanel_view.go` 的文件树 Tree + 3 个 Scroll、`settingspanel.go`、`sidebar_extra.go`、
  `overlays.go`）没有一处声明。这是上一轮
  `2026-12-30-desktop-web-ui-parity.md` 的遗漏。

## 2. 目标与非目标

**目标**

1. Desktop 所有对应 Web 可滚动区域的容器显示与 Web 一致的**常显**滚动条：
   - 侧栏工作区树（`sidebar.go` 的 List）
   - 会话区消息列表（`chat.go` 的 List）
   - 右栏：文件树（`rightpanel_view.go` 的 Tree）、变更、文件预览（`rightpanel_view.go` 三个 Scroll）
   - 设置弹窗滚动区（`settingspanel.go`）
   - 「选择工作目录」的目录列表（`sidebar_extra.go` 的 addList）
   - 命令面板（`overlays.go` 的 Scroll）
2. 几何与 Web 对齐：轨道 12px、滑块 4px、距右边缘 4px、圆角、最小长度 18px；内容不溢出时不画；
   常显不依赖悬停；悬停/拖动时颜色加深（Viva 自带）。
3. 不改变任何滚动交互（滚轮、键盘、拖拽滑块、无限加载、列表行布局）。

**非目标**

- 不改 Web，不改 Viva 源码（只用其公开 API）。
- 不处理 Web 里故意隐藏滚动条的地方（`.agent-tabs`、`.rail-track`）。
- 不改内容宽度/内边距：Viva 的滚动条覆盖在滚动区右缘（不占布局），Web 的经典滚动条占 12px；
  上一轮截图里两侧的计数/时间列已对齐，本轮不为此改 padding。

## 3. 行为

1. `PageConfig()` 设全局滚动条几何，让所有声明了滚动条的容器统一：
   - `ScrollbarSize: 12`
   - `BarStyle: components.ScrollBarStyle{Inset: 4}`
   Viva 在 `AlwaysScrollbars` 下走 hover 几何，但显式 `ScrollbarSize` 优先；`Inset 4` 使滑块宽
   = 12 − 2×4 = 4px、距右边缘 4px，与 Web 一致。
2. 上述 9 个容器统一加 `.AlwaysScrollbars()`（用一个小的 helper 或逐个调用）。Viva 只在内容溢出时
   绘制，所以没有溢出的区域不会出现空轨道。
3. 滑块颜色沿用 Viva 主题：常态 `theme.Border`、悬停 `MutedForeground`（不新增 token）。

## 4. Ruling

- **Ruling 1**：只用 Viva 公开 API（`AlwaysScrollbars`、`PageConfig.ScrollbarSize`、`BarStyle`），
  不改 vendor / 升级 Viva。
- **Ruling 2**：常显用 `AlwaysScrollbars()` 而不是 `Scrollbars()`——Web 的自定义
  `::-webkit-scrollbar` 是常显经典滚动条。
- **Ruling 3**：几何取 12 / 4 / 4（轨道 12px、Inset 4、MinThumb 用 Viva 默认 18），对齐 Web。
- **Ruling 4**（已撤销）：滚动条覆盖在滚动区右缘（Viva 行为），不预留宽度、不改现有 padding；按真实截图核对
  计数/时间列不被遮挡。**2026-12-30 撤销**：真实截图证明横向文字会顶进 12px 轨道、被 4px 滑块压住，
  改由 `2026-12-30-desktop-scrollbar-content-gutter.md` 给 9 个滚动容器加 `.PadRight(12)` 槽位。
- **Ruling 5**：颜色用主题默认（Border / 悬停 MutedForeground），与 Web `--scroll-thumb` 存在轻微
  色差（#e4e4e7 vs 约 #dadadd），不为 1–2% 色差改主题。
- **Ruling 6**：范围限定上列容器，其余未列出的滚动区（如下拉菜单）不在本轮。
- **Ruling 7**：右栏文件树是 `vui.Tree`（不是 `Scroll`），它同样是 Viva 的滚动区，按目标 1
  一并加 `.AlwaysScrollbars()`，故实际为 9 处容器。
- **Ruling 8**：侧栏树要像 Web 一样把滚动条贴在侧栏右边线上（Web `.ws-tree` 用
  `margin: 0 -12px 0 -4px; padding: 0 4px 6px` 抵消 `#sidebar` 的 12px 内边距）。Desktop 把
  侧栏列的 `PadSides(10,12,10,12)` 拆开：品牌/新对话/工具栏/搜索与页脚各自保留 12px 内边距，
  列表全宽、由列表行自己保留左 12 / 右 4 的内边距（行内容位置不变）。
- **Ruling 9**：`Snapshot().Hits` 里滚动条的 hit 覆盖整个 12px 轨道（`paintScrollbar` 用 track
  调 `HitWithOptions`），不是 4px 滑块。测试因此断言 hit 宽 12、右缘贴滚动区右缘，再用
  `Snapshot().Primitives` 里轨道内的 4px 圆角矩形断言滑块几何（宽 4、左缘 = 轨道 X + 4）。

## 5. 实现结构

- `desktop/ui/model.go`：`PageConfig()` 增加 `ScrollbarSize: 12`、`BarStyle: components.ScrollBarStyle{Inset: 4}`。
- `desktop/ui/sidebar.go`、`chat.go`、`rightpanel_view.go`、`settingspanel.go`、`sidebar_extra.go`、
  `overlays.go`：对应容器加 `.AlwaysScrollbars()`。
- `desktop/ui/scrollbar_test.go`：用 `vapp.Snapshot.Hits` 里 label 为 `Vertical scrollbar` 的条目断言
  存在性与几何（轨道宽 12、贴滚动区右缘；Primitives 里滑块宽 4、inset 4）。

## 6. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/model.go` | `PageConfig` 设 `ScrollbarSize` / `BarStyle` |
| `desktop/ui/sidebar.go` | 侧栏树 List 加 `AlwaysScrollbars()` |
| `desktop/ui/chat.go` | 会话消息 List 加 `AlwaysScrollbars()` |
| `desktop/ui/rightpanel_view.go` | 右栏 3 处 Scroll + 文件树 Tree 加 `AlwaysScrollbars()`（共 4 处） |
| `desktop/ui/settingspanel.go` | 设置滚动区加 `AlwaysScrollbars()` |
| `desktop/ui/sidebar_extra.go` | 目录选择器 List 加 `AlwaysScrollbars()` |
| `desktop/ui/overlays.go` | 命令面板 Scroll 加 `AlwaysScrollbars()` |
| `desktop/ui/*_test.go` | 滚动条存在性/几何断言 |
| 本 spec | 实现后补「验收记录」 |

不动 `public/`、`internal/`、`cmd/`、`go.mod`、`AGENTS.md`、发布文件。

## 7. 测试计划（先写失败测试）

1. `TestSidebarTreeShowsScrollbar`：多工作区 + 多会话 → 打开 driver → `Snapshot().Hits` 存在
   label `Vertical scrollbar`，`Bounds.Width == 12`，`Bounds.X+Bounds.Width` 等于侧栏右缘；
   Primitive 里 4px 滑块左缘 = 轨道 X + 4。
2. `TestScrollAreasHaveScrollbars` 表驱动：会话区（多消息）、设置弹窗、目录选择器（35 个目录）、
   右栏文件树、命令面板，均断言有 `Vertical scrollbar` hit。
3. 内容不溢出（极少会话/无目录）时不存在滚动条 hit。
4. 回归：`cd desktop && go test ./...`、根 `go test ./...`、`go vet ./...`、`node --test public/*.test.mjs`。

## 8. 验收标准

1. Orca 真实窗口截图（浅色与深色）：Web 与 Desktop 侧栏右缘都有 4px 圆角滑块，位置一致；
   Desktop 的计数/时间列不被滚动条遮挡。
2. 会话区、右栏文件树、设置页、目录选择器（1280×800、35 个目录）真实截图里滚动条可见、列表不溢出。
3. 无溢出时无滚动条。
4. 自动化测试通过；构建并安装 Desktop app 与 dmg；未获确认前不提交、不推送。

## 9. 验收记录

2026-12-30 实现并验证（分支 `refactor/kernel-viva`，`v0.16.19`）：

1. `cd desktop && go test ./...` 通过（仅既有无关 e2e `TestFILES01` 失败，干净 `bfe3b33` 同样失败）；
   根 `go test ./...`、`go vet ./...`、`node --test public/*.test.mjs`（499）通过。
2. Orca 真实窗口截图 1680×958（浅色）：
   - Desktop 溢出侧栏：`/tmp/cdx-parity3-light-desktop-overflow.png`，滑块像素列 560–567（2x），
     即 4px 宽、距右缘 4px、轨道 12px 贴 288 边；
   - Web 同屏：`/tmp/cdx-parity3-light-web.png`，滑块 558–565（2x），两侧差 ≤1px（Web 有 1px
     `border-right`）。
   - Desktop 右栏文件树：`/tmp/cdx-parity3-desktop-rightpanel.png`，滚动条可见；
   - Desktop 设置弹窗：`/tmp/cdx-parity3-desktop-settings.png`，滚动条可见；
   - Desktop 选择工作目录：`/tmp/cdx-parity3-desktop-adddir.png`，滚动条可见。
3. 无溢出时无滚动条 hit：`TestScrollbarHiddenWithoutOverflow` 通过。
4. 已用 `VERSION=0.16.19 ./desktop/package-dmg.sh` 构建并安装到 `/Applications/cdx-desktop.app`，
   内嵌 `cdx` 与 `cdx --version` 均为 0.16.19。未提交、未推送。
