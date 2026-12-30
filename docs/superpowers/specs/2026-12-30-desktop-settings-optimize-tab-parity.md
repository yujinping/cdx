# Desktop 设置「优化」Tab 对齐 Web UI

> 状态：**已批准 · 已实现** · 2026-12-30 · 分支 `refactor/kernel-viva`
>
> 一句话：上一轮只给「优化」Tab 补了滚动容器，内容仍是旧版卡片式布局；本轮按 Web 的
> `#pane-cost` 结构与 CSS 逐项对齐：副标题、分组标题、三列行、状态胶囊、右侧数值、价格说明、
> 底部操作栏，并去掉优化 Tab 不该有的「完成」。

## 1. 现状与真实截图证据

Web 基准（Chrome 1680×958，`http://127.0.0.1:5299`，设置 → 优化）：
`/tmp/web-optimize.png`、`/tmp/web-optimize-bottom.png`。
Desktop 对照（`/Applications/cdx-desktop.app` 0.16.19）：`/tmp/gutter3-optimize.png`、
`/tmp/gutter3-optimize-scrolled.png`。

| 区域 | Web（`#pane-cost`） | Desktop（当前） |
| --- | --- | --- |
| 副标题 | 标签下固定一行 `aliyun-bailian · deepseek-v4.1-flash-1214 · ~/.codex/config.toml`，12px `--muted-2`，不随内容滚动 | 无 |
| 分组标题 | `配置体检` / `价格与写入`：11.5px 半粗、`--muted`、下边距 8 | `配置体检` 13.5px 粗体正文色 |
| 行容器 | 无卡片背景；行间 1px `--border-soft` 分隔线（首行无），上下 10px | 每项一张 `Card` 底、`Pad(10)` 的卡片 |
| 行结构 | 三列：18px 复选框 / 主列（标题 + why）/ 右侧数值列，gap 8，顶对齐 | 标题行 + 「当前：」「建议：」「why」三行 |
| 复选框 | 无文字；只读项也画复选框但 `disabled`（35% 不透明）；整行是 `<label>` | 文字「应用此项」；只读项不画复选框 |
| 标题 | 名称 13px 常规 + `key` 11.5px mono muted + 状态胶囊（`已符合`/`与建议不同`/`未设置`/`只读`） | 名称粗体 + 原始状态 `ok`/`different` |
| why | 12px `--muted-2`，标题下 3px，行高 1.55 | 普通正文 13.5px |
| 数值 | 右列 12px mono：`当前值` + 可编辑时 `→ 建议值`（accent）；数字缩写 `10.0k` / `200.0k` / `32.8k` / `1.0M` | 两行「当前：10000 tokens」「建议：16384 bytes」，不缩写 |
| 价格与写入 | `价格：内置 · CNY/百万 tokens · 忙时 8:00–22:00 · Asia/Shanghai`、`覆盖文件：…`、`写入目标：…，写前备份到 …。`、粗体 `为避免当前会话缓存失效，应用后不热加载，新会话生效。` | 模型 / 提供方 / 价格来源 / 配置文件四行 |
| 操作栏 | 面板底部固定（不随内容滚动）：左 `缓存破坏提醒` 复选框，右 ghost `重新检查` + primary `应用选中项（N）`；N=0 时文案无括号数字且禁用 | 在滚动内容中间；primary `应用选中项（N）`（N=0 也显示） + small `重新检查`，下方 Switch `缓存破坏提醒` |
| 完成按钮 | 优化 Tab 没有「完成」（只有常规 Tab 的 `.dialog-actions` 有） | 弹窗 footer 恒有「完成」 |

## 2. 目标与非目标

**目标**

1. Desktop「优化」Tab 的结构、层级、文案、字号、颜色、间距与 Web `#pane-cost` 一致（完整复刻
   第 3 节的每条）。
2. 顶部副标题与底部操作栏固定，只有中间 `cost-body` 滚动；滚动条沿用 12px 槽位规则。
3. 数值格式与 Web `fmtNum` 一致（≥1e6 → `x.xM`，≥1e3 → `x.xk`，否则原样）。
4. 不改 Web、不改后端 `/api/cost`、不改「常规」Tab 与设置弹窗的宽度/高度/标签栏。

**非目标**

- 不改常规 Tab 的任何行（其布局已单独对齐）。
- 不实现 Web 的整行 `<label>` 点击（桌面只点复选框）；不引入 Web 的 tooltip `title`。
- 不引入输入框（`模型上下文窗口` 等仍只读展示）。
- 不改「应用选中项」/「重新检查」/「缓存破坏提醒」的既有调用逻辑与接口。

## 3. 对齐后的行为

### 3.1 顶部副标题 `#cost-sub`

- 位置：标签页分隔线下方、滚动区上方，固定不滚动。
- 内容：`provider · model · shortPath(configPath)`，逐项过滤空值；全空时显示
  `读取当前会话与 Codex 配置`。`shortPath` 复用现有 `shortPath()`（`/Users/x` → `~`）。
- 样式：12px、`muted2()`、单行省略。

### 3.2 滚动区 `.cost-body`

外层 `vui.Scroll().FillWidth().Grow(1)` + `.PadRight(scrollbarGutter).AlwaysScrollbars()`，
内部 `Column().FillWidth().Gap(18)`（Web `gap: 18px`），两个 section：

1. **配置体检**（`.cost-sec`）
   - 标题：`配置体检`，11.5px、半粗、`t.MutedForeground`，下边距 8。
   - 无项时：`没有需要检查的配置项`，12px、`muted2()`。
   - 每项一行 `.cost-row`：
     - 上下 10px，行间 1px `borderSoft()` 分隔线（首行无分隔线且上边距 0）。
     - 三列：复选框（18px 列，顶对齐 +5px）｜主列 `Grow(1)`｜数值列（`Shrink(0)`，不换行）。
     - 复选框：可编辑 → `vui.Checkbox(checked, "")`；只读 → 同一复选框 `.Disabled(true)` 且整体
       35% 不透明效果（用 `tint(t.MutedForeground, ...)` 近似）；与 `m.settings.costChecks` 绑定。
     - 主列标题行：名称 13px 正文色 + `key`（`item.Key`）11.5px `.Mono()` `t.MutedForeground`
       + 状态胶囊 `.cost-badge`：
       - 文案 `ok → 已符合`、`unset → 未设置`、`different → 与建议不同`、`info → 只读`、空 → 只读。
       - 胶囊：圆角 999、1px 边框、11px、内边距 1×7；
         `ok` 用 `#4ade80` + 7%/32% 透明底边；`different`/`unset` 用 `t.Warning` + 7%/34%；
         `info` 用 `muted2()` + `t.Border` 透明底。
     - 主列 why：`item.Why` 非空时 12px `muted2()`，行高 18.6（≈1.55），标题下 3px，占满主列宽换行。
     - 数值列：`formatConfigValue(item.Current, item.Unit)`，12px `.Mono()`、`textDim()`；
       若 `item.Editable` 且 `Recommended` 非空/非 null：再加 `→ ` + 建议值，accent 色（`t.Primary`）。
2. **价格与写入**（`.cost-sec`）
   - 标题同样式：`价格与写入`，下边距 8。
   - 说明块（`.cost-note`，12px `muted2()`，行高 1.65），4 行：
     1. `价格：{内置|本地覆盖} · {Currency}/百万 tokens · 忙时 {PeakStart}:00–{PeakEnd}:00 · {Timezone}`
        （`Source == "override"` → 本地覆盖，否则内置；`Note` 非空时追加 ` · {Note}`）；
        `Pricing` 全空时 `未找到价格表`。
     2. `覆盖文件：` + `shortPath(Pricing.File)`（code：11.5px `.Mono()`、`textDim()`）。
     3. `写入目标：` + `shortPath(ConfigPath)` + `，写前备份到 ` + `shortPath(BackupsDir)` + `。`
        （两段路径同 code 样式）。
     4. `为避免当前会话缓存失效，应用后不热加载，新会话生效。` 粗体、`textDim()`。

### 3.3 底部操作栏（固定，不滚动）

- 位于滚动区下方、弹窗 body 底部（Web `.settings-pane .dialog-actions { margin-top:auto;
  padding-top:20px }` + `.cost-actions { align-items:center; margin-top:14px }`）。
- 一行 `Row().FillWidth().Items(Center).Gap(8)`：
  - 左：`vui.Checkbox(&m.settings.cacheBreakWarn, "缓存破坏提醒")`，12px、`t.MutedForeground`；
    变化时照旧 `m.S.SetCacheBreakWarn` + `syncLocalFrom`。
  - 中间：`Row().Grow(1)` 撑开。
  - 右：`vui.Button("重新检查").Ghost()`（非 Small）；primary
    `应用选中项（N）`（N>0）/ `应用选中项`（N=0，`.Disabled(true)`）。
  - 两个按钮的既有回调不变。

### 3.4 弹窗 footer

- 优化 Tab：不再声明「完成」按钮（Web `#pane-cost` 无 `.dialog-actions` 的完成按钮）。
- 常规 Tab：保持「完成」不变。

### 3.5 数值格式

- `formatConfigValue` 对 JSON 数字使用 Web `fmtNum`：`>=1e6` → `%.1fM`，`>=1e3` → `%.1fk`，
  否则原样；单位仍追加在末尾（`10.0k tokens`、`32.8k bytes`、`1.0M`）。
- 非数字（字符串/布尔/对象）保持现状。

## 4. Ruling

- **Ruling 1**：以 Web 的 DOM 结构和 `public/style.css` 数值为唯一基准；`--muted-2`/`--text-dim`/
  `--border-soft` 用已有 `muted2()`/`textDim()`/`borderSoft()`，`--accent` 用 `t.Primary`。
- **Ruling 2**：只读行的复选框保留并禁用（Web 也是 `disabled`），不隐藏。
- **Ruling 3**：状态胶囊文案用 Web `costStatusText` 的中文；原 `ok`/`different` 英文不再出现。
- **Ruling 4**：副标题的 provider/model 只用 `/api/cost` 响应字段（桌面没有 Web 的
  `state.boot` 兜底），空则回退「读取当前会话与 Codex 配置」。
- **Ruling 5**：整行 `<label>` 点击不在本轮（桌面用独立复选框），避免给整行加无标签 hit。
- **Ruling 6**：操作栏仍走 `vui.Modal` 的 footer 槽位（声明一个 `FillWidth` Row），这样
  「优化」不显示「完成」时 body 高度与 Web 一致；若 footer 空槽会挤占高度，则改为 pane 内底部行。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/settingspanel.go` | 重写 `settingsOptimizeTab` / `settingsOptimizeBody`：副标题、分组、行、胶囊、数值列、说明块、操作栏；footer 按 Tab 决定是否显示「完成」 |
| `desktop/ui/diagnostics.go`（`formatConfigValue`） | 数字按 Web `fmtNum` 缩写 |
| `desktop/ui/overlays_test.go` | 更新/新增优化 Tab 对齐断言（见第 6 节） |
| `desktop/ui/scrollbar_test.go` | `TestSettingsOptimizeTabScrollsAndClips` 改以滚动视口而非「完成」按钮为锚 |

不动 `public/`、`api/`、`internal/`、`cmd/`、`go.mod`、`AGENTS.md`、发布文件、其他 `desktop/ui/*.go`。

## 6. 测试计划（先写失败测试）

1. 新增 `TestSettingsOptimizeTabMatchesWeb`（`desktop/ui/overlays_test.go`）：
   - 副标题文本 `provider · model · ~/.codex/config.toml`（`shortPath` 生效）；
   - 分组标题 `配置体检` / `价格与写入` 存在；
   - 行标题含 `key`（mono）与中文状态胶囊：`已符合`、`与建议不同`、`只读`（不再出现 `ok`/`different`）；
   - 数值列 `10.0k tokens → 10.0k tokens`（可编辑）与 `1.0M`（只读、无箭头）；
   - 价格说明四行文本（`价格：内置 · CNY/百万 tokens · 忙时 8:00–22:00 · Asia/Shanghai`、
     `覆盖文件：`、`写入目标：…，写前备份到 …。`、粗体提醒）；
   - 操作栏含 `缓存破坏提醒`、`重新检查`、`应用选中项（1）`；0 选中时为 `应用选中项` 且 disabled；
   - 优化 Tab 无 `完成` 按钮；切回常规 Tab 仍有 `完成`。
2. 更新 `TestSettingsOptimizeTabLoadsCostAndApplies`：点击目标改为新布局下的标签
   （`应用选中项（1）`、`重新检查`、`缓存破坏提醒` 保持不变），必要时先滚动。
3. 更新 `TestSettingsOptimizeTabScrollsAndClips`：不再查找 `完成`；断言滚动视口顶部 ≥ 副标题底部、
   底部不越过弹窗底边。
4. 回归：`cd desktop && go vet ./... && go test ./...`（`TestFILES01` 既有无关失败）、
   根 `go vet ./... && go test ./...`、`node --test public/*.test.mjs`。

## 7. 验收标准

1. Orca 真实窗口截图：Chrome Web 与 CDX Desktop 同尺寸、同浅色主题下截「设置 → 优化」，
   副标题、分组、行（复选框/标题/key/胶囊/why/数值）、价格说明、底部操作栏的位置与样式对齐；
   字体大小、颜色、间距肉眼无差异。
2. 滚动仅发生在中间内容区；副标题与操作栏固定。
3. 常规 Tab 不受影响（「完成」仍在）。
4. 自动化测试通过；构建并安装 CLI 与 Desktop app/dmg；未获确认前不提交、不推送。

## 8. 验收记录

- 实现（2026-12-30）：
  - `desktop/ui/settingspanel.go`：`settingsOptimizeTab` 改为「固定副标题 + 滚动 `.cost-body`」；
    新增 `costSectionTitle` / `costRow` / `costBadge` / `costPricingNote` /
    `settingsOptimizeActions`；`settingsModal` 的 footer 在优化 Tab 改走操作栏（无「完成」）。
    行标题 14px（Web 正文 14px）、key 11.5px mono、状态胶囊 11px、why 12px muted2、
    数值 12px mono textDim、建议值 accent。
  - `desktop/ui/diagnostics.go`：`fmtConfigNumber` 复刻 Web `fmtNum`（`2048`→`2.0k`、
    `10000`→`10.0k`、`1000000`→`1.0M`）。
  - `settingsState` 新增 `costUnchecked` 作为无草稿行的禁用复选框占位。
- 测试：
  - 新增 `TestSettingsOptimizeTabMatchesWeb`（副标题、分组、key、中文胶囊、数值缩写与箭头、
    价格说明、操作栏、优化无「完成」/常规有「完成」）；
    `TestSettingsOptimizeApplyDisabledWithoutSelection`（0 选中时无括号数字且禁用）。
  - `TestFormatConfigValue` 按新契约更新（`2048` → `2.0k` 等）。
  - `TestSettingsOptimizeTabScrollsAndClips` 改以「重新检查」按钮为页脚锚点。
  - `cd desktop && go vet ./... && go test ./...`（仅既有无关 `TestFILES01` 失败）、根
    `go vet ./... && go test ./...`、`node --test public/*.test.mjs`（499）通过。
- 真实截图：`/tmp/parity-desktop-optimize.png`（Desktop 0.16.19，优化 Tab）与
  `/tmp/web-optimize.png`（Chrome Web UI 同窗口尺寸/主题）对比：副标题、分组标题、三列行、
  复选框、key、状态胶囊、why、右侧数值与箭头、分隔线、右下操作栏位置一致；对照 Web 后把行
  标题从 13px 调到 14px（Web body 14px）。14px 后的最终复拍因本机锁屏未完成，解锁后可补拍。
- 构建安装：`/usr/local/bin/cdx` 0.16.19；`desktop/dist/cdx-desktop.dmg` +
  `/Applications/cdx-desktop.app`（旧版备份 `/tmp/cdx-desktop.app.bak-*`）。
