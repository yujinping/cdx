# CDX Rune UI：交通灯标准位置与左/右栏开关

> 状态：**已批准（2026-12-20 用户「批准」）** · 分支 `feat/cdx-rune-ui` · 2026-12-20
> 关联：`docs/superpowers/specs/2026-12-20-rune-ui-toolbar-titlebar.md`
> （本 spec 取代其中「工具条底部 `toolbar-inspector`」与 `Chrome.traffic_lights: Some((16, 25))` 两项）

## 1. 现象（用户反馈）

1. 左上角原生窗口按钮（关闭 / 最小化 / 缩放·全屏）离左上角边距不是标准的。
   根因：`main.rs` 沿用了 Rune 示例的 `Chrome { traffic_lights: Some((16.0, 25.0)) }`，把关闭按钮
   硬编码在 (16, 25)；macOS 标准由 AppKit 摆放（顶部/左侧边距随系统版本与外观变化，约 7–9pt），
   不应写死坐标。
2. 左下角工具条底部的 `toolbar-inspector`（`PANEL_RIGHT` 图标，「显示/隐藏右栏」）位置与目标都不对：
   底部这个位置应是**左栏**开关，且应放在**顶栏**。
3. 右栏开关应在右侧顶部（顶栏右端现有 `inspector-toggle`）；右栏头部只保留关闭按钮。

## 2. 方案

### 2.1 交通灯改回系统标准位置

- `main.rs` 改为 `Chrome { full_size_content: true, traffic_lights: None, drag_regions: true }`。
- `traffic_lights: None` = 不调用 `traffic_lights::place`，交给 AppKit 默认摆放：
  不写死 x/y，macOS 12/26 各自使用系统标准边距与按钮尺寸。
- 抽出 `fn chrome() -> Chrome`，便于单测断言配置。
- 工具条与侧栏顶部的 40px 安全区保留；交通灯（headless 模拟为 y 6–20）与 y ≥ 40 的图标不再重叠。

### 2.2 顶栏：左栏开关 + 右栏开关

- `topbar.rs` 左端（标题之前）新增 `sidebar-toggle`：新增 `PANEL_LEFT` 图标（`PANEL_RIGHT` 的镜像，
  16pt 网格 / 1.1 描边），label「显示/隐藏左栏」，点击切换 `State.sidebar_open`。
- `topbar.rs` 右端保留 `inspector-toggle`（`PANEL_RIGHT`，`显示/隐藏右栏  ⌘I`），继续切换 `inspector_open`。
- `inspector-header` 的 `inspector-close`（×）保持不变，只负责关闭右栏。
- 两处按钮都位于 `topbar` 的 `.window_drag()` 区域内，按 Rune 语义保留自身点击。

### 2.3 工具条底部

- 删除 `toolbar-inspector`；底部组只保留 `toolbar-theme`（主题切换），上方细线与底部留白保留。

### 2.4 左栏折叠状态

- `State` 新增 `pub sidebar_open: bool`（默认 `true`）。
- `view/shell.rs`：`sidebar_open == false` 时不渲染 `sidebar` / `sidebar-rail` 列及其右侧 `vline`；
  工具条、主栏（含顶栏）、检查器与断点规则不变（检查器显示仍只看 `inspector_open && w >= MEDIUM`）。
- `sidebar_open == true` 时行为不变：`w >= WIDE (1128)` 完整侧栏，否则 56px 图标轨。
- 搜索联动：`⌘K`（`main.rs on_key`）与工具条 `toolbar-search` 在聚焦搜索前先置 `sidebar_open = true`，
  否则侧栏隐藏时搜索框不在元素树中；`rail-search` 仅在轨道可见时存在，无需改。
- 不持久化 `sidebar_open`（重启后默认展开）。

## 3. 文件级改动

- `desktop-rune/crates/cdx-ui/src/main.rs`：`chrome()`、`traffic_lights: None`、`⌘K` 打开左栏
- `desktop-rune/crates/cdx-ui/src/state.rs`：新增 `sidebar_open`
- `desktop-rune/crates/cdx-ui/src/view/shell.rs`：按 `sidebar_open` 条件渲染左栏
- `desktop-rune/crates/cdx-ui/src/view/topbar.rs`：新增 `sidebar-toggle`
- `desktop-rune/crates/cdx-ui/src/view/toolbar.rs`：移除 `toolbar-inspector`，`toolbar-search` 打开左栏
- `desktop-rune/crates/cdx-ui/src/view/widgets.rs`：新增 `PANEL_LEFT`
- `desktop-rune/crates/cdx-ui/src/interaction_tests.rs`：下列测试
- 不改 contract / core / Rune pin / 打包流水线。

## 4. TDD 验收

1. `chrome_uses_native_traffic_light_placement`：`chrome().traffic_lights.is_none()`，
   且 `full_size_content == true`、`drag_regions == true`。
2. `topbar_left_toggle_hides_and_restores_the_left_pane`：1280 宽默认渲染 `sidebar`；
   点击 `sidebar-toggle` 后 `sidebar_open == false`，`sidebar` 与 `sidebar-rail` 均不存在，
   `toolbar` 与 `main` 仍在；再次点击恢复完整侧栏；点击不产生 `TitlebarAction`。
3. `left_pane_toggle_respects_the_narrow_rail`：1000 宽默认渲染 `sidebar-rail`；
   点击 `sidebar-toggle` 后轨道消失，再点恢复轨道。
4. `toolbar_only_keeps_theme_and_opens_the_sidebar_for_search`：`toolbar-inspector` 不存在、
   `toolbar-theme` 存在；折叠左栏后点击 `toolbar-search` → `sidebar_open == true` 且 `search.focused == true`。
5. `command_k_reopens_a_collapsed_sidebar`：折叠后触发 ⌘K → `sidebar_open == true`、`search.focused == true`，
   `tx.requested().focus()` 指向 `sidebar-search`。
6. `topbar_window_drag_keeps_buttons_clickable` 扩展覆盖 `sidebar-toggle`（点击不触发拖动/缩放）。
7. 既有 `cargo test --workspace` 全部通过；release 帧 p50 ≤ 12 ms；`--snap` 走查交通灯位置、
   顶栏左栏开关与右栏开关。

## 5. 非目标

- 不新增 ⌘B 等快捷键（本次只做按钮与 ⌘K 的必要联动）。
- 不持久化左栏开关，不做侧栏拖拽调宽。
- 不改工具条主组（会话 / 搜索 / 更改 / 文件 / 概览 / 添加工作区）与断点数值（1128 / 868）。
- 不改右栏头部关闭按钮样式，不改 traffic lights 的显示/隐藏或按钮尺寸。
