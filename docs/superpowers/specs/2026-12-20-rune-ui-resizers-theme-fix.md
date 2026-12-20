# CDX Rune UI：浅色分割线残留 / 左右栏 resizer / 首次主题切换

> 状态：**已实现（本地验收通过）** · 分支 `feat/cdx-rune-ui` · 2026-12-20
> 前置：`docs/superpowers/specs/2026-12-20-rune-ui-chrome-polish.md`

## 1. 现象与根因

1. **浅色模式下，工具条右侧分割线有一段白色顶到交通灯**
   - 上一轮把 `toolbar-divider` 分成「顶部 40px 占位 + y≥40 的 1px 线」。占位元素没有自己的填充，
     透出父级 `bg_base`（浅色 = `#FFFFFF`），而两侧是 `bg_sidebar`（`#F9FAFB`）。
   - 实测 `/tmp/cdx-light.png` 像素：`(48, 0..39)` 为 `(255,255,255)`，`(48, 40..)` 为 `border_1 (245,245,245)`；
     浅色下这段纯白 1px 看起来就是一条顶到交通灯的线（深色下两种底色接近，不明显）。
2. **左/右栏抽屉缺少 resizer**：左栏固定 264px（窄窗 rail 56px）、右栏固定 304px，均不可拖拽调宽。
3. **首次点击主题切换不生效**：`toolbar-theme` 的 `on_press` 写死
   `let cur = s.theme_override.unwrap_or(false)`；系统为深色时 `theme_override == None` 实际显示深色，
   首次点击却写入 `Some(true)`（仍是深色），要点第二次才变浅色。
   （实色根因：`shell.rs` 用 `theme_override.unwrap_or(cx.system_dark())` 求当前主题，按钮却按 `false` 求。）

## 2. 方案

### 2.1 浅色分割线：40px 占位与侧栏底色一致

- `shell.rs` 的 `toolbar_divider`：顶部 40px 占位元素加 `.fill(t.bg_sidebar)`（key `toolbar-divider-cap`）。
- 效果：y < 40 时与两侧 `bg_sidebar` 同色（无缝，不出现白线）；y ≥ 40 仍是 1px `border_1` 分割线，
  起点与第一个工具条图标对齐。深/浅色都成立。

### 2.2 左/右栏 resizer

新增两个可拖拽调宽的手柄（复用当前分割线位置，宽度 6px 命中区 + 居中 1px 线）：

| 手柄 | key | 位置 | 可见条件 |
| --- | --- | --- | --- |
| 左栏 | `sidebar-resizer` | 侧栏与主栏之间 | `sidebar_open && w >= WIDE`（rail 不显示） |
| 右栏 | `inspector-resizer` | 主栏与检查器之间 | `inspector_open && w >= MEDIUM` |

- 外观：6px 宽、满高、`role("separator")`、label「调整左栏宽度 / 调整右栏宽度」；
  内部居中 1px `border_1` 竖线，命中区 `.hover(t.hover).press(t.active)`、`.cursor(Cursor::ResizeEw)`。
- 行为：`.on_drag(|s, d, _| ...)`，`Phase::Down` 把起始宽度存入 `d.data`；
  `Move/Up` 用 `d.dx`（指针总位移，不受元素自身移动影响）算新宽度：
  - 左栏：`sidebar_width = (start + d.dx).clamp(200.0, 360.0)`（默认 264）。
  - 右栏：`inspector_width = (start - d.dx).clamp(240.0, 420.0)`（默认 304，向左拖变宽）。
- 双击手柄恢复默认宽度（`.on_double_press`）。
- `State` 新增 `pub sidebar_width: f32`（264）与 `pub inspector_width: f32`（304）；
  `sidebar::build` 用 `s.sidebar_width` 取代 const `SIDEBAR_W`；`inspector::build` 用 `s.inspector_width`
  取代 const `WIDTH`；rail 仍固定 56px。
- 渲染时钳制：主栏至少保留 320px（`MAIN_MIN`）；若窗口宽度不足，先把 inspector 压到 240，
  再把 sidebar 压到 200（不修改已存状态，只影响当帧渲染宽）。
- 无 resizer 时（rail / 折叠 / 窄窗隐藏右栏）仍渲染原 1px `vline`，布局不变。
- 不持久化宽度（重启回默认），与 `sidebar_open` 一致。

### 2.3 首次点击就切换主题

- `toolbar.rs`：在构建闭包前 `let dark = t.dark;`（`t` 已由 shell 按
  `theme_override.unwrap_or(cx.system_dark())` 解析），`on_press` 改为
  `s.theme_override = Some(!dark)`。
- 结果：系统深色（`None`）首次点击 → `Some(false)` 浅色；系统浅色（`None`）首次点击 → `Some(true)` 深色；
  之后每次点击都在当前实际主题上翻转。
- 其余主题按钮已删除（仅保留 `toolbar-theme`），无需同步改。

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop-rune/crates/cdx-ui/src/state.rs` | 新增 `sidebar_width` / `inspector_width`（默认 264 / 304） |
| `desktop-rune/crates/cdx-ui/src/view/shell.rs` | 分割线 40px 占位填 `bg_sidebar`；渲染左右 resizer；宽度钳制；常量（MIN/MAX/DEFAULT/MAIN_MIN） |
| `desktop-rune/crates/cdx-ui/src/view/sidebar.rs` | 宽度取 `s.sidebar_width`；删除固定 `SIDEBAR_W` |
| `desktop-rune/crates/cdx-ui/src/view/inspector.rs` | 宽度取 `s.inspector_width`；删除固定 `WIDTH` |
| `desktop-rune/crates/cdx-ui/src/view/toolbar.rs` | 主题切换用 `t.dark` 取反，修复首次点击 |
| `desktop-rune/crates/cdx-ui/src/interaction_tests.rs` | 下列测试；更新旧的首次主题断言 |

不改：contract / core / Rune pin / 打包元数据与图标 / 断点数值（1128 / 868）/ 工具条宽 48px / rail 56px。

## 4. TDD 验收

自动化（`cargo test --workspace`）：

1. `toolbar_divider_cap_matches_the_sidebar_in_light_mode`：`theme_override = Some(false)`，
   `toolbar-divider-cap` 的 fill == `tokens(false).bg_sidebar`，且 ≠ `tokens(false).bg_base`（不再露白）。
2. `sidebar_resizer_drags_and_clamps`：1280 宽，`sidebar-resizer` 存在；按下后向右拖 60 → `sidebar_width ≈ 324`
   且侧栏渲染宽同步；继续向左拖到下限 → 200；向右拖到上限 → 360；拖拽全程 `TitlebarAction == None`。
3. `inspector_resizer_drags_and_clamps`：1280 宽，`inspector-resizer` 存在；向左拖 60 → `inspector_width ≈ 364`；
   下限 240、上限 420；右栏渲染宽同步。
4. `resizers_follow_pane_visibility`：折叠左栏后无 `sidebar-resizer`；1000 宽（rail）无 `sidebar-resizer`；
   700 宽（右栏隐藏）无 `inspector-resizer`；关闭右栏后无 `inspector-resizer`。
5. `resizer_double_click_resets_default_width`：拖改宽度后双击 resizer 恢复 264 / 304。
6. `first_theme_click_switches_from_the_system_theme`：
   - 系统深色（`Env::new(true, _)`）且 `theme_override == None`：第一次点 `toolbar-theme` → `Some(false)`，再点 → `Some(true)`。
   - 系统浅色（`Env::new(false, _)`）：第一次点 → `Some(true)`，再点 → `Some(false)`。
   - 更新 `toolbar_actions_drive_existing_views` 中原「深色系统首次点击 → Some(true)」的旧断言（旧契约 bug）。
7. 既有测试全部通过（含断点、拖拽区、`--snap` 场景）。

手动/命令验收：

1. `RUNE_CPU_FIRST=only ./target/release/cdx-ui --snap /tmp/light.png --scene light --size 1280x800 --scale 1`：
   x=48 在 y<40 与 `bg_sidebar` 同色，无白色段。
2. 浅/深色 `--snap` 走查：左右 resizer 位于原分割线处（6px 命中区 + 1px 线），布局不变。
3. 真窗口（`cdx-ui.app` 或 `cargo run --release -p cdx-ui`）：拖左右 resizer 改宽度、双击回默认、
   窗口缩窄时主栏不被压没；深色系统下第一次点左下角主题按钮即切浅色。

## 5. 非目标

- 不做 resizer 宽度持久化。
- 不为 rail（56px 图标轨）提供拖拽。
- 不改右栏 tab / 头部按钮、工具条按钮、图标包。
- 不改 Go 版 `cdx-desktop.app` 与发布流水线。

## 6. 验收记录（2026-12-20）

- TDD：新增 6 个测试（`toolbar_divider_cap_matches_the_sidebar_in_light_mode`、`sidebar_resizer_drags_and_clamps`、
  `inspector_resizer_drags_and_clamps`、`resizers_follow_pane_visibility`、`resizer_double_click_resets_default_width`、
  `first_theme_click_switches_from_the_system_theme`），先红后绿；同时更新旧的首次主题断言
  （`toolbar_actions_drive_existing_views`、`theme_switch_lives_only_in_the_toolbar`）。
- `cargo test --workspace` 全部通过（cdx-ui 37 passed / 0 failed）。
- `cargo build --release -p cdx-ui --features tooling` 通过。
- `--snap` 走查（1280×800，`--scene light`）：x=48 在 y<40 为 `bg_sidebar (249,250,251)`（无白色段），
  y≥40 为 `border_1 (245,245,245)`；左 resizer 1px 线在 x=316（6px 命中区 313..319）。
  深色场景同样正确（y<40 = 27,27,28；y≥40 = 35,35,37），右 resizer 1px 线在 x=973。
- 备注：Rune 对声明式宽度变化有隐式缓动（约 0.3s），`resizer_double_click_resets_default_width`
  在设置初始宽度后调用 `settle_all()` 让抽屉先落位再双击，拖拽路径本身仍为即时跟随。
