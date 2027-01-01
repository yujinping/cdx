# Desktop 选择会话切回会话标签，并补齐会话区排版对齐

> 状态：**待批准** · 2027-01-01 · 分支 `refactor/kernel-viva`
>
> 一句话：点击左侧会话后必须回到「会话」标签（已打开的 Markdown 预览标签保留）；同时修正
> Desktop 会话流仍与 Web UI 不一致的宽度、过程分组头部和展开后的过程消息排版。

> 后续调整（待批准，2027-01-01）：用户要求过程折叠比 Web UI 更简洁——无虚线框、只显示
> 工作时长、运行中也默认折叠，见 `2027-01-01-desktop-simplified-process-summary.md`。
> 本文 §1.3、§2.3、Ruling 5 和验收第 4 条由该 spec 覆盖；会话切换、消息列宽度和展开后的
> commentary 版式等其它条目仍适用。

## 1. 现状与证据

### 1.1 选择会话不会离开文件预览

- Desktop 在 `sidebar.go` 的 `openSidebarThread()` 中只调用 `State.OpenThread()`，没有清空
  UI 的 `Model.mainTab`。当前 `mainTab` 指向某个 Markdown/文件 tab 时，左侧会话虽然已经
  切换成功，中间仍继续显示文件预览。
- `Model.newThread()` 已经会清空 `mainTab`，所以「新对话」正常，只有选择已有会话的路径
  漏了同一步。命令面板、通知点击和分叉会话也各自调用 `OpenThread`，同样可能留在旧文件
  预览上。
- 预览 tab 本身应该继续留在会话区 tab strip 中，只是当前选中的 tab 要回到「会话」；
  不是关闭这些预览 tab。

### 1.2 消息列比 Web UI 窄 12px，且没有真正居中

Web UI 的 `#messages` 外侧只有左右各 74px 的 padding（宽度大于 900px 时），
`--content-max: 1040px`；macOS 上的滚动条是 overlay，不再从内容宽度中扣除 12px。以当前
1680 宽窗口、左栏约 321px、右栏约 340px 为例，Web 的 `.item` 实际宽度约为 872px，
左右留白对称。

Desktop 的 `conversation_layout.go` 在 `chatContentWidth()` 中先减去 `scrollbarGutter`（12px），
`chat.go` 的 `listView()` 又给消息 List 加 `PadRight(scrollbarGutter)`。Viva 自己把滚动条
画在覆盖层，不会为它让出布局宽度，于是消息内容被额外缩窄 12px，左侧保持 74px、右侧变成
约 86px，视觉上左偏且比 Web 窄；Markdown、表格和 diff 也按这个偏窄的宽度重新换行。

composer 没有这条额外扣除，已经与 Web 一致；问题只出在会话消息流。

### 1.3 过程分组头部不是 Web 的盒子

Web 的 `.activity-head` 是左对齐的 `display:flex`：内容从左侧 10px 内边距开始；高度由
`7px 10px` 内边距、12px 文字的行高 1.55 和上下 1px 边框自然得到约 34.6px；边框是
1px dashed `--border-soft`（深色 #43434d），主摘要使用 `--muted`，插入符、圆点和
「展开/收起」使用 `--muted-2`。

Desktop 的 `groupView()` 把内容放进 Viva `Button` 后没有指定左对齐，Viva Button 默认把
子项居中，因此同一条「过程 · 思考 … · 展开」在 Desktop 里居中显示；它还用了固定
`Height(32)`（比 Web 矮约 2.6px）、`t.Border`（深色 #4d4d58，比 Web 的 border-soft 亮）
和 `t.MutedForeground` 画插入符/圆点/操作文字，并且没有 Web 的摘要最大宽度约束。

### 1.4 展开过程后，进展消息没有 commentary 样式

Web 的过程项里，`phase` 为 `commentary` / `partialAnswer` 的 AI 消息带
`.item.agent.commentary`：正文 12.5px、muted 色、左侧 2px border-soft 竖线、左内边距 10px，
角色行整体降到 0.6 透明度。Desktop 只在折叠分组时识别 commentary，展开后仍调用普通
`agentMessageView()`，按普通最终答复的 14px 正文和普通 AI 角色行显示。

## 2. 目标行为

### 2.1 显式选择会话就回到会话标签

- 在左侧工作区树或「关注」视图中点击任意会话，只要会话打开成功，当前会话标签必须是
  「会话」，立即显示消息流；即使点击的是当前已打开的同一会话，也要从文件预览回到会话。
- 文件预览 tab 不关闭、不重排、不丢失加载状态；它们仍在原有位置，只是不再处于激活态。
- 命令面板选择会话、点击完成通知跳转会话、分叉出新会话等显式选择会话的入口，遵循同一
  导航结果。后台 SSE 更新、归档/置顶/重命名、定时刷新或别的窗口改变当前会话，不得擅自
  清掉用户正在看的文件预览 tab。
- 切换失败（网络错误或服务端拒绝）时保持原文件和原标签不变；只有成功安装新会话后才清
  空当前文件标签。新对话的现有行为保持不变。

### 2.2 消息列与 Web 使用同一个内容盒

- 会话消息行的可用宽度只由会话面板宽度和 Web 的响应式 padding 决定，并受 1040px 上限
  约束；不再从会话行宽度里扣除 `scrollbarGutter`。Viva 的滚动条只画在右侧覆盖槽中，
  不能挤占消息、Markdown、代码块、表格、diff 或卡片的内容宽度。
- `chatContentWidth()`、List 行宽度和传给 Markdown/文本视图的布局宽度必须来自同一个
  数值，不能一边按 872px 排、另一边按 860px 测量。左右 padding 对称，行在可用区域中居中。
- 同一组会话数据、相同窗口和栏宽、相同主题下，Desktop 的消息列宽度应和 Web UI 的实际
  内容盒一致（误差不超过 1 个逻辑像素）；改变窗口、侧栏或右栏宽度后仍保持一致。
- 宽屏 `>900px`、`821–900px`、`<=820px` 三档 padding 与步骤条显隐保持现有 Web 规则。
  composer、侧栏和右栏的滚动条策略不属于本轮，不能顺手改变。

### 2.3 过程分组头部按 Web 的盒子呈现

- 「过程 …」头部占满消息内容列，内容从左侧开始排列，不再整体居中；展开/收起文字紧跟
  在摘要之后，不推到最右边，也不改变摘要的计数、排序或折叠行为。
- 去掉固定的 32px 高度，按 Web 的 7px 上下内边距、12px 文字行高（1.55）和 1px 边框自然
  得到约 34.6px 高度；8px 圆角、8px 子项间距、1px dashed border-soft、摘要 muted、
  插入符/圆点/操作文字 muted-2 均按 Web 的语义 token 绘制。
- 摘要保留 Web 的单行省略与 55% 最大宽度；运行中的 live 文案继续在剩余空间内省略，不能
  把头部撑高或把操作文字挤出消息列。窄会话列的紧凑间距沿用 Web 的 620px 规则。
- hover/focus 不改变头部几何，仍保持可点击与键盘可操作性。

### 2.4 展开过程后按 commentary 排版

- 过程分组展开后，`commentary` / `partialAnswer` 的 AI 消息使用 Web 的 commentary 版式：
  12.5px、muted 正文、左侧 2px border-soft 竖线、左内边距 10px，角色行透明度 0.6；它不再
  占用最终答复的视觉层级。
- 最终 AI 答复、用户气泡、推理块、命令/文件/工具卡片、用户编辑/复制操作、过程折叠规则
  和滚动行为不变。Light/Dark 主题分别使用对应 Web token。

## 3. 规则（Ruling）

1. **Ruling 1：切回会话是导航，不是关闭预览。** 显式选择会话后把当前激活项切到「会话」
   即可，保留所有文件 tab、文件内容缓存和滚动位置。不得用关闭 tab 来实现切回会话。
2. **Ruling 2：只在成功选择后切换。** 失败或取消的会话加载不能改变当前可见文件和选中
   标签；异步入口在回调确认目标已安装后才切回会话，防止旧请求清掉用户刚打开的文件预览。
3. **Ruling 3：后台变化不碰当前 tab。** SSE 事件、未读状态、刷新、其他客户端活动都不
   属于用户主动选择会话，不得自动把文件预览切走。
4. **Ruling 4：滚动条覆盖而不挤压消息宽。** Web UI 在 macOS 的滚动条不占内容宽度；
   Desktop 只把滚动条画在右侧覆盖层，会话消息宽度与 Web 的 CSS 内容盒一致。只有会话流
   去掉这 12px 扣除；侧栏、右栏等现有滚动逻辑不变。
5. **Ruling 5：过程头部对齐的是 Web 的实际盒子，不改组件语义。** 继续使用同一个可点击
   折叠头，只修正布局方向、自然高度、边框/文字 token 和摘要约束；不重写折叠模型，也不
   用固定高度或额外 padding 模拟。
6. **Ruling 6：本轮只补已经确定的可见差异。** 除上述导航、消息列宽度、过程分组头部和
   commentary 样式外，不改 Web UI、服务端、Markdown 引擎、composer、卡片内容、操作
   菜单、快捷键或数据结构。

## 4. 验收标准

1. 打开多个 Markdown 预览 tab 后，点击左侧任意会话（包括当前同一会话）：中间立即切到
   会话标签并显示该会话；所有 Markdown tab 仍在，内容没有重新加载；再点其中一个 md tab
   仍可回到该预览。
2. 会话加载失败、快速连续点击不同会话或旧异步请求迟到时，最终只停留在成功的目标会话；
   失败路径不改变原文件预览。后台刷新不会自动切走当前文件预览。
3. 在 1680×958、左侧约 321px、右侧约 340px 的深色窗口，用同一组会话数据对照 Web UI：
   消息列宽度与 Web `.item` 一致（约 872px，误差 ≤1px），左右留白对称；Markdown 段落、
   行内代码、列表、表格和 diff 的换行位置与 Web 一致，不再出现 12px 的额外右缩。
4. 过程分组头部：内容左对齐，不再居中；测量高度约 34.6px（与 Web 的
   `7px + 18.6px + 7px + 2px` 一致），边框为 border-soft 虚线，插入符/圆点/展开操作的
   颜色和字号与 Web token 一致；长摘要/运行中 live 文案按 55% 规则省略，不撑高头部。
5. 展开过程分组后，commentary 消息呈现 12.5px muted 文本、左侧 2px border-soft 竖线和
   0.6 透明角色行；最终答复仍是普通 14px AI 消息。浅色和深色分别对照 Web 同一主题通过。
6. `821–900px` 和 `<=820px` 会话宽度、调整侧栏/右栏/窗口宽度后，消息列、Markdown 和
   过程分组头部都立即重排且仍与 Web 对应断点一致；composer、侧栏、右栏和既有卡片样式
   不回归。
7. 自动化测试覆盖：侧栏同一/不同会话点击切回、异步成功后才切回、失败不切走、后台更新
   不切走；消息宽度不再被 scrollbarGutter 双重扣除；过程头部左对齐/自然高度/token；
   commentary 展开样式。真实窗口以同一会话、相同宽度和主题分别截取 Web 与 Desktop
   对照，不只依赖 headless snapshot。

## 5. 文件级改动

| 文件或包 | 改动 |
| --- | --- |
| `desktop/ui/sidebar.go`、`commands.go`、`model.go` | 统一显式选择会话成功后的导航动作：清空当前文件 `mainTab`；新增/复用测试，覆盖同一会话、异步回调、失败和后台更新不切走 |
| `desktop/ui/chat.go`、`conversation_layout.go` | 会话消息宽度不再扣除 scrollbarGutter；List 行与 Markdown 共用实际内容宽度，并保留响应式 padding/1040px 上限 |
| `desktop/ui/message.go` | 过程分组头部改为左对齐、自然高度、border-soft/muted-2 token 和摘要宽度约束；展开后的 commentary 消息使用 Web commentary 版式 |
| `desktop/ui/conversation_layout_test.go`、`chat_test.go`、`message_test.go`、`sidebar_test.go` | 先补会失败的布局/导航断言，再实现；覆盖宽度、对齐、自然高度、commentary 和所有显式会话切换入口 |
| 真实窗口对照 | 相同窗口尺寸、侧栏/右栏宽度、主题和同一会话分别截 Web 与 Desktop，核对消息列和过程分组头部的实际像素盒 |

不修改 `public/`、Web UI、服务端、会话协议、数据文件、Markdown 解析器、`composer` 或
其他面板；不增加依赖，不改变版本号。
