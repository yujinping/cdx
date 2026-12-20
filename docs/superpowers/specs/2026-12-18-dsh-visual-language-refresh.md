# CDX 界面改版：采用 dsh 的视觉与交互语言（方案 C，零构建）

> 状态：**待批准** · 2026-12-18（2026-12-20 按 `@deepseek-ai/dsh@0.3.0-rc.4` 复核）· 只改 `public/`（`style.css` 为主，少量 JS）· 不改后端接口
> 设计基线：本机已安装的 `@deepseek-ai/dsh@0.3.0-rc.4`（`dsh web`）；rc.2→rc.4 之间 `dsh-client-ui-theme` / `-primitives` / `-sidebar` / `-layout` 的 CSS 源码无变化，仅 `dsh-client-ui-approval` 的 `.reject` 增加 `font-variant-numeric: tabular-nums`。下表数值已按 rc.4 逐项复核并修正 3 处抄录偏差（见 §3.1 / §3.3 的「rc.4 复核」标注）。
> 一句话：把 deepseek-harness 的 web UI（`@deepseek-ai/dsh` 0.3.0-rc.4，即 `dsh web`）的设计语言——中性偏蓝的层次色、统一字号/圆角/间距刻度、细描边与克制阴影、统一焦点环与状态色——落成 CDX 自己的 CSS token 和组件类；交互上吸收 dsh 的可用性做法（键盘焦点、触达尺寸、对比度、一致性）。不复制 dsh 代码，不跟 dsh 版本。

## 1. 决策与 Ruling

- **方案 C**：只参考 deepseek-harness web UI（`@deepseek-ai/dsh` 0.3.0-rc.4）的 token 数值、控件几何与交互做法，用 CDX 现有零构建原生栈重写；token 值一次性抄定并注明来源版本，之后不追 dsh 更新。
- **Ruling 1（布局骨架不动）**：保留现有三栏 / 顶栏 / 步骤条 / 右栏标签 / 移动抽屉 / PWA 结构，不做 dsh 的居中对话列重排。
- **Ruling 2（单样式文件）**：不新建 `tokens.css`，全部在 `public/style.css` 内按段组织；避免改 `index.html` 与 68 处引用 `style.css` 的测试。
- **Ruling 3（深浅同时改）**：深、浅两套 token 同时落地，不留“浅色还是旧样式”的半成品状态。
- **Ruling 4（主按钮改单色）**：按 dsh 语义，主按钮底色改用 `label-primary`（浅色黑、深色白），蓝色只留给链接 / 焦点 / 选中 / info；这是相对 CDX 现状（蓝色主按钮）的刻意变化。
- **Ruling 5（不新增设置项）**：不做界面字号 / 密度开关；浏览器缩放照常可用。
- 歧义一律按最保守解释：不改功能行为、不改 DOM 结构、不改文案，除非下面明确列出。

## 2. 现状（量过的事实）

- `public/style.css` 4,221 行：颜色字面量散布（`#fff` 24 处、`rgba(...)` 143 处），浅色主题靠 100+ 条零散的字面量覆盖；
- 圆角 15 种（2–16px + 999px）、字号 10–20px 无刻度、`transition` 26 处各写各的；
- `focus-visible` 32 处，无统一 ring token；
- 深色底 `#2d2d34` 沿用 Freehand 主题；dsh 的中性偏蓝灰阶是 `#151517 / #232324 / #2c2c2e / #353638`；
- 已声明 3 组 `--dsw-alias-*` 供 dsh-auth 注入的实例徽标读取（`public/style.css:53-63`，这是 CDX 现有的 dsh-auth 集成，不是本次设计来源），当前是近似值；
- 53 个前端测试里 21 个读 `style.css` 做精确 CSS 契约断言；4 个断言了具体色值（`settings.test.mjs`、`cm-scrollbar-chrome.test.mjs`、`pwa-topbar.test.mjs`、`filetree.test.mjs`）。

## 3. 设计 token（deepseek-harness web UI 0.3.0-rc.4 → CDX）

> 设计来源全部取自 deepseek-harness（`@deepseek-ai/dsh` **0.3.0-rc.4**）的 web UI 包，**不是 dsh-auth**；核对方式：`~/.local/lib/node_modules/@deepseek-ai/dsh/node_modules/@deepseek-ai/` 下各 `dsh-client-ui-*` 包的 `src/**/*.css`：
> - `dsh-client-ui-theme/src/styles/design-platform.css`：颜色 token（浅/深两套）初值
> - `dsh-client-ui-theme/src/styles/base.css`：字体栈、圆角刻度、动效时长/缓动
> - `dsh-client-ui-theme/src/styles/focus.css` / `scrollbar.css` / `gradient-shadow-text.css`：焦点环、滚动条、描边+阴影+毛玻璃
> - `dsh-client-ui-primitives` 的 `Button` / `Input` / `Menu` / `MenuSurface` / `Modal` / `SegmentedTabs` / `Tag` / `StateDot` CSS：控件几何
> - `dsh-client-ui-sidebar` / `dsh-client-ui-layout`：侧栏内边距 8、行内边距 12、图标按钮 28×28 等布局尺寸
> - `deepseek-harness/docs/assets/ui-design-review`：对齐与分组原则
> - dsh-auth 仅在 §2 与兼容项里出现（CDX 现有的实例徽标集成），与本设计来源无关。

所有 token 在 `style.css` 顶部 `:root`（深色默认）与 `:root[data-theme="light"]` 各定义一次，名称用 `--cdx-*`；旧变量（`--bg`、`--panel`、`--text`、`--accent`…）保留为别名指向新 token，避免一次性改 4,000 行。

### 3.1 颜色

| 语义 | token | 深色 | 浅色 |
| --- | --- | --- | --- |
| 页面底 | `--cdx-bg-base` | `#151517` | `#ffffff` |
| 抬升层 1/2/3 | `--cdx-bg-layer-1/2/3` | `#232324` / `#2c2c2e` / `#353638` | `#ffffff` / `#ffffff` / `#ffffff` |
| 侧栏底 | `--cdx-bg-sidebar` | `#1b1b1c` | `#f9fafb` |
| 模块底（分段控件底） | `--cdx-bg-module` | `#353638` | `#f5f6f7`（rc.4 复核：`bg-module-platform` = neutral-bluish-60） |
| 菜单/浮层底 | `--cdx-bg-popover` | `rgba(48,49,54,.64)` + blur(40px) saturate(150%) | `rgba(252,253,254,.7)` + blur(40px) saturate(150%) |
| 描边 1–4 级 | `--cdx-border-1/2/3/4` | `rgba(255,255,255,.06/.12/.16/.20)` | `rgba(0,0,0,.04/.10/.12/.16)` |
| 文字 1–3 级 / caption 4 级 | `--cdx-text-1/2/3/4` | `#f9fafb` / `#cfd3d6` / `#adb2b8` / `#81858c` | `#0f1115` / `#61666b` / `#81858c` / `#adb2b8`（rc.4 复核：`label-caption` 浅色 = neutral-bluish-400） |
| 悬停 / 按下 | `--cdx-hover` / `--cdx-active` | `rgba(255,255,255,.08)` / `.14` | `rgba(38,49,72,.06)` / `.10` |
| 强调（链接 / 焦点 / 选中） | `--cdx-accent` | `#7aaaff` | `#4176e6` |
| 成功 / 警告 / 错误 / 完成 / 空闲 | `--cdx-success/warn/error/done/idle` | `#22c55e` / `#f59e0b` / `#f25a5a` / `#a78bfa` / `#545557` | `#22c55e` / `#f59e0b` / `#ec1313` / `#7c3aed` / `#d4d4d4` |
| 代码块底 / 横幅 / 行内码 | `--cdx-code-bg/banner/inline` | `#1b1b1c` / `#2c2c2e` / `#292929` | `#f9fafb` / `#f9fafb` / `#fafafa` |
| diff 增 / 删底、行号槽、标记 | `--cdx-diff-add-bg/gutter/mark` 等 | `#1f3124` / `#132016` / `#41c977`；`#3c1f1b` / `#28130e` / `#fa423e` | `#e6f4e7` / `#edf7ed` / `#01a241`；`#fce6e2` / `#fdece9` / `#ba2723` |
| 滚动条 1/2 级（悬停更深） | `--cdx-scroll-1/2` | `#3c3c3d` / `#545557`（悬停 `#545557` / `#65676b`） | `#e5e5e5`（悬停 `#d4d4d4`） |
| 选区 | `--cdx-select` | `rgba(59,130,246,.40)` | `rgba(59,130,246,.40)` |
| Toast / Tooltip | `--cdx-toast-bg` | `#43454a`，字 `#fff`，action `#7aaaff` | `#353638`，字 `#fff`，action `#7aaaff` |
| 遮罩 | `--cdx-mask` | `rgba(0,0,0,.50)` | `rgba(0,0,0,.24)` |

- 主按钮：`--cdx-button-primary-fill` = `--cdx-text-1`（浅色黑 / 深色白），文字 = `--cdx-bg-base`；悬停 10% 提亮 / 压暗。
- `--dsw-alias-*` 兼容变量（CDX 现有 dsh-auth 徽标集成读，非设计来源）保留，值改为与上表对应：`label-primary/secondary/tertiary`、`interactive-bg-hover`、`state-business-primary`、`state-success-primary`、`state-warn-primary`、`state-idle-primary`、`bg-layer-1`、`border-l1/l2`。
- 原有 `--accent`、`--danger`、`--warn`、`--ok`、`--link` 保留旧名，映射到新 token。

### 3.2 排版

- 文本栈：`-apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Helvetica Neue', Helvetica, Arial, sans-serif`。
- 等宽栈：`'SF Mono', 'JetBrains Mono', 'Fira Code', Consolas, 'Liberation Mono', Menlo, Courier, 'PingFang SC', 'Microsoft YaHei'`（**不写裸 `monospace` 尾巴**，避免 Windows 中文回落宋体）。
- 字号档只允许：11 / 12 / 13 / 14 / 16 / 18；行高只允许：16 / 18 / 20 / 22 / 24 / 28；字重 400 / 500。
- 正文 14/22，辅助 12/18，caption 11/16，弹窗标题 16/24，品牌字 18/24。
- `--mono` 保留给现有引用，值改为新等宽栈。

### 3.3 圆角、控件与间距

- 圆角只允许：4 / 8 / 12 / 16 / 20（xs–xl）+ 28（panel）+ `999px`（胶囊）；28 对应 dsh `--dsw-radius-panel`，只用于对话框/设置弹窗/输入栏卡片。
- 控件高度只允许：28（sm）/ 32（输入、搜索、下拉触发器）/ 36（md 按钮）。
- 图标按钮 28×28、圆角 8；触屏（`pointer: coarse`）命中框 ≥ 40×40（视觉尺寸不变，用 padding / 伪元素扩命中区）。
- 侧栏内边距 8px、行内边距 12px；间距刻度 2 / 4 / 6 / 8 / 12 / 16 / 20 / 24 / 32。
- 菜单卡片：padding 4px、行高 34px、min-width 144px、max-width `min(360px, 100vw - 24px)`、圆角 12（compact）/ 16（大菜单）。
- 对话框：圆角 28（rc.4 复核：`Modal.dialog` 用 `--dsw-radius-panel`）、内边距 22/24（header `22px 24px 12px`、底部 24）、块间距 20、宽 `min(380px, 100%)`（现有更宽的设置/选择器沿用各自宽度）。
- 分组原则（dsh 设计评审结论）：组间间距必须大于组标题到内容的间距；可见区与命中区分离。

### 3.4 描边、阴影、毛玻璃

- 细描边统一 0.5px（用 `box-shadow: inset 0 0 0 .5px` 或 `border: .5px`），颜色只取 `--cdx-border-1..4`。
- 三档阴影（rc.4 `--dsw-elevation-*`）：`--cdx-shadow-panel`（0 3px 8px rgba(0,0,0,.03) + 0 0 16px rgba(0,0,0,.02) + 0.5px 描边）、`--cdx-shadow-prominent`（0 3px 8px .04 + 0 0 20px .05 + 描边）、`--cdx-shadow-soft`（0 4px 16px .03 + 0 0 24px .03 + 描边，输入框/分段指示块用）；Toast 用 `--dsw-shadow-lv3` 等价（0 0 1px rgba(0,0,0,.2) + 0 0 4px rgba(0,0,0,.02) + 0 12px 32px rgba(0,0,0,.08)）；去掉现有零散阴影。
- 菜单/浮层走毛玻璃（`backdrop-filter: blur(40px) saturate(150%)`）；不支持时回落 `--cdx-bg-layer-3`。

### 3.5 动效

- 时长 100 / 200 / 300ms；缓动 `cubic-bezier(0.4, 0, 0.2, 1)`。
- 只过渡 `color / background-color / border-color / opacity / transform`，不触发布局；菜单与对话框进场 200ms，分段指示条 180ms。
- `@media (prefers-reduced-motion: reduce)` 关闭全部动画/过渡（保留状态即时切换）。

### 3.6 焦点与输入模态

- `:focus-visible { outline: 2px solid var(--cdx-accent); outline-offset: 2px }`；输入框改用 `:focus-within` 边框变色。
- 记录输入模态：指针操作后 `html[data-input-modality="pointer"]`，对非输入控件隐藏焦点环；键盘操作后移除。沿用 dsh 做法。
- 所有可交互元素（按钮、菜单项、下拉项、标签、行内操作、要点）可用 Tab 聚焦、回车/空格触发、Esc 关闭浮层。

### 3.7 滚动条

- 统一 5px 宽、透明轨道、thumb 用 `--cdx-scroll-1`（弹层内 `--cdx-scroll-2`），悬停更深。
- 两条互斥路径：WebKit 用 `::-webkit-scrollbar*`，Firefox 用 `@supports not selector(::-webkit-scrollbar)` 下的 `scrollbar-width/color`；token 在 `body` 上声明以便继承。
- 不动 CodeMirror 自己的滚动条（现有测试有约束）。

## 4. 组件收口（现有类 → 新 token）

| 组件 | 现有类 | 收口后 |
| --- | --- | --- |
| 主按钮 | `.btn.primary`、`.send`、设置里的主按钮 | 36 高、圆角 12、单色填充（§3.1）、禁用 0.4 |
| 次级 / 幽灵按钮 | `.btn`、`.btn.ghost`、`.new` | 36 / 28 两档，圆角 12 / 8，悬停 `--cdx-hover` |
| 图标按钮 | `.mini`、`.icon-btn` | 28×28、圆角 8、悬停填充、触屏扩命中区 |
| 下拉触发器 | `.dd-trigger`、`.stat-dd` | 32 高、0.5px 描边 `--cdx-border-4`、圆角 12、focus-within 变 accent |
| 菜单 | `.dd-menu`、`.ws-menu`、`.menu-pop`、`.ctx-menu`、`.file-pop`、`.skill-pop` | 统一卡片几何（§3.3）、毛玻璃 + prominent 阴影、行 34、悬停/选中 token、分组标题 12/18 tertiary |
| 分段控件 | `.diff-sides`、设置标签页 `.settings-tab` | dsh SegmentedTabs：容器 inset 4、`--cdx-bg-module` 底，指示块 `--cdx-bg-layer-3` + 0.5px 描边，选中 500 字重，180ms |
| 标签 / 胶囊 | `.badge`、`.pill`、`.stat-pill`、`#ver`、`#cli-ver` | 11/17 胶囊，tone：outline / neutral / success / info / warning / danger |
| 对话框 | `.modal > .dialog/.picker/.risk/.settings-dialog` | 遮罩 `--cdx-mask`、圆角 28（panel）、标题 16/24、按钮组右对齐、进场 200ms |
| 选择器 / 设置弹窗 | `#picker`、`#settings`、`#risk` | 同对话框；补齐焦点陷阱（现有 `#dialog` 已有 Tab 循环，其余缺） |
| Toast | `#toast` | 深色浮层（§3.1）、圆角 12、字 13/20、action accent |
| 搜索框 | `.search-box` | 32 高、底部 hairline、清除按钮 24×24、Esc 清空/关闭 |
| 侧栏行 | `.ws-row`、`.thread-item` | 行高 30–32、悬停 `--cdx-hover`、选中用 `--cdx-bg-layer-1/2` 填充（不用蓝色），行内按钮 `:hover, :focus-within` 显示 |
| 状态点 | `.agent-dot`、`.unread-dot`、`.spin` | dsh StateDot 语义（rc.4：`done` 用 success 色、`warning`、`error`、`idle`）+ 统一 6px 芯 / 10px 槽；紫罗兰 `--cdx-done` 留给完成类标签/徽标（dsh `state-done-primary` 用在这些地方） |
| 代码 / 命令块 | `.code-block`、`.cmd-detail`、`.out`、`.md pre` | `--cdx-code-bg/banner`、0.5px 描边、圆角 8、复制按钮 tertiary |
| diff | `.diff-line`、`.chg-kind` | §3.1 diff 三色；行号槽、增删标记按 token |
| 输入框 | `#input`、`#thread-search`、`#picker-input` | 14/22（触屏 16px 防缩放）、placeholder tertiary、focus-within 边框 accent |
| Markdown | `.md` | 字号/行高按 §3.2；引用、表格、行内码、链接全部走 token |

## 5. 好用（交互）改动

1. **键盘焦点可见且只在该出现时出现**：统一焦点环 + 输入模态（§3.6）。验收：Tab 走一圈，每个可点控件有可见焦点；鼠标点击后不出环。
2. **行内操作键盘可达**：`.ws-acts`、`.thread-item` 操作、`.fp-row` 操作在 `:focus-within` 也显示（当前仅 `:hover`）。
3. **触屏目标与缩放**：`@media (pointer: coarse)` 下图标按钮命中 ≥ 40×40；输入框字号 16px（防 iOS 聚焦放大）。
4. **弹窗键盘行为一致**：打开时焦点进首个可聚焦控件、Tab 循环困在弹窗内、Esc 关闭、关闭后焦点回触发元素。`#dialog` 已有 Tab 循环，`#settings` / `#picker` / `#risk` 补齐。
5. **菜单键盘行为一致**：打开即聚焦首项、↑/↓ 移动、Enter 触发、Esc 关闭并把焦点还给触发器。
6. **可读性**：正文与交互文字对比度 ≥ 4.5:1，辅助 caption ≥ 3:1（深浅两套都量一次）。
7. **降级**：`prefers-reduced-motion` 下无动画。
8. **状态一致**：连接中 / 断开 / 等待审批 / 运行中 / 完成 使用同一套状态 token 与状态点，深浅主题下都能一眼区分。
9. **Markdown 可读性**：段距、引用、表格边框、行内码用 token（修掉浅色主题下零散色值造成的低对比）。

## 6. 文件级改动

- `public/style.css`（主体）
  - 顶部重排为：`:root`（深色 token）→ `:root[data-theme="light"]`（浅色 token）→ base / 排版 → 布局 → 组件 → 焦点 / 滚动条 / 动效；
  - 旧变量保留为别名；删除浅色主题 100+ 条零散字面量覆盖，集中到 token 块；
  - 组件收口按 §4 的 15 行逐项做，保留现有类名与 DOM 结构。
- `public/app.js`（小）
  - 输入模态标记（pointerdown → data-input-modality="pointer"，keydown Tab → 移除）；
  - `#settings` / `#picker` / `#risk` 的 Tab 循环与初始焦点（沿用 `#dialog` 现有写法）；
  - 如有：菜单键盘导航补齐（`ArrowUp/Down/Enter/Esc`），不改现有行为。
- `public/index.html`：不改（如需初始 `data-input-modality` 由 JS 运行时写）。
- 测试
  - 更新 4 个断言旧色值的测试（`settings.test.mjs`、`cm-scrollbar-chrome.test.mjs`、`pwa-topbar.test.mjs`、`filetree.test.mjs`）与其它因 token 化失效的精确断言（以 `node --test` 报错为准，逐条更新，不删断言）；
  - 新增 `public/design-tokens.test.mjs`：断言深/浅两套 token 同名齐全、组件只使用允许的圆角/字号档、`--dsw-alias-*` 兼容变量存在、reduced-motion 与 focus-visible 规则存在、token 块外不新增颜色字面量（对存量条数设上限白名单，只降不升）。
- `docs/usage.md`：仅当键盘/触屏行为有可见变化时补一句。
- `CHANGELOG.md` / `RELEASE_NOTES.md`：发版流程再写，不在本 spec 动。

## 7. 实施顺序（每步 TDD）

1. **Phase 1 Token 层**：写 `design-tokens.test.mjs`（先红）→ 加 token 与旧变量别名 → 页面视觉不变、测试全绿。
2. **Phase 2 组件层**：按 §4 顺序（按钮 → 输入/搜索 → 菜单 → 弹窗/Toast → 标签 → 分段 → 侧栏行/状态点 → 代码/diff → Markdown → 滚动条），每项先改/加断言再改 CSS。
3. **Phase 3 交互层**：§5 的 1–8（输入模态、行内操作 focus-within、触屏命中区、弹窗/菜单键盘、reduced-motion、对比度复核）。
4. **Phase 4 回归**：`node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx`；深/浅 × 桌面（≥1280）/ 手机（390）截图核对；键盘走查。

## 8. 验收标准

1. 深、浅两套 token 与 §3 表一致；`style.css` 的颜色字面量只出现在 token 块（存量例外只减不增，由测试锁定）。
2. 圆角只用 4/8/12/16/20/28（panel）/999；字号只用 11/12/13/14/16/18；按钮高度只用 28/32/36；宽度 0.5px 细描边统一。
3. 键盘走查通过：每个交互元素 Tab 可聚焦且有可见焦点；菜单/弹窗完全键盘可操作；Esc 关闭；焦点归还。
4. 触屏（`pointer: coarse`）：图标按钮命中 ≥ 40×40；输入框 16px。
5. 对比度：正文与交互文字 ≥ 4.5:1；辅助 caption ≥ 3:1；深浅两套均满足。
6. `prefers-reduced-motion` 下无动画/过渡。
7. CDX 现有 dsh-auth 实例徽标在深/浅两套下仍可读（`--dsw-alias-*` 兼容变量值正确；这是兼容约束，不是设计来源）。
8. 无功能回归：`node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 全部通过；既有测试的旧色值断言按新 token 更新，不删除行为断言。
9. 仍是零构建静态文件：不新增 npm 依赖、不引入打包、不复制 dsh 代码。

## 9. 非目标

- 不引入 React / Vite / TypeScript；不复制 dsh 的组件代码或构建产物；不追 dsh 版本。
- 不改布局骨架与交互模型（三栏、顶栏、步骤条、右栏标签、移动抽屉、PWA）。
- 不改后端接口、数据结构、CDX 现有的 `dsh-auth` 集成 / 子路径挂载 / CSP / PWA 契约。
- 不新增设置项、不改文案、不改会话/文件/审批等功能逻辑。
- 不做 dsh 的插件面板、主题字体下载、内容字号偏好等。
