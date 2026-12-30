# Desktop 侧栏悬停操作（⋯ / ＋）可点击且悬停不丢

> 状态：**已批准 · 已实现** · 2026-12-30 · 分支 `refactor/kernel-viva`
>
> 一句话：侧栏工作区行的 `⋯`/`＋` 与会话行的 `⋯` 被 `Absolute()` 移出容器 flow，Viva 的
> `StateFrom(row)`（`stateWithin`）沿 `First/Next` 链找不到它们，指针移上去就丢行悬停、按钮淡出
> 至不可见，用户「点不到」；本轮把它们放回 flow（`Stack()` 叠加层）恢复悬停与点击，对齐 Web UI。

## 1. 现象与根因

- 用户反馈（v0.16.19 已装）：左栏工作区树里会话行 `⋯` 点不到、不出下拉菜单；工作区行右侧
  `＋`（在此新建会话）也点不到；与 Web UI 不一致。
- 根因（`desktop/ui/sidebar.go`，`sidebarWorkspaceRow` / `sidebarThreadRow`）：
  - 悬停操作层用 `vui.Row().Absolute().Right(2).Top(0)` 叠在行上；按钮 `Opacity(0)`、
    `StateFrom(row).Hover(Opacity 1)`。
  - Viva `base/absolute.go` 的 `Absolute()` 把节点从父节点的 `First/Next` 链摘掉（`Parent` 仍指向行）。
  - `base/state_within.go` 的 `stateWithin(root)` 沿 `First/Next/Parent` 遍历后代 → 绝对定位的
    actions 不在行的 StateWithin 里。
  - 实测（headless driver，`TestSidebarThreadRowActionsStayHovered` 的探针）：
    - 指针在行上：`row.StateWithin().Hovered = true`，时间戳 `Opacity(0)`（`Label.Color.Alpha = 0`）。
    - 指针移到 `⋯` 上：hovered ID 变成按钮，`row.StateWithin().Hovered = false` → 按钮
      `Hover(Opacity 1)` 失效 → 淡出到 `Opacity(0)`，时间戳又显示（Alpha=1）；用户看到按钮闪没。
  - `sidebarAttentionThreadRow` 的 `⋯` 本来就在 flow 里（非 Absolute），无此问题，可作对照。

## 2. 目标与非目标

**目标**

1. 工作区行 `⋯` / `＋` 与会话行 `⋯`：指针从行移到按钮上时，行悬停态保持（`StateFrom(row)` 仍生效），
   按钮保持可见，点击可靠触发菜单 / 新建会话。
2. 布局与 Web UI 对齐不变：按钮仍叠在行右端、不占用内容流（时间戳 / 计数仍在右缘、长标题在时间戳前
   省略），尺寸与位置与修复前一致（会话行 `⋯` 26×26 距右 2；工作区行 `⋯`+`＋` 共 53×26 居中于行高，距右 2）。
3. 不改 Viva 源码 / 版本。

**非目标**

- 不改 Web UI；不改 attention 行（本就正常）；不改菜单内容与文案。

## 3. 行为

1. 行外层由 `vui.Row()` 改为 `vui.Stack()`（仍是整行 hit：`HitWith(... Presentational)`），
   行悬停背景 / `Transition()` 不变。
2. 第 1 个子节点：内容行（`vui.Row().FillWidth().Height(行高).PadLeft(原左缩进).PadRight(原右内距).Items(Center).Gap(原 gap)`），
   内含原有内容（工作区：折叠箭头/文件夹/置顶/名称按钮/计数；会话：gutter/未读点/标题按钮/状态点/时间戳）。
3. 第 2 个子节点：actions 行（`vui.Row().Height(行高).Width(...).Self(vui.End).Items(Center).Gap(1)`），
   内含 `⋯` / `＋` 的 `iconButton`，仍 `Opacity(0).StateFrom(row).Hover(Opacity 1).Focus(Opacity 1).Transition()`。
   Stack 的 padding 用 `.PadRight(2)` 保持距右 2px；行内容用内容行自己的 padding 保持原右内距（工作区 2 / 会话 8）。
4. 两个子节点都在 flow 链上 → `StateWithin(row)` 覆盖 actions → 悬停按钮时行悬停保持，按钮不淡出，点击可靠。

## 4. Ruling

- **Ruling 1**：不改 Viva、不用 `StateFrom` 变通；把 actions 从 `Absolute()` 改为 `Stack()` 的第二个
  in-flow 子节点（Stack 沿 X/Y 叠放，不占父布局；`Self(End)` 右对齐）。这是 Viva 文档里
  「StateWithin 看后代 / Presentational 整行 hit」的预期用法。
- **Ruling 2**：外层 Stack 不设左右 padding；第 1 个内容子节点承载原有 `PadLeft`/`PadRight`，第 2 个
  actions 子节点用 `Self(End)` + 外层 `PadRight(2)` 保持距右 2px（与修复前 `Absolute().Right(2)` 几何一致）。
- **Ruling 3**：会话行与工作区行都改；attention 行不变（非 Absolute，无问题）。

## 5. 文件级改动

- `desktop/ui/sidebar.go`：`sidebarWorkspaceRow`、`sidebarThreadRow` 改 Stack 布局（内容行 + actions 行）。
- `desktop/ui/sidebar_test.go`：新增悬停保持 / 点击回归测试（见验收）。

## 6. 验收标准

1. `TestSidebarThreadRowActionsStayHovered`：hover 会话行 → 时间戳 Alpha=0；指针移到 `⋯` 上并 Paint →
   时间戳仍 Alpha=0（行悬停保持）；点击 `⋯` → 菜单出现（`重命名` 可点）。
2. `TestSidebarWorkspaceRowActionsStayHovered`：hover 工作区行 → 计数 Alpha=0；指针移到 `＋` 上并 Paint →
   计数仍 Alpha=0；点击 `＋` → 切到该工作区并新建会话；指针移到 `⋯` 上并 Paint → 计数仍 Alpha=0；
   点击 `⋯` → 工作区菜单出现（`置顶` / `从列表移除` 可点）。
3. 既有回归保持通过：`TestSidebarThreadMenu`、`TestSidebarWorkspaceMenu`、`TestSidebarRestActionsDoNotShiftMeta`、
   `TestSidebarWorkspaceRowVisualOrder`、`TestSidebarRendersCompressedWorkspaceTree`。
4. `cd desktop && gofmt -l . && go vet ./... && go test ./... && go tool viva vet` 通过。
