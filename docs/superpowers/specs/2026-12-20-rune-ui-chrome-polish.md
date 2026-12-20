# CDX Rune UI：窗口细节打磨（分割线 / 主题 / 图标 / 抽屉开关）

> 状态：**已实现（本地验收通过）** · 分支 `feat/cdx-rune-ui` · 2026-12-20
> 前置：`docs/superpowers/specs/2026-12-20-rune-ui-chrome-pane-toggles.md`

## 1. 用户反馈（6 条）

1. 左栏图标工具条（48px 竖条）右侧的分割线顶到了交通灯区域；应与工具条第一个图标对齐（从标题栏安全区下方开始）。
2. 左栏底部两条分割线（工具条底部细线、侧栏 footer 上方细线）高度不一致，应同一个高度。
3. 主题切换按钮重复：只保留工具条左下角的 `toolbar-theme`；删除侧栏 footer 的「深色/浅色」文字按钮（`theme-toggle`）与顶栏的 `theme-btn`。
4. `cdx-ui` 运行程序没有 Dock / Finder 图标；需要符合 Apple 标准的 macOS 应用图标（`public/icon-macos-1024.png`：1024 画布、824 内容、圆角 185.4、圆角外透明），并以 `.app` bundle 方式运行。
5. 顶栏右端的 `menu-btn`（`...`）移入右栏头部，替换掉 `inspector-close`（`×`）；关闭右栏改由顶栏 `inspector-toggle` 或 ⌘I 完成。
6. 顶栏左右抽屉开关（`sidebar-toggle`、`inspector-toggle`）应有 toggle 选中态（与工具条选中项一致的视觉反馈），而不只是点击切换。

## 2. 方案

### 2.1 工具条右侧分割线从标题栏下方开始

- `shell.rs` 中工具条与左栏之间的分割线改为「顶部留 40px（`TITLEBAR_H`）+ 余下高度画线」：
  用容器列：`el().w(1.0).h(40.0)` 占位 + `el().w(1.0).grow(1.0).fill(t.border_1)`，key `toolbar-divider`。
- 效果：分割线顶端 = `toolbar-titlebar-drag` 底部 = 工具条第一个图标按钮（`toolbar-sessions`）顶部（y = 40），不再进入交通灯区域。
- 只在工具条之后这一条分割线生效；侧栏与主栏之间的 `vline` 保持现状。

### 2.2 左栏底部两条分割线同高

- 现状：侧栏底部 `hline` + `footer`(40px) → 线在 `H - 41`；工具条底部 `hline` + `6` + `theme`(32) + `6` → 线在 `H - 45`。
- 改工具条底部上下留白 6 → 4：`hline` + `4` + `toolbar-theme`(32) + `4` = 线下方 40px，与侧栏 footer 40px 一致，两条线都在 `H - 41`。
- 给两条线加 key：`toolbar-footer-line`、`sidebar-footer-line`，供几何断言。

### 2.3 主题切换只留工具条左下角

- 删除 `topbar.rs` 的 `theme-btn`（连同 `SUN`/`MOON` 在该文件的 import）。
- 删除 `sidebar.rs` footer 的 `theme-toggle`（「深色/浅色」文字按钮）。
- `toolbar.rs` 的 `toolbar-theme` 不变，仍是唯一主题切换入口。

### 2.4 macOS 应用图标 + `.app` 运行

- 复用仓库已有的 Apple 标准 macOS 图标源 `public/icon-macos-1024.png`（1024×1024、hasAlpha、824 内容区、圆角 185.4、四角透明）。
- 新增 `desktop-rune/scripts/make-app-icon.sh`：用 `sips` 生成完整 `AppIcon.iconset`（16/32/128/256/512 的 @1x/@2x 共 10 张）再用 `iconutil -c icns` 输出到 `desktop-rune/crates/cdx-ui/assets/AppIcon.icns`；脚本可重复执行。
- 提交生成的 `desktop-rune/crates/cdx-ui/assets/AppIcon.icns`。
- `desktop-rune/crates/cdx-ui/Cargo.toml` 增加打包元数据：
  ```toml
  [package.metadata.rune.bundle]
  name = "cdx-ui"
  id = "top.yujinping.cdx.ui"
  icon = "assets/AppIcon.icns"
  category = "public.app-category.developer-tools"
  min_macos = "13.0"
  formats = ["app"]
  ```
- 运行方式（写入 `desktop-rune/README.md`）：在 `desktop-rune/` 执行 `rune bundle -p cdx-ui --format app`，产物 `target/bundle/cdx-ui.app`，`open target/bundle/cdx-ui.app`。
- **说明**：裸二进制（`cargo run -p cdx-ui`）在 Dock 只能显示通用可执行图标，这是 macOS 对未打包程序的限制；图标在 `.app` bundle 内生效。不改 `/Applications/cdx-desktop.app`（旧 mygo 壳），不复用其 bundle id（避免 LaunchServices 冲突）。

### 2.5 顶栏 `...` 移入右栏头部，替换 `×`

- `topbar.rs` 删除 `menu-btn`。
- `inspector.rs` 头部删除 `inspector-close`（`×`），在相同位置放 `inspector-menu`（`DOTS`，「更多」）；保留现有占位行为（切到 Overview tab + toast「更多菜单（Day 2）」），头部仍是拖拽区但按钮自身可点。
- 右栏关闭入口保留：顶栏 `inspector-toggle`、⌘I。
- 受影响的旧测试 `topbar_window_drag_keeps_buttons_clickable` 改为用 `inspector-toggle` 关闭右栏，并断言 `inspector-close` 不存在。

### 2.6 左/右抽屉开关的 toggle 选中态

- `widgets.rs` 新增 `toggle_icon_button(key, icon, label, selected, t, on_press)`：28×28 几何与 `icon_button` 相同；`selected == true` 时 `layer_2` 底 + `text_1` 图标（与 `toolbar_button` 选中态一致），false 时无底 + `text_2` 图标。
- `topbar.rs` 的 `sidebar-toggle` 用 `selected = s.sidebar_open`；
  `inspector-toggle` 用 `selected = s.inspector_open && w >= MEDIUM`（与右栏实际可见条件一致，需把窗口宽 `w` 传入 `topbar::build`）。
- `topbar_window_drag_keeps_buttons_clickable` 仍保证点击不触发拖拽。

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop-rune/crates/cdx-ui/src/view/shell.rs` | 工具条右分割线顶部留 40px；传 `w` 给 `topbar::build` |
| `desktop-rune/crates/cdx-ui/src/view/toolbar.rs` | 底部分割线留白 6→4，加 key `toolbar-footer-line` |
| `desktop-rune/crates/cdx-ui/src/view/sidebar.rs` | footer 删除 `theme-toggle`；底部分割线加 key `sidebar-footer-line` |
| `desktop-rune/crates/cdx-ui/src/view/topbar.rs` | 删除 `theme-btn` / `menu-btn`；两个抽屉按钮改 `toggle_icon_button` |
| `desktop-rune/crates/cdx-ui/src/view/inspector.rs` | 删除 `inspector-close`，加入 `inspector-menu`（`DOTS`） |
| `desktop-rune/crates/cdx-ui/src/view/widgets.rs` | 新增 `toggle_icon_button` |
| `desktop-rune/crates/cdx-ui/src/interaction_tests.rs` | 下列测试 |
| `desktop-rune/crates/cdx-ui/assets/AppIcon.icns`（新建） | 由 `public/icon-macos-1024.png` 生成 |
| `desktop-rune/scripts/make-app-icon.sh`（新建） | 可重复生成 `.icns` |
| `desktop-rune/crates/cdx-ui/Cargo.toml` | 增加 `[package.metadata.rune.bundle]` |
| `desktop-rune/README.md` | 说明 `rune bundle` 运行与图标 |

不改：contract / core / Rune pin / Go 版 `cdx-desktop.app` 与 CI 打包流水线。

## 4. TDD 验收

自动化（`cargo test --workspace`）：

1. `toolbar_divider_starts_below_the_titlebar`：`toolbar-divider` 存在，其 y 顶部等于 `toolbar-sessions` 顶部（40px 安全区下方）；折叠左栏后分割线仍在。
2. `left_footer_dividers_share_the_same_height`：1280 宽时 `toolbar-footer-line` 与 `sidebar-footer-line` 的 y 相等（±0.5px）。
3. `theme_switch_lives_only_in_the_toolbar`：`theme-btn`、`theme-toggle` 均不存在；`toolbar-theme` 存在且点击可在深浅间切换。
4. `topbar_more_moves_into_the_inspector_header`：`menu-btn`、`inspector-close` 不存在；`inspector-menu` 在 `inspector-header` 内、点击不产生 `TitlebarAction`，触发既有的「更多」占位行为；收起右栏后 `inspector-menu` 也不存在。
5. `drawer_toggles_show_their_state`：`sidebar-toggle` 在 `sidebar_open == true` 时有 `layer_2` 底、点一下后消失、再点恢复；`inspector-toggle` 同理；700 宽下右栏不可见时 `inspector-toggle` 无选中底。
6. `app_icon_asset_is_a_valid_icns`：`crates/cdx-ui/assets/AppIcon.icns` 存在，文件头为 `icns`，非空。
7. 既有交互测试（含更新后的 `topbar_window_drag_keeps_buttons_clickable`）全部通过。

手动/命令验收：

1. `cd desktop-rune && rune bundle -p cdx-ui --format app` 成功；`target/bundle/cdx-ui.app/Contents/Resources/AppIcon.icns` 存在；`Info.plist` 的 `CFBundleIconFile` 为 `AppIcon.icns`、`CFBundleIdentifier` 为 `top.yujinping.cdx.ui`。
2. `sips -g pixelWidth -g pixelHeight target/bundle/cdx-ui.app/Contents/Resources/AppIcon.icns` 为 1024×1024，`hasAlpha: yes`。
3. `open target/bundle/cdx-ui.app` 后 Dock / Cmd-Tab 显示标准圆角图标，与系统应用大小一致。
4. `--snap` 走查：分割线不再顶到交通灯、底部两线同高、顶栏无主题/更多按钮、右栏头部为 `...`、抽屉开关有选中底。

## 5. 非目标

- 不改 `tab`、断点数值（1128 / 868）与右栏宽度。
- 不新增「更多」菜单真实功能（保持现有占位）。
- 不调整交通灯摆放（沿用 AppKit 默认）。
- 不做 GitHub Release / CI 的 `rune bundle` 流水线（另立 spec）。

## 6. 验收记录（2026-12-20）

- TDD：新增/调整的 7 个测试先失败，实现后转绿；`cargo test --workspace` 全部通过（contract 6 + core 8 + ui 31）。
- `rune bundle -p cdx-ui --format app` 通过：产物 `desktop-rune/target/bundle/cdx-ui.app`，
  `Info.plist` 中 `CFBundleIconFile = AppIcon.icns`、`CFBundleIdentifier = top.yujinping.cdx.ui`，
  `Resources/AppIcon.icns` 1024×1024、`hasAlpha: yes`。
- `--snap` 走查（1280×800）：工具条右分割线与第一个图标顶部对齐；工具条与侧栏底部两条分割线同高；
  顶栏无主题/更多按钮；右栏头部为 `...`；左右抽屉开关有选中底。
