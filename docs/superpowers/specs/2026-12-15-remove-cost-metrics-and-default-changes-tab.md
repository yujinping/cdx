# 删除全部花费统计与「显示花费指标」设置 + 右栏「变更」标签默认选中

## 1. 需求

1. 设置 → 常规 里去掉「显示花费指标」这一行（`#settings-money`）。
2. 输入框下方由它控制的两个胶囊「本轮 ¥」「累计 Σ」（`#stat-cost` / `#stat-total`）一并删除，不再有「显示 / 隐藏」开关。
3. **花费统计全部删除**：「优化」Tab 里的「当前会话」统计整段（缓存命中 / 本轮估算 / 会话累计 / 会话缓存已省）删除；金额估算代码（价格×token 的换算、本轮/会话金额累计、本地金额缓存、格式化金额）全部删除，不只是隐藏。
3a. `/cost` 自定义斜杠命令一并删除：命令集、处理分支、`/help` 文案与斜杠命令面板条目都不再出现。
4. 右栏「变更」标签默认选中：在「变更」标签存在且用户没有保存过右栏标签偏好时，打开右栏 / 重置标签默认选中「变更」；「变更」不可用时才回到「文件」。用户手动点过别的标签后仍尊重保存的偏好。
5. 开启「右侧栏显示『变更』」设置后新插入的「变更」标签，在无已保存偏好时直接选中。

## 2. 范围与 Ruling

**删除（金额 / 花费统计）**
- `#settings-money` 设置行、`#stat-cost` / `#stat-total` 胶囊、`moneyVisible()`、`paintCost()` 及其所有调用点、`settings-money` change 监听、`syncSettingsUi()` 的 money 行、`storage` 监听里的 `show-money` 分支、`localStorage` 的 `show-money` 键、`style.css` 的 `.cost-cny`、`window.__cdxDebug` 的 `paintCost` 导出。
- 「优化」Tab 的 `renderCostStats()` 与「当前会话」`<section>`（含当前模型无价格的提示）。
- 金额估算代码：`COST_PER_MILLION`、`costModelName`、`costPriceFor`、`costPeriod`、`breakdownCost`、`costOfUsage`、`costForThread`、`sessionCost`、`fmtMoney`、`fmtMoney3`、`localStorage` 的 `costbase:*` 与 `turncost:*`。
- 样式：`.cost-stats`、`.cost-stat`（含其响应式规则）。
- `/cost` 斜杠命令：`SLASH_COMMANDS` 里的 `'/cost'`、`runSlash` 的 `/cost` 分支、`/help` 可用命令文案、斜杠命令面板的 `/cost` 条目。

**保留（不是花费统计）**
- 「优化」Tab 本身、「配置体检」「价格与写入」两段、`/api/cost`、`pricing.json`、`costPricingData()` / `state.costPricing`（「价格与写入」展示用）与 `costPanel` 的读取/应用配置逻辑；`openCostPanel()` 只被 `/cost` 命令使用，随命令一并删除（设置 → 优化 直接走 `switchSettingsTab('cost')`）。
- 分支栏用量胶囊的「缓存命中」：依赖按轮聚合的 token 数（`input` / `cached` / `output`），与金额无关。把原 `turnCost` 记录精简为纯 token 的 `turnUsage`：`state.turnUsage`、`beginTurnUsage`、`updateTurnUsage`、`finishTurnUsage`、`loadTurnUsage`、`currentTurnUsage`，`localStorage` 键改为 `turnusage:<threadId>`（只存 input/cached/output/at；旧 `turncost:*` 不再读取，残留无害）；`cacheHitStat()` 改用它。
- `state.usage`、用量胶囊（累计 tok / 缓存命中 / 上下文）与 `cacheHitOf` 不变。

**默认选中**
- 「默认选中」只在**没有已保存 `fp-tab` 偏好**或保存值对应的标签不存在时生效；用户显式点过「文件」后保存 `fp-tab=files`，后续继续打开「文件」。

## 3. 实现要点

- `public/fptabs.js` 新增纯函数 `defaultFpTab(tabs, saved)`：`saved` 在 `tabs` 中存在则返回它；否则存在 `id === 'changes'` 的标签就返回 `'changes'`，再否则 `'files'`，最后第一个标签的 id（空列表返回 `''`）。
- `public/app.js`：`fpSeedTabs()` 的 `want` 改为 `LS.get('fp-tab', '')`，命中失败时回退 `defaultFpTab(fp.tabs, '')`；`applyChangesTabSetting()` 开启并补回「变更」标签后，若 `LS.get('fp-tab')` 为空则选中 `changes`（已有保存值不动）；`removeChatTab()` 的回退改用 `defaultFpTab`。
- `turnCost` → `turnUsage` 的重命名与精简贯穿事件处理（`turn/started`、`turn/completed`、`thread/tokenUsage/updated`）、`resumeThread`、`newThread`、`startTurn` 和 `?debug` 导出。

## 4. 文件级改动

- `public/index.html`：删 `#settings-money` 设置行、`#stat-cost` / `#stat-total` 两个胶囊。
- `public/app.js`：删金额估算/显示代码与调用点；`turnCost` 改 `turnUsage`；改 `fpSeedTabs` / `applyChangesTabSetting` / `removeChatTab`。
- `public/style.css`：删 `.cost-cny`、`.cost-stats`、`.cost-stat`。
- `public/fptabs.js`：新增 `defaultFpTab`。
- `public/fptabs.test.mjs`：`defaultFpTab` 用例（无偏好选 changes、有偏好尊重、changes 不存在回退 files、空列表）。
- `public/settings.test.mjs`：断言设置里没有 `settings-money`；`index.html` 无 `stat-cost`/`stat-total`；`app.js` 无 `paintCost`/`moneyVisible`/`renderCostStats`/`costOfUsage`/`costForThread`；`style.css` 无 `.cost-stats`/`.cost-cny`。
- 本 spec。

## 5. 验收标准

1. 设置 → 常规 不再出现「显示花费指标」，滚动区其余设置行不变；输入框下方不再有「本轮 ¥」「累计 Σ」胶囊，团队 / 用量统计胶囊照常。
2. 「优化」Tab 仍可从设置打开，只有「配置体检」「价格与写入」两段，没有「当前会话」花费统计；应用配置按钮照常工作；输入 `/cost` 不再作为命令执行，命令面板与 `/help` 里也没有它。
3. 分支栏用量胶囊的「缓存命中」仍显示「本轮 / 上轮 / 本次请求」聚合口径。
4. 启用「右侧栏显示『变更』」后首次打开右栏默认选中「变更」（无已保存 `fp-tab`）；手动点「文件」后再次打开保持「文件」；未启用「变更」时默认仍是「文件」。
5. `node --test public/*.test.mjs`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 6. 验收记录（2026-12-15）

- `node --test public/*.test.mjs`：287 通过（新增 `fptabs.test.mjs` 的 `defaultFpTab` 2 项、`settings.test.mjs` 的删除断言）。
- `go vet ./...`、`go test ./...`：通过（后端未改）。
- `go build -o cdx ./cmd/cdx` 通过，已安装 `/usr/local/bin/cdx`（0.16.0）。
- 实现文件：`public/app.js`、`public/fptabs.js`、`public/fptabs.test.mjs`、`public/index.html`、`public/style.css`、`public/settings.test.mjs`。
- 待人工确认：设置 → 常规 无花费指标行、输入框下方无 ¥ 胶囊；设置 → 优化 只有「配置体检」「价格与写入」；`/cost` 不再生效；右栏默认选中「变更」。
