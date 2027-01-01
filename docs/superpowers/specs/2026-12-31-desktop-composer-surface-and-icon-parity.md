# Desktop 输入区底色与四角控件图标对齐 Web UI

> 状态：**已批准 · 已实现** · 2026-12-31 · 分支 `refactor/kernel-viva`
>
> 一句话：Desktop 输入卡片内文本区底色与其下方操作栏不一致，输入框上方的工作区
> 图标、用量胶囊（上下文百分比）及其菜单项图标、权限触发器与权限菜单项的图标也
> 与 Web UI 不一致；本轮只修 Desktop 这四处，不改 Web UI、服务端与输入行为。

## 1. 现状与证据

### 1.1 文本区与操作栏底色不一致

- Web：`public/style.css` 的 `#composer { background: var(--panel-2) }`（深色
  `#393942`；浅色 `:root[data-theme="light"] #composer` 覆盖为 `--panel`
  `#ffffff`）；`#input { background: transparent }`；`.composer-foot` 没有独立
  背景，因此文本区与操作栏天然同色。
- Desktop：`desktop/ui/composer.go` 的 `composerCard()` 用
  `Background(t.CardElevated)`（深色 `#393942`、浅色 `#ffffff`，即 Web 的
  `--panel-2` / 浅色 `--panel`），但 `composerInputView()` 把 `TextArea` 的底色设成
  `Background(t.Card)`。深色主题下 `t.Card` 是 `#33333b`，于是文本区比卡片与
  操作栏的 `#393942` 暗一档；浅色主题下两者同为 `#ffffff`，看不出差异。
  本轮仍同时以 Web 浅色 / 深色两套 token 验收，不以“浅色看不出差异”为由略过浅色。

### 1.2 工作区图标与 Web 不同

- Web：`public/brandicons.js:22` 的 `WORKSPACE_SVG` 是一个 24 viewBox、
  `stroke-width=2` 的盒子（package）描边图标；`app.js` 用它渲染
  `ddWorkspace` 的触发器（`:507`）和只读态 `#ws-ro-ico`（`:511`），尺寸 14px。
- Desktop：`desktop/ui/composer.go` 的 `workspacePicker()` 在只读态（`:412`）和
  可选态（`:418`）都使用 `Folder`（Lucide 文件夹轮廓），与 Web 的盒子形状明显不同。

### 1.3 用量胶囊（上下文百分比）缺图标，菜单项也没有图标

- Web：`public/stats.js` 给三个用量选项各自带图标：累计 tok 是圆柱
  （`TOKENS_ICON`，`:88`）、缓存命中是芯片（`CACHE_ICON`，`:90`）、上下文占比是
  按百分比填充的环形进度（`usageIcon('ctx', pct)`，`:93`）；触发器通过
  `iconFor: (v) => usageIcon(v, state.usageCtxPct)`（`app.js:515`）显示当前项的
  图标，菜单项模板会渲染每个选项的 `o.icon`（`app.js:611`）。
- Desktop：`composer.go` 的 `usageCapsuleView()` 给 `pickerButton` 传
  `gfx.Icon{}`（`:669`），所以触发器没有任何图标；菜单项只调用
  `menu.Item(c.MenuLabel)`（`:679`），没有 `.Icon(...)`。
- `desktop/app/usage.go` 的 `UsageChoice` 目前只有 `Label`（如 `10.0%`）与
  `Tone`，没有数值百分比，Desktop 要画环形弧长需要补一个百分比字段。

### 1.4 权限触发器显示了文字；权限菜单项没有图标

- Web：窄屏下 `#dd-perm .dd-label { display: none; }`（`public/style.css:4138`），
  触发器只剩盾牌图标 + chevron；完全权限时触发器用危险色（深色 `#ff9e9e`、浅色
  `#c62828`，`public/style.css:2677`）。Web 的权限预设本身没有逐项图标
  （`public/permissions.js`），所以“每个权限项用不同图标”是用户对 Desktop 提出的
  新要求，不是 Web 对齐项。
- Desktop：`composer.go` 的 `permissionPicker()` 调用
  `pickerButtonColored(preset.Label, Shield, fg)`（`:584`），图标后还跟着完整的
  档位文字（如「工作区内修改」）；菜单项只有 `.Checked(...)` / `.Description(...)`，
  三个档位没有任何图标。

## 2. 决策（Ruling）

- **Ruling 1：文本区底色与卡片、操作栏同色。** `composerInputView()` 的
  `TextArea` 改为使用 `t.CardElevated`（与 `#composer` 一致，即 Web 的
  `#input { background: transparent }` 在 `--panel-2` 上的视觉效果）：深色
  `#393942`，浅色 `#ffffff`。不改卡片圆角、内边距和操作栏布局。
- **Ruling 2：工作区图标换成 Web 的盒子图标。** 新增
  `desktop/ui/assets/icons/workspace.svg`，路径数据与 `public/brandicons.js` 的
  `WORKSPACE_SVG` 相同（24 viewBox、stroke 2、圆头圆角），用 `viva icons` 生成
  `Workspace` 并在 `workspacePicker()` 的可选态与只读态都用它，14×14。侧栏工作区树
  的 `Folder` 图标不动。
- **Ruling 3：用量胶囊与菜单项显示 Web 的三个图标。** 触发器按当前 `Pick` 显示：
  `tokens` → 圆柱、`cache` → 芯片、`ctx` → 14px 环形进度（28% 透明度的底环 + 从
  12 点方向顺时针、弧长等于 `pct` 的强调弧）；菜单三项同样各带自己的图标。圆柱与
  芯片的 SVG 取自 `public/stats.js` 的 `TOKENS_ICON` / `CACHE_ICON` 并编译成
  `Tokens` / `Cache`；环形进度由 `UsageChoice` 新增的百分比字段驱动。
- **Ruling 4：权限触发器只留图标。** 触发器显示 `Shield` + chevron，不再绘制档位
  文字（与 Web 窄屏 `#dd-perm .dd-label { display: none }` 一致）；按钮的可访问名 /
  命中标签仍为档位标签（如「工作区内修改」），并加 tooltip「权限：<档位>」，
  完全权限仍用危险色。权限菜单项按档位使用不同图标：仅可查看 → `Eye`、
  工作区内修改 → `Pencil`、完全权限 → `TriangleAlert`；图标只加在 Desktop。
- **Ruling 5：只改 Desktop。** 不改 `public/` 的任何 HTML/CSS/JS，不改服务端、
  `app.UsageChoice` 的既有字段语义与文案，不改发送/换行/权限确认流程。
- **Ruling 6：其余控件不动。** 模型、推理强度下拉（Web 本身无图标）、轮次胶囊、
  用量胶囊的 warn/bad 文字色与可用性禁用逻辑都不在本轮范围。
- **Ruling 7：浅色与深色各自对齐 Web 的同名主题。** 上面四项在两套主题下都必须
  使用 Web `public/style.css` 与 `public/stats.js` 对应当前主题的 token，而不是
  只修深色：输入区 / 操作栏底色浅色 `#ffffff`、深色 `#393942`；工作区与用量
  图标沿用 `.dd-trigger` 的 `--muted`（浅 `#71717a` / 深 `#9b9ba4`）；
  权限危险色浅 `#c62828` / 深 `#ff9e9e`。切换主题后四项一起跟着变。

## 3. 对齐后的行为

1. 输入卡片内，文本区与下方操作栏的底色在深色主题下都是 `#393942`，浅色主题下
   都是 `#ffffff`；切换主题后立即生效。
2. 输入框上方左侧的工作区选择器（含只读态）显示 14px 盒子图标，与 Web 的
   `WORKSPACE_SVG` 形状一致。
3. 输入框上方右侧的用量胶囊按当前项显示对应图标：
   - 累计 tok：圆柱图标；
   - 缓存命中：芯片图标；
   - 上下文占比：环形进度，弧长随百分比变化（0% 只有底环，100% 为整圈）。
   菜单里的三项也各有对应图标。
4. 输入框左下角权限只显示盾牌 + chevron；完全权限时仍为危险色。菜单里三档分别
   显示 Eye / Pencil / TriangleAlert 图标，文字与描述不变。
5. 上述改动不改变任何命中标签（仍可用「工作区内修改」「10.0%」等标签定位）、
   不改变分支栏高度、不改变输入框两行高度与发送按钮位置逻辑。
6. 浅色与深色下的对照值（Web token → Desktop）：

| 项 | 浅色 | 深色 |
| --- | --- | --- |
| 输入区 / 操作栏底色 | `--panel` `#ffffff` | `--panel-2` `#393942` |
| 触发器的图标 / 文字色 | `--muted` `#71717a` | `--muted` `#9b9ba4` |
| 权限完全态警告色 | `#c62828` | `#ff9e9e` |
| 菜单项图标 | 走 Viva 菜单项标准图标槽（跟随主题前景色） | 同左 |

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/composer.go` | 输入区底色改 `t.CardElevated`；`workspacePicker()` 两处 `Folder` 换 `Workspace`；`usageCapsuleView()` 触发器与菜单项加图标；`permissionPicker()` 改图标触发器并给菜单项加逐档图标 |
| `desktop/ui/widgets.go` | 新增图标化选择器 helper（`Shield` + chevron、可访问名与 tooltip），或等价把 `pickerButtonColored` 支持“隐藏文字” |
| `desktop/ui/usageicons.go`（新） | `usageChoiceIcon(choice, fg)`：按 `tokens` / `cache` / `ctx` 返回图标；`contextRingIcon(pct, fg)` 按百分比生成环形进度图标 |
| `desktop/ui/assets/icons/{workspace,tokens,cache}.svg` + `desktop/ui/icons.go` | 新增三个 SVG 源，用 `go tool viva icons` 重新生成 `icons.go`（`Workspace` / `Tokens` / `Cache`） |
| `desktop/app/usage.go` | `UsageChoice` 增加数值百分比字段（仅 `ctx` 有值），`UsageChoices()` 填充 |
| `desktop/ui/composer_test.go`、`desktop/app/usage_test.go` | 先写失败测试：底色一致、三类图标存在、环形弧长随百分比、权限图标触发器与三档菜单图标 |

## 5. 测试计划（TDD：先写失败测试，再实现）

1. **输入区底色**：浅 / 深主题各渲染一次主会话，取「消息」输入框中心与底部操作栏
   空白处的填充色，断言二者相同，且深色均为 `#393942`、浅色均为 `#ffffff`；
   当前深色输入框为 `#33333b`，测试先红。
2. **工作区图标**：渲染分支栏，断言工作区按钮图标区域的绘制签名与 `Workspace`
   一致、且与 `Folder` 不同；只读态同样使用 `Workspace`。
3. **用量胶囊图标**：依次切到 tokens / cache / ctx，断言触发器 hit 内都绘制了图标
   （非空绘制签名），且三种签名互不相同；ctx 的环形进度在 `pct=10` 与 `pct=80`
   时弧长不同（可用命令长度或绘制点集比较），0% 无强调弧、100% 为整圈。
4. **用量菜单图标**：打开用量菜单，断言三个菜单项的图标区域都有绘制且互不相同。
5. **权限图标**：断言权限触发器内不再绘制「工作区内修改」这类档位文字（`Texts`
   中没有该文本，但 hit 标签仍是「工作区内修改」）；打开菜单后三档图标两两不同，
   完全权限行仍是危险色；原有“完全权限需勾选确认”流程断言保持通过。
6. **回归**：`TestComposer*` 全套（两行高度、Enter/Shift+Enter、补全、插图、分支
   选择、工作区筛选、用量切换）保持通过。
7. **浅色 / 深色双跑**：第 1–5 项都在浅色与深色主题下各断言一次，尤其核对浅色的
   底色 `#ffffff`、图标色 `#71717a` 与危险色 `#c62828` 与 Web 浅色值一致。

回归命令：

- `cd desktop && go vet ./... && go test ./...`
- 根模块 `go vet ./... && go test ./...`
- `node --test public/*.test.mjs`

## 6. 验收标准

1. 重启 Desktop 后，深色主题下输入区与操作栏底色一致（都是 `#393942`），浅色下
   都是 `#ffffff`。
2. 输入框左上角工作区图标与 Web UI 的盒子图标形状一致。
3. 输入框右上角用量胶囊显示对应图标（上下文为环形进度），下拉菜单三项也都有图标。
4. 输入框左下角权限只显示盾牌 + chevron；菜单里三档图标互不相同，完全权限红色与
   风险确认流程不变。
5. 上述测试先失败后通过，回归命令通过（只允许既有无关的 `TestFILES01` 失败）。
6. 构建并安装 CLI、Desktop app 与 DMG 后提示手动重启，等待真窗口截图复核。
7. 浅色主题下逐项与 Web UI 浅色对照：底色 `#ffffff`、图标 `--muted` `#71717a`、
   完全权限警告色 `#c62828`，不能只验收深色。

## 7. 不做的事

- 不改 `public/` 的 Web UI / CSS / JS，不在 Web 权限菜单加图标。
- 不改侧栏工作区树、文件树的文件夹图标。
- 不给模型 / 推理强度下拉加图标（Web 也未提供）。
- 不实现用量胶囊的 warn/bad 文字颜色与单项可用性禁用（属另一项）。
- 不调整输入区 / 操作栏的高度、内边距、字号与发送按钮布局。
- 不改发送、换行、补全、附件、权限确认等任何交互行为。
