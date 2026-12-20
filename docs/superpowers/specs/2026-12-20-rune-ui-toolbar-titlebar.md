# CDX Rune UI：左侧工具条与标题栏双击缩放

> 状态：**已批准（2026-12-20 用户「批准」）** · 分支 `feat/cdx-rune-ui` · 2026-12-20
> 关联：`docs/superpowers/specs/2026-12-20-cdx-rune-native.md`、`docs/superpowers/specs/2026-12-20-rune-ui-perf-profile.md`

## 1. 目标

参考用户提供的 Orca 截图，在 CDX 原生桌面端补两个窗口级能力：

1. 最左侧增加一条窄竖向工具条：图标分组、选中态、hover/press 态、底部工具与细分割线，视觉比例与截图一致。
2. 顶部空白区域支持拖动窗口和鼠标双击缩放/最大化；点按工具条、顶栏按钮等可交互控件时不触发窗口拖动。

不新增业务页面，不改变现有会话、工作区与检查器的数据契约。

## 2. 现状与约束

- 当前外壳是 `sidebar | main | inspector` 三栏（`view/shell.rs`）；窗口 < 1080 时侧栏收成 56px 图标轨，
  < 820 时隐藏检查器。
- `main.rs` 已设置 `Chrome { full_size_content: true, traffic_lights: Some((16, 25)), drag_regions: true }`；
  Rune 只在标记了 `.window_drag()` 的区域响应窗口拖动与双击缩放，当前顶部留白和顶栏没有标记。
- 截图中的工具条是独立的 48–52px 竖向图标列，位于侧栏左侧、交通灯下方；选中项用圆角浅底，底部另有独立工具组。
- 约束：不改 Rune pin；不写裸色值/尺寸字面量（沿用 `theme.rs` 的 `Tokens` / `Radii`）；新图标沿用 16pt 网格、1.1 描边风格。

## 3. 方案比较

| 方案 | 说明 | 取舍 |
|---|---|---|
| A. 新增独立 `view/toolbar.rs`（**推荐**） | 外壳第一列渲染 48px 工具条，再是分隔线与现有侧栏 | 结构清晰；响应式与侧栏解耦；可复用小部件，改动最小 |
| B. 把工具条塞进 `sidebar.rs` | 侧栏内部再分一条竖列 | 窄窗口的 `sidebar::rail` 与工具条职责冲突，后续维护成本高 |
| C. 使用 macOS 原生 `NSToolbar` | 系统标题栏工具条 | Rune 未暴露该 API；视觉无法与 dsh token 统一，跨窗口/无边框内容区不一致 |

采用 A；双击缩放直接使用 Rune 已有 `.window_drag()`（系统标题栏语义），不手写 `toggle_maximized`。

## 4. 设计

### 4.1 外壳与响应式

```
row
├─ toolbar (48px, full height, bg_sidebar)
├─ vline
├─ sidebar (264px) 或 sidebar::rail (56px)
├─ vline
├─ main (grow, min_w 0)
├─ vline + inspector (304px，当 inspector_open && w >= MEDIUM)
```

- 工具条始终显示（最小窗口 680×520 下仍保留）。
- 为维持主内容可用宽度，把两个断点整体右移 48px：`WIDE: 1080 → 1128`、`MEDIUM: 820 → 868`。
  即 1280 宽仍是「工具条 + 完整侧栏 + 主栏 + 检查器」，700 宽仍是「工具条 + 侧栏图标轨 + 主栏」。
- 工具条顶部保留 40px 标题栏安全区（交通灯位置与侧栏顶部对齐）；图标从 `y = 40` 开始。
- 工具条与侧栏之间使用 `vline(t)` 细线；不使用阴影。

### 4.2 工具条内容

上部主组（32×32 图标按钮，垂直间距 4px，左右居中）：

| key | 图标 | 可访问名称 | 行为 | 选中态 |
|---|---|---|---|---|
| `toolbar-sessions` | 新增 `LAYERS` | 会话 | 关闭检查器（`inspector_open = false`），回到会话视图 | 检查器关闭或窗口过窄导致检查器隐藏时选中 |
| `toolbar-search` | `glyphs::SEARCH` | 搜索会话 | 与 `⌘K` 相同：聚焦侧栏搜索框 | 无 |
| `toolbar-changes` | 新增 `DIFF` | 更改 | 打开检查器并切到 `InspectorTab::Changes` | 检查器可见且当前为 Changes |
| `toolbar-files` | `glyphs::FILE_CODE` | 文件 | 打开检查器并切到 `InspectorTab::Files` | 检查器可见且当前为 Files |
| `toolbar-overview` | 新增 `GRID` | 概览 | 打开检查器并切到 `InspectorTab::Overview` | 检查器可见且当前为 Overview |
| `toolbar-add-workspace` | `glyphs::PLUS` | 添加工作区 | 打开 `DialogKind::AddWorkspace` | 无 |

底部组（用 `grow(1.0)` 推到底，上方 `hline` 细线分隔）：

| key | 图标 | 可访问名称 | 行为 |
|---|---|---|---|
| `toolbar-theme` | `SUN` / `MOON`（按当前主题） | 切换深浅主题 | 与现有主题切换逻辑一致 |
| `toolbar-inspector` | `PANEL_RIGHT` | 显示/隐藏检查器 | 切换 `inspector_open` |

选中态由视图状态派生，不新增 `State` 字段：`!s.inspector_open || w < MEDIUM` 时选中「会话」；
否则选中 `s.inspector_tab` 对应的工具条项。

窗口 `< MEDIUM` 时点击「更改 / 文件 / 概览」不改变状态，弹出 Toast「窗口太窄，请拉宽后打开检查器」，
避免出现无反馈的按钮。`toolbar-search` 在侧栏折叠为图标轨时沿用当前 `⌘K` 行为（设置 `search.focused`）。

### 4.3 视觉与交互

- 工具条背景 `t.bg_sidebar`；普通图标 `t.text_3`；hover 底 `t.hover`；press 底 `t.active`；选中底 `t.layer_2`、图标 `t.text_1`。
- 按钮 32×32、圆角 `Radii::SM`；图标 16px；hover/选中不改变布局尺寸。
- 每个按钮带 `role("button")`、`label(...)`、`help(...)`、`focusable(true)`，支持 Tab 焦点。
- 新增图标 `LAYERS`、`DIFF`、`GRID` 放在 `view/widgets.rs`，与现有 `DOTS`/`PANEL_RIGHT` 同规格；
  不引入图片资源。
- 工具条复用现有 `widgets` 风格；为选中态提供一个 `toolbar_button` 小助手，避免各按钮重复样式。

### 4.4 顶部拖动与双击最大化

- 给以下区域加 Rune `.window_drag()`：
  - `toolbar` 顶部 40px 安全区（key `toolbar-titlebar-drag`）；
  - `sidebar::build` 与 `sidebar::rail` 顶部 40px 安全区（key `sidebar-titlebar-drag` / `rail-titlebar-drag`）；
  - `topbar` 整行（非交互空白、标题文字、步骤点均可拖动；按钮、chip 等可交互子元素保持原点击行为）；
  - `inspector` 的 40–46px 头部空白（关闭按钮仍可点）。
- 双击按 Rune/系统语义处理：macOS 遵循「系统设置 → 桌面与程序坞 → 双击窗口标题栏以…」，默认是缩放（最大化/还原）；
  其他平台切换最大化。使用 `.window_drag()` 而不是只调用 `Tx::toggle_maximized()`，从而同时保留拖动与系统手势。
- `Chrome.drag_regions = true` 保持不变；不新增系统权限、不改窗口装饰模式。

## 5. 文件级改动

- 新增 `desktop-rune/crates/cdx-ui/src/view/toolbar.rs`
- 修改 `view/mod.rs`（挂载模块）
- 修改 `view/shell.rs`（工具条列、断点、分隔线）
- 修改 `view/sidebar.rs`（两处顶部安全区 `.window_drag()`）
- 修改 `view/topbar.rs`（整行 `.window_drag()`，不拦截按钮）
- 修改 `view/inspector.rs`（头部 `.window_drag()`，关闭按钮保留点击）
- 修改 `view/widgets.rs`（`LAYERS` / `DIFF` / `GRID` 图标与 `toolbar_button`）
- 修改 `interaction_tests.rs`（下列新增测试）
- 不改 `contract`、`core`、`main.rs` 的状态模型和 CLI。

## 6. TDD 验收

先补失败测试，再写实现：

1. `toolbar_actions_drive_existing_views`：默认检查器可见时「文件」为选中态；点击「会话」后 `inspector_open == false`；
   点击「更改」「概览」「文件」分别打开正确 tab；点击「添加工作区」打开对话框；主题按钮切换主题；检查器按钮切换显隐。
2. `toolbar_renders_at_all_breakpoints`：在 1280、1128、1000、868、700 宽度下 `toolbar` 均存在；
   1128 显示完整侧栏，1127 显示侧栏图标轨；868 显示检查器，867 隐藏检查器；工具条不挤出窗口。
3. `titlebar_empty_area_double_click_requests_zoom`：用 headless `Runtime` 在 `sidebar-titlebar-drag`
   中心连续两次 `pointer_down/up`（间隔小于双击阈值），断言 `rt.take_titlebar_action()` 为
   `Some(TitlebarAction::DoubleClick)`；按压一次并移动超过阈值断言 `Drag`。
4. `topbar_window_drag_keeps_buttons_clickable`：顶栏标记拖动后，点击 `inspector-toggle` 仍只切换检查器，
   不产生 `Drag` / `DoubleClick` 动作。
5. `narrow_window_inspector_toolbar_action_shows_toast`：700 宽点击 `toolbar-changes` 不强行显示检查器，
   出现「窗口太窄」Toast。
6. 既有 `cargo test --workspace` 全部通过；release 帧耗时 p50 保持 ≤ 12 ms。

## 7. 非目标

- 不新增通知、日历、任务、文档等业务模块；不改变工作区/会话筛选逻辑。
- 不把搜索框搬进工具条，不新增搜索浮层。
- 不改 traffic lights 位置、窗口圆角、主题 token、Rune pin 或 Cargo profile。
- 不实现双击顶部最大化以外的自定义拖拽区域。
