# Desktop 技能补全弹层对齐 Web UI

> 状态：**已批准 · 已实现（已构建安装，待手动重启验收）** · 2027-01-01 · 分支 `refactor/kernel-viva`
>
> 一句话：在输入框打 `/` 或 `$` 弹出的技能/命令补全，改成 Web 的浮层 —— 锚在输入卡片
> 正上方、左缘 8px、宽最多 600px，每条两行（名称 + 说明）并在右侧带「命令/技能」徽标，
> 有面板底色/描边/圆角/阴影、最高 280px 可滚动，选中项与 hover 用极浅底色。

## 1. 现状

Web UI（`public/index.html`、`public/app.js` 的 `skillItems`/`renderSkillPop`/`updateSkillPop`，
`public/style.css` 的 `.file-pop`/`.skill-pop*`）：

- `#skill-pop` 是 `#composer` 卡片的绝对定位子元素：`left: 8px`、`bottom: calc(100% - 2px)`
  （底边与卡片顶边重叠 2px）、`width: min(600px, calc(100% - 16px))`、`max-height: 280px`、
  `overflow: auto`、`padding: 4px`、`background: var(--popover)`、`1px solid var(--border)`、
  `border-radius: 10px`、`box-shadow: var(--shadow)`。浮层不占布局，卡片/提示行位置不动。
- 每条 `.skill-pop-item`：整宽、`padding: 8px 10px`、`border-radius: 8px`、`gap: 10px`、
  两列 —— 左边 `.sp-main`（`.sp-name` 12px 等宽主文字色，内容是带 sigil 的 `item.Label`，
  如 `/review`、`$review`、`/new`；`.sp-desc` 11px 等宽 `--muted-2`，单行省略），右边
  `.sp-kind` 胶囊（`命令` 用 muted-2 文字 + `--border` 描边；`技能` 用 `--accent` 文字 +
  accent 26% 透明描边；圆角 999、`padding: 1px 6px`、10px 等宽）。
- 选中（`.on`）与 hover 都是极浅底色（暗 `rgba(255,255,255,.06)`，亮 `#f1f4f7`）。
- 无匹配时：条目为空且不在消息开头（`!ctx.atStart`）直接收起（不打扰 `/usr`、`$HOME` 这类
  普通文本）；在开头则显示 `.skill-pop-empty` 文案 —— `/` 为「没有匹配的技能或命令」，
  `$` 为「没有匹配的技能」（12px 等宽、`--muted-2`、`padding: 10px`）。
- 选中项移动时 `paintSkillPopActive` 用 `scrollIntoView({block:'nearest'})` 把行滚进视野；
  过滤条件改变时 `index = 0`。

Desktop（`desktop/ui/composer.go` 的 `composerView`/`completionView`）：

- `completionView()` 紧跟在 `composerCard()` 之后、按列流式排布，所以技能补全弹在**卡片下方**
  并占布局高度。实测 `/re`：卡片占 607.6–734，`/review` 行落在 y=734 起（全宽 871px，
  `Secondary()` 底色），下方 hint 行被一起推走。
- 每行只有一个 `vui.Button(item.Label)`（13.5px），`item.Desc` 只进了 tooltip，
  `item.Kind`（`命令`/`技能`）完全不显示；没有面板底色/描边/圆角/阴影；没有 280px 高度上限
  与内部滚动；选中项用 `Secondary()` 实心块而不是极浅底色。
- `completionView` 在 `len(Items) == 0` 时直接返回（没有空态文案）；`UpdateSkillCompletion`
  在句中 `/` 无匹配时仍保持 `Open=true`（方向键被吞，不移动光标）。
- 数据层已与 Web 同构：`desktop/app/composer.go` 的 `CompletionItem{Label, Desc, Kind,
  Name, Path}`、`SkillCompletionItems`（内置命令仅 `/` 且开头、sigil 前缀、`shortDescription
  || description || path` 作为 Desc、18 条上限）与 `SkillToken` 已对应 Web 的 `skillItems`/
  `skillToken`（仅过滤时 Desktop 额外把 path 当 desc 回退），候选结果不需要改。

## 2. 目标行为

### 2.1 浮在输入卡片上方，不挤布局

- `Completion.Kind == "skill"`（`/` 与 `$`）的补全改成一个锚在输入卡片上的浮层：
  - 底边与卡片顶边重叠 2px（Web 的 `bottom: calc(100% - 2px)`）；
  - 左缘距卡片左缘 8px（Web 的 `left: 8px`），宽度 `min(600, 卡片宽 - 16)`；
  - 不参与 `composerView` 的列布局：弹出、收起、内容变多都不改变卡片、hint、输入框的
    位置与高度，也不让 hint 行消失/下移。
- 首选实现：用 Viva 的锚定浮层把 `vui.Popover` 挂在 `composerCard()` 的 box 上
  （`Side: Top`、`Align: Start`、`AlignOffset: 8`、`Offset: -2`），由框架处理定位；上方
  空间不足时允许翻到卡片下方（Viva `Within` 的行为），不得被窗口边缘裁掉。
- 面板：`t.Popover` 底色、`1px t.Border`、10px 圆角、浮层阴影、4px 内边距；最高 280px，
  超出时内部滚动（滚轮可用）。
- 弹层不抢焦点：输入框一直持有焦点，继续打字照常过滤；点击输入框内部（锚点）不关闭弹层；
  Esc、点击弹层外或输入框失焦时关闭（同步 `CloseCompletion`）。`↑/↓` 循环移动、`Enter`/`Tab`
  接受、点击条目接受都沿用现有 `composerKey`/`HandleCompletionKey`/`acceptCompletion`。

### 2.2 每条两行 + 右侧类型徽标

- 每条是整宽一行（圆角 8、左右 10 上下 8 内边距、两列 gap 10），左列：
  - 名称：`item.Label`（`/review`、`$review`、`/new`），12px 等宽、主文字色（`t.Foreground`）、
    行高约 1.35；
  - 说明：`item.Desc`，11px 等宽、`m.muted2()`（Web 的 `--muted-2`）、单行省略。
- 右列是类型胶囊：文本为 `item.Kind`（`命令` / `技能`），10px 等宽、1px 描边、圆角 999、
  左右 6 上下 1 内边距；`命令` 用 muted-2 文字 + `t.Border` 描边，`技能` 用 `t.Primary` 文字 +
  26% 透明度的同色描边（Web 的 `.sp-kind` / `.sp-kind.skill`）。
- 选中行（`Completion.Index`）与 hover 行都用 Web 的极浅底色（`t.Hover`），不再用
  `Secondary()` 的实心块；其余行透明。整行可点，行 hit 的无障碍名仍是 `item.Label`。
- 说明文字直接显示，不再只靠 tooltip。

### 2.3 空态与收起规则对齐 Web

- 候选为空时：
  - 在消息开头（`AtStart`）→ 显示空态文案行：`/` 为「没有匹配的技能或命令」，
    `$` 为「没有匹配的技能」；12px 等宽、`m.muted2()`、内边距 10。
  - 句中（`!AtStart`）→ 直接收起弹层（`UpdateSkillCompletion` 置 `Completion{}` 并返回 false），
    方向键回到输入框、`Enter` 正常发送，与 Web 对 `/usr`、`$HOME` 这类普通文本不打扰一致。
- 空态面板与有候选时同一位置、同一面板样式；有结果后切回条目列表。

### 2.4 选中项滚进视野

- 条目超过 280px 出现内部滚动；`↑/↓` 把 `Index` 移到可视区外时，列表滚到刚好露出整行
  （Web 的 `scrollIntoView({block:'nearest'})`）。
- 查询词改变（`Query` 变化，沿用现有把 `Index` 归 0 的逻辑）时，列表滚回顶部。

### 2.5 不动的东西

- 不改 `SkillCompletionItems` 的过滤/排序/18 条上限、`SkillToken` 的触发规则、接受后的
  插入文本（`/review `、`$review `）、发送时 `/skill` → `$skill` 的正常化与 skill 输入项。
- 不改 `@` 文件补全（仍是现有单行列表与位置）；不改 Web UI（`public/`）；不改输入卡片、
  hint 行、状态栏、会话区与配置。

## 3. 规则（Ruling）

1. **Ruling 1：本次只对齐 `/` 与 `$` 技能/命令补全的展示。** `@` 文件补全与 Web 的差异
   不在本 spec 范围，保持现状。
2. **Ruling 2：只改呈现，不改候选。** 候选来源、过滤、排序、18 条上限、插入文本、键盘约定
   与 `Completion`/`CompletionItem` 字段语义不变；`completionView` 按 `Kind == "skill"`
   分支渲染，文件补全分支不动。
3. **Ruling 3：位置用 Viva 锚定浮层（`vui.Popover`）实现**，不手算页面绝对坐标；上方放不下
   时翻到下方。
4. **Ruling 4：配色取现有主题与 Web 变量，不新造颜色：** `--popover`→`t.Popover`、
   `--border`→`t.Border`、`--muted-2`→`m.muted2()`、`--accent`→`t.Primary`、选中/hover
   底色→`t.Hover`。
5. **Ruling 5：键盘仍由输入框处理。** 弹层不设初始焦点、不把焦点移进面板；锚点是输入卡片，
   点它内部（输入框/工具条）不得关闭弹层（`KeepOpenOnAnchor`），弹层外点击或 Esc 关闭并
   同步清掉 `Completion`。

## 4. 验收标准

1. 在输入框打 `/` 或 `$`：浮层出现在输入卡片正上方，底边与卡片顶边重叠 2px，左缘距卡片左缘
   8px，宽度 `min(600, 卡片宽 - 16)`；弹出/收起不改变卡片与 hint 行的位置与高度。
2. 条目是两行：名称 12px 等宽主文字色（`/review`、`$review`、`/new`），说明 11px 等宽
   `m.muted2()` 单行省略；右侧有 `命令`（中性描边）或 `技能`（accent 描边）胶囊。
3. 选中行与 hover 用极浅底色（不再是 `Secondary()` 实心块）；`↑/↓` 移动后选中样式跟着走，
   `Enter`/`Tab`/点击都能接受并插入 `/review `、`$review ` 等文本。
4. 候选多于一屏时面板最高 280px 并出现内部滚动；`↑/↓` 到可视区外时列表滚到刚好露出该行；
   查询词变化后回到第一项并滚回顶部。
5. `/zzz` 显示「没有匹配的技能或命令」，`$zzz`（开头）显示「没有匹配的技能」；句中
   `foo /zzz`、`foo $zzz` 直接收起、不弹面板，方向键回到输入框、`Enter` 正常发送。
6. 弹层打开时输入框仍持有焦点，继续打字照常过滤；点击输入框内部保持打开；Esc、点击弹层外
   或失焦时关闭（`Completion` 清空）；关闭后 `Enter` 正常发送。
7. 深浅色下取值随主题：面板 `t.Popover`（暗 `#40404a`，亮 `#ffffff`）、描边 `t.Border`
   （`#4d4d58` / `#e4e4e7`）、说明 `m.muted2()`（`#6b6b75` / `#a1a1aa`）、技能徽标
   `t.Primary`（`#4f8cff` / `#2f6fed`）、选中/hover `t.Hover`。
8. `@` 文件补全的渲染、位置与接受行为不变（回归）；`SkillCompletionItems` 的结果与发送时
   `/skill` → `$skill` 转换不变。
9. 自动化测试先补失败断言（浮层在卡片上方且左缘 8px、宽度 ≤600、两行文字与 Kind 徽标、
   选中/hover 底色、空态文案、句中收起、滚动到选中项），再实现；原有
   `TestComposerSkillCompletionAndSendConversion`、`TestComposerFileCompletionInsert` 保持通过。

## 5. 文件级改动

| 文件或包 | 改动 |
| --- | --- |
| `desktop/ui/composer.go` | `completionView` 对 `Kind == "skill"` 渲染挂到 `composerCard()` 的浮层：面板样式/宽度/圆角/阴影/滚动与最高 280px、两行条目 + 类型徽标、选中/hover 底色、空态文案；`composerView` 里不再把技能弹层排在卡片之后的列里 |
| `desktop/ui/composer.go`（composer 状态） | 需要时记录弹层滚动状态与上次选中项，把选中行滚进视野 |
| `desktop/app/composer.go` | `UpdateSkillCompletion` 在条目为空且 `!AtStart` 时收起（`Completion{}`、返回 false）；过滤/排序/插入不变 |
| `desktop/ui/composer_test.go`、`composer_surface_test.go`（如需要） | 先补浮层位置/宽度、两行 + 徽标、底色、空态、句中收起、滚动到选中行、焦点与键盘回归断言 |
| 真实窗口/快照对照 | 深浅色下 `/re`、`$re`、`/zzz`、多候选滚动四种状态与 Web 并排对照 |

不修改 `public/`、Web UI、服务端、`CompletionItem` 字段语义、`SkillCompletionItems` 的候选
结果、`SkillToken`、`@` 文件补全、输入卡片/提示行/状态栏、配置目录或依赖，不改变版本号。
