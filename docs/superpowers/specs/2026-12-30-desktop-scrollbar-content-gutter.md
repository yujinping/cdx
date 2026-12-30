# Desktop 滚动区内容为滚动条预留 12px 槽位

> 状态：**已批准 · 已实现** · 2026-12-30 · 分支 `refactor/kernel-viva`
>
> 一句话：上一轮给 9 个滚动区加了常显滚动条，但 Viva 的滚动条是覆盖式画在滚动区右缘，
> 内容仍按全宽排版，横向文字会顶进 12px 轨道、被 4px 滑块压住；本轮让滚动内容右侧让出
> 12px 槽位，对齐 Web 经典滚动条占位的布局。

## 1. 现状与证据

- 真实截图 `/tmp/cdx-parity3-desktop-settings.png`（3360×1916，2x）：设置弹窗「常规」页右侧
  说明文字（「默认开启：思考、命令、文件改动、工具调用合并成一行……运行中跟随当前步骤」）
  一直画到弹窗内缘，最后几个字落在 12px 轨道里、被 4px 滑块压住（放大图
  `/tmp/crop-settings-right.png`）。
- 根因：
  - Viva `ui/scrollbars_paint.go` 的 `paintScrollbars` 用 `bounds := n.Rect` 画轨道（贴节点
    矩形右缘、宽 12），滑块 inset 4 → 轨道带盖住最右 12px，4px 圆角滑块落在 4–8px 处。
  - Viva 布局（`base/layout.go` 的 `solve`）给子节点排版的可用宽 = `rect − insets`，滚动条
    不占布局宽 → 内容一直排到节点右缘，与轨道/滑块重叠。
  - Web 是经典滚动条：全局 `::-webkit-scrollbar { width: 12px }`（`public/style.css:1729`）
    占用布局，`overflow-y: auto` 的容器内容宽自动少 12px，文字从不进入滚动条区域。
  - 上一轮 spec `2026-12-30-desktop-scrollbar-parity.md` 的 Ruling 4 选了「滚动条覆盖在滚动
    区右缘，不预留宽度」；当时只核对了滑块位置，没检查内容是否顶进轨道——这是本轮要修的。
- 同样受影响的容器（上一轮的 9 个滚动区）：设置弹窗、选择工作目录、命令面板三个对话框，
  以及侧栏工作区树、会话消息列表、右栏文件树 / 变更 / 文件预览 / 源码。

## 2. 目标与非目标

**目标**

1. 9 个滚动区的滚动内容（文字、行、可点击行盒）右缘停在滚动条轨道左缘，不再画进 12px 轨道、
   不被滑块压住。
2. 滚动条几何不变：12px 轨道贴滚动区右缘、4px 滑块 inset 4 圆角、常显、无溢出时不画。
3. 对齐 Web 的占位效果：Web 内容宽 = 容器宽 − 12（滚动条）− 自身 padding；Desktop 用同一算法。
4. 不改滚动交互（滚轮、键盘、拖拽、跟随、虚拟化）、行高、既有内边距。

**非目标**

- 不改 Web，不改 Viva 源码/版本。
- 不改非滚动区域的留白；不重做 9 个以外的浮层（下拉菜单等 Viva 内部滚动）。
- 不处理 diff / 代码块内部的自带横向滚动。

## 3. 行为

1. 在 9 个滚动容器的盒子上加 `.PadRight(12)`（与 `PageConfig.ScrollbarSize` 相同的 12），
   包内定义一个常量（如 `scrollbarGutter = 12`）供 9 处共用：
   - Viva 布局给子节点的可用宽 = `rect − insets`，所以内容右缘 = 节点右缘 − 12 = 轨道左缘；
   - 轨道仍画在节点矩形右缘（`bounds := n.Rect`），落在这 12px padding 槽里，位置不变。
2. 既有内边距 / 行内边距全部保留，只叠加这 12px 槽位：
   - 侧栏树：列表行 `PadLeft(12).PadRight(4)` 不变；加槽位后行内容右缘距侧栏右缘 16，
     等于 Web `.ws-tree { padding: 0 4px }` + 12px 滚动条。
   - 会话消息：外层列 `PadSides(22, chatRailInset, 8, chatRailInset)` 与行 `MaxWidth(1040)`
     居中不变；加槽位后居中列宽与 Web `#messages` 减 12px 滚动条一致。
   - 设置弹窗、命令面板、目录选择器：既有 padding 不改；内容右缘距滚动区右缘 = 12 + 既有
     右 padding。
   - 右栏文件树 Tree、变更、文件预览、源码 4 处：加槽位，行内边距不改。
3. 无溢出时同样保留 12px 槽位（Viva 没有「仅溢出时占位」的公开 API；动态切换会让滚动内容
   宽度随高度抖动）。
4. 滚动条轨道 / 滑块几何与位置与上一轮完全一致。

## 4. Ruling

- **Ruling 1**：用滚动容器上的 `PadRight(12)` 预留槽位（Viva 把 padding 算进内容盒，轨道按
  `n.Rect` 画，两者叠加正好留出轨道宽），不改 Viva、不包新组件。
- **Ruling 2**：槽位恒为 12px（= 轨道宽），不随是否溢出切换。Web 无滚动条时内容多 12px 宽，
  Desktop 统一少 12px；按最保守解释接受，避免滚动内容宽度随滚动条出现/消失抖动。
- **Ruling 3**：不改各滚动区既有 padding 数值，槽位叠加在其上。
- **Ruling 4**：撤销上一轮 `2026-12-30-desktop-scrollbar-parity.md` 的 Ruling 4（「滚动条覆盖
  在滚动区右缘，不预留宽度」）——截图证明文字被压住，不成立。
- **Ruling 5**：范围仍限上一轮那 9 个滚动容器；vui 自己管理的下拉 / 菜单滚动不在本轮。

## 5. 实现结构

- `desktop/ui/model.go`：新增 12px 槽位常量。
- 9 个滚动容器在 `.AlwaysScrollbars()` 旁加 `.PadRight(...)`：
  - `desktop/ui/sidebar.go`（工作区树 List）
  - `desktop/ui/chat.go`（消息 List）
  - `desktop/ui/rightpanel_view.go`（文件树 Tree、变更 Scroll、文件预览 Scroll、源码 Scroll）
  - `desktop/ui/settingspanel.go`（设置滚动区）
  - `desktop/ui/sidebar_extra.go`（目录列表）
  - `desktop/ui/overlays.go`（命令面板 Scroll）
- `desktop/ui/scrollbar_test.go`：新增内容不进入轨道槽位的断言，并检查现有几何断言。

## 6. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/model.go` | 新增 12px 槽位常量 |
| `desktop/ui/sidebar.go` | 侧栏树 List 加 `PadRight(12)` |
| `desktop/ui/chat.go` | 消息 List 加 `PadRight(12)` |
| `desktop/ui/rightpanel_view.go` | 文件树 Tree + 3 个 Scroll 加 `PadRight(12)`（4 处） |
| `desktop/ui/settingspanel.go` | 设置滚动区加 `PadRight(12)` |
| `desktop/ui/sidebar_extra.go` | 目录列表加 `PadRight(12)` |
| `desktop/ui/overlays.go` | 命令面板 Scroll 加 `PadRight(12)` |
| `desktop/ui/scrollbar_test.go` | 内容不进入轨道槽位的断言 |
| `docs/superpowers/specs/2026-12-30-desktop-scrollbar-parity.md` | 撤销 Ruling 4，指向本 spec |
| 本 spec | 实现后补「验收记录」 |

不动 `public/`、`internal/`、`cmd/`、`go.mod`、`AGENTS.md`、发布文件。

## 7. 测试计划（先写失败测试）

1. `TestScrollbarContentStaysOutOfTrack`（表驱动，覆盖 9 个滚动区）：对每个有溢出的滚动区找到
   `Vertical scrollbar` hit（宽 12 的轨道），断言该滚动区内所有 `Snapshot.Texts`（或行 hit）
   的右缘 ≤ 轨道左缘 + 1（容差 1px）；改前设置弹窗 / 目录列表等会越界，先失败。同时断言轨道
   几何不变（宽 12、贴容器右缘、滑块 4px、inset 4）。
2. 侧栏：行 hit 右缘 = 轨道左缘（= 侧栏宽 − 12），行高与文字左缘不变。
3. 设置弹窗：说明文字不再进入 12px 轨道；对话框内其它元素位置不变。
4. 无溢出时不画滚动条（沿用现有 `TestScrollbarHiddenWithoutOverflow`）。
5. 回归：`cd desktop && go test ./...`（`TestFILES01` 为既有无关失败）、根 `go test ./...`、
   `go vet ./...`、`node --test public/*.test.mjs`。

## 8. 验收标准

1. Orca 真实窗口截图（浅色 / 深色）：设置弹窗、选择工作目录弹窗、命令面板的说明文字和行内容
   不再进入滚动条轨道、不被滑块压住；Web 与 Desktop 内容右缘位置一致（差 ≤2px）。
2. 侧栏、会话区、右栏文件树 / 预览 / 源码：滚动条可见且内容不越界。
3. 上一轮验收项（滚动条几何 12/4/4、常显、无溢出不画）不回退。
4. 自动化测试通过；构建并安装 Desktop app 与 dmg；未获确认前不提交、不推送。

## 9. 追加（2026-12-30 截图反馈：设置「优化」Tab 缺滚动区）

- 现象：设置弹窗切到「优化」Tab 后，配置体检列表直接铺在 Modal body 里，超过弹窗高度就
  溢出到面板外（盖住遮罩与输入框），既没有滚动条也不能滚；「常规」Tab 有 `vui.Scroll()`，所以正常。
- 根因：`settingsOptimizeTab` 没包滚动容器，`settingsModal` 的 body 列不会裁剪子节点。
- Ruling 6：给「优化」Tab 补上与「常规」Tab 相同的 `vui.Scroll().FillWidth().Grow(1)` +
  `.PadRight(scrollbarGutter).AlwaysScrollbars()`；原内容抽成 `settingsOptimizeBody`，
  放进 `Column().FillWidth().Gap(10)` 以保留原有 10px 间距；Web 的 `.settings-body` 也是
  `overflow: auto`，两边一致。
- 测试：`desktop/ui/scrollbar_test.go` 新增 `TestSettingsOptimizeTabScrollsAndClips`（40 个
  配置项）：断言优化 Tab 有 12px 滚动条、滚动视口不侵入「完成」页脚、只画视口内的行（`Snapshot.Labels`
  是裁剪后真正画出的文字）、且文字不进入轨道。改前失败（无滚动条），改后通过。

## 10. 验收记录

- 实现（2026-12-30）：
  - `desktop/ui/model.go`：`scrollbarSize = 12`、`scrollbarGutter = scrollbarSize`，
    `PageConfig.ScrollbarSize` 复用同一常量。
  - 9 个滚动容器加 `.PadRight(scrollbarGutter).AlwaysScrollbars()`：`sidebar.go`（工作区树）、
    `chat.go`（消息列表）、`rightpanel_view.go`（文件树 / 变更 / 文件预览 / 源码 4 处）、
    `settingspanel.go`、`sidebar_extra.go`（目录列表）、`overlays.go`（命令面板）。
  - 轨道几何未动（仍 `bounds := n.Rect`，12px 轨道 / 4px 滑块 / inset 4）。
- 测试：
  - `desktop/ui/scrollbar_test.go` 新增 `TestScrollbarContentStaysOutOfTrack`（9 个子用例，
    用 `Snapshot.Texts` + `TextWidths` 算真实字形右缘，断言不进入轨道）；先红后绿。
  - `desktop/ui/message_test.go` 的 `TestToolFoldsInsideOpenGroup`：内容列宽少 12px 后换行位置
    变化，改为拼接全部 Label 后检查包含 `TAIL-END`（语义不变）。
  - `cd desktop && go test ./ui/...`、`go vet ./...` 通过；desktop 全量仅既有无关 `TestFILES01`
    失败；根 `go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`（499）通过。
- 真实截图（Orca，2x）：
  - Desktop 设置页 `/tmp/gutter-desktop-settings.png`（裁剪 `/tmp/gutter-desktop-settings-crop.png`）：
    说明文字右缘 x≈2314，轨道左缘 x≈2316 → 文字停在轨道左侧；滑块列 2326–2329。
  - Desktop 目录选择 `/tmp/gutter-desktop-adddir.png`、命令面板 `/tmp/gutter-desktop-palette.png`、
    主界面 `/tmp/gutter-desktop-main.png`。
  - Web 对照 `/tmp/gutter-web-settings.png`、`/tmp/gutter-web-main.png`：文字右缘 x≈2309，
    滑块列 2319–2323（与 Desktop 内容右缘差 ≤3px）。
- 构建安装：`go build -o cdx ./cmd/cdx && install -m 755 cdx /usr/local/bin/cdx`（0.16.19）；
  `VERSION=0.16.19 ./desktop/package-dmg.sh`，app 安装到 `/Applications/cdx-desktop.app`（旧版
  备份 `/tmp/cdx-desktop.app.bak-190406`）。未自动重启用户 daemon（pid 36182）。
- 追加修复（同日晚）：设置「优化」Tab 补滚动容器后重新构建安装；真实截图核对优化 Tab 内容
  被裁剪在弹窗内并可滚动（`/tmp/gutter3-optimize.png`）。

