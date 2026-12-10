# 规格：分支行里的「用量」胶囊——累计 tok / 缓存命中 / 上下文三选一

> 状态：**已批准并实现** · 2026-12-10 · 只改前端（`public/`）+ README
> 批准的形态：菜单每项一行，同时显示具体数值；其余按本 spec。

**一句话：** 分支行里的缓存命中胶囊改成可点：弹出菜单列出「累计 tok / 缓存命中 / 上下文占比」，每项一行带当前值，只能选一个，选中的显示在胶囊里（上下文只显示百分比）；输入框下方的 `tok/s` 连同计算代码一起删除。

---

## 0. 现状（改动前）

| 指标 | 位置 | 代码 |
| --- | --- | --- |
| 轮次 `12 轮` | 分支行右侧 | `#stat-turns` |
| 累计 tok · 缓存命中 | 分支行右侧，同一胶囊用 `·` 分隔 | `#stat-cache`（`#stat-tokens` / `#stat-sep` / `#stat-cache-hit`） |
| 上下文 `上下文 42.3%` | 输入框下方 `.hint`（≤820px 整行隐藏） | `#stat-ctx` |
| `xx tok/s` | 输入框下方 `.hint`（同上） | `#stat-speed` |

问题：手机上 `.hint` 整行隐藏，上下文占比看不到；三项用量并排会挤掉分支名；`tok/s` 与用户要做的决定（压缩上下文、省缓存）无关。

---

## 1. 目标 / 非目标

**目标**

1. 分支行用量胶囊三选一：`累计 tok`、`缓存命中 x%`、上下文百分比（`42.3%`，不写「上下文」三个字，靠环形图标 + 悬停说明）。
2. 点胶囊弹出菜单，**每项一行**：`累计 tok 1.2M` / `缓存命中 73%` / `上下文 42.3%`，选中项 ✓；选另一项即替换显示。
3. 选择存 `localStorage`（`statPick`），刷新、切会话保持；默认显示上下文占比。
4. 分支行一行最多是「分支名 + N 轮 + 一个用量胶囊」，390px 宽不溢出。
5. 删除 `#stat-speed` 与整条速度计算链路，不留死代码。
6. 上下文阈值颜色不变：`≥75%` warn、`≥92%` bad。
7. 详细口径放在触发器 `title` 里（输入 token 明细 / 窗口），不占菜单行高。

**非目标**

- 不改 `contextStat()` / `cacheHitStat()` / 花费 / 团队的口径。
- 不改 `#stat-turns`、`#stat-cost`、`#stat-total`、`#stat-team`。
- 不让轮次进菜单；不做两项同显、自定义顺序。
- 不改服务端 / SSE / 历史分页。

---

## 2. 形态

```
  [master ⌄]                       [12 轮]  [◔ 48.4% ⌄]

                                   ↑ 点开（每项一行，带当前值）：
                                   ┌──────────────────────┐
                                   │ 累计 tok 1.2M        │
                                   │ 缓存命中 73%         │
                                   │ 上下文 48.4%      ✓  │
                                   └──────────────────────┘
```

- 换选后胶囊变为 `[1.2M tok ⌄]` 或 `[缓存命中 73% ⌄]`；上下文项带环形进度（`stroke-dasharray` 随占比）。
- 菜单每一项左侧都有图标：累计 tok = 数据库圆柱、缓存命中 = 芯片（内存条），上下文 = 环形进度；避免文字列表太单调，也避免缓存命中被误读成「刷新/重试」。
- 复用 `.dd` / `.dd-menu` / `.dd-item`（向上弹出、点外部关闭、键盘可达），行高 40px。

---

## 3. 交互与状态

| 场景 | 行为 |
| --- | --- |
| 三项都有值 | 显示 `statPick` 记住的那项；没存过时显示上下文占比 |
| 选中的那项暂时没值 | 降级显示第一个有值的项，**不覆盖**保存值；数据回来后自动切回 |
| 三项都没值 | 胶囊 `hidden`；分支行照旧显示分支 / 轮次 |
| 只有一项有值 | 显示该项，胶囊 `disabled`（无菜单、不进 Tab 序列） |
| 选另一项 | 写 `statPick`、关闭菜单、焦点回胶囊、图标与文字立即更新 |
| 流式收到 `thread/tokenUsage/updated` | `paintStats()` 重建选项（菜单开着时只更新数值） |
| 键盘 | `Enter`/`Space` 打开、`↑`/`↓` 移动、`Enter` 选中、`Esc` 关闭还焦点 |
| 读屏 | 触发器 `aria-haspopup="listbox"`、`aria-expanded` 同步；`aria-label` 形如「用量：缓存命中 73%」 |

文案：

| value | 胶囊 | 菜单一行 | 图标 | title |
| --- | --- | --- | --- | --- |
| `tokens` | `1.2M tok` | `累计 tok 1.2M` | 圆柱 | `本次会话累计 1,234,567 tokens` |
| `cache` | `缓存命中 73%` | `缓存命中 73%` | 双环箭头 | `本轮输入 98.0k tokens：缓存 85.0k / 未缓存 13.0k，命中 73%…` |
| `ctx` | `48.4%`（满则 `100%`） | `上下文 48.4%` | 环形进度 | `本轮输入 62.0k / 128.0k tokens（不含生成输出）` |

---

## 4. 实现（已落地）

1. 纯函数模块 `public/stats.js`：`fmtTokens`、`pctLabel`、`usageChoices`（三项文案 + `available` + `tone` + 菜单图标 `icon`）、`resolveStatPick`（保存值优先 / 降级 / 全空）、`usageIcon`。缓存图标是芯片轮廓 + 引脚，不再用环形刷新箭头。测试 `public/stats.test.mjs`。
2. `paintStats()`：算 `hit/ctx/tokens` → `usageChoices()` → `resolveStatPick(LS 'statPick' || 'ctx')` → `ddUsage.setOptions(可用项, pick)` + `setDisabled(可用项 < 2)` + 设置 `#stat-usage` 的 warn/bad。
3. `createDropdown()` 扩展（向后兼容）：`iconFor(value)` 每次重绘刷新图标、`setDisabled()`、`option.menuLabel`（菜单一行）、`option.tip`（触发器 title）、`option.icon`（菜单项左侧图标）。`.dd-ico` 改成总是渲染，空的用 `.dd-ico:empty{display:none}` 收掉。
4. `#stat-cache` 换名 `#stat-usage`（`<div class="dd stat-dd">`），由 `createDropdown()` 渲染；`#stat-tokens` / `#stat-sep` / `#stat-cache-hit` 删除。
5. `updateMetaRow()` 改为显式检查 `#stat-turns` 与 `#stat-usage`。

---

## 5. 删除 tok/s 的范围（已删除）

`#stat-speed` 元素；`paintStats()` 速度分支；`MIN_ACTIVE_MS` / `MAX_TOK_PER_SEC`；`TOOL_ITEM_TYPES`；`stats` 对象；`updateSpeed`、`statsActivity`、`recordUsageSpeed`、`toolMsBetween`、`statsToolStart/End`、`closeOpenTools`、`estimateTokens`、`statsCompletedItem`、`bumpStats`、`finalizeStats`、`resetStats`；`turn/started`、`turn/completed`、`item/*`、reasoning/plan delta、`thread/tokenUsage` 里的相关调用；`switchThread` / `resumeThread` 的 `speed2:` 恢复；`?debug=1` 调试对象里的引用。旧 `speed2:` 键不再读、不再写。

---

## 6. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/stats.js`（新） | 上述纯函数与图标 |
| `public/stats.test.mjs`（新） | 7 个用例：缩写、百分比、三项文案、缺失项、选择降级、菜单图标（含缓存芯片）、胶囊图标 |
| `public/index.html` | 删 `#stat-speed`；`#stat-cache` → `#stat-usage`；删 `#stat-tokens/#stat-sep/#stat-cache-hit`；删 `.hint` 里的 `#stat-ctx` |
| `public/app.js` | `paintStats()` 重写；`createDropdown` 扩展；`updateMetaRow`；删 §5 全部 |
| `public/style.css` | `.stat-dd` 紧凑触发器 / 右对齐菜单 / 40px 行高 / warn·bad 颜色；`[hidden]` 覆盖 `.dd` 的 inline-flex；删 `.stat-sep`；`.dd-ico:empty` |
| `README.md` | 指标行说明改成「分支行 + 用量三选一」，删掉 tok/s 描述 |

---

## 7. 验收（已完成）

1. `node --test public/*.test.mjs`：84 通过（含新增 6 个）。
2. 1093×800：胶囊默认 `48.4%`（环形图标）；菜单三项一行、左侧各带 14px 图标、带值、选中项 ✓、行高 40px、右缘不越界；切到 `累计 tok 1.2M` 后 `statPick="tokens"`，再切回上下文 `statPick="ctx"`，刷新后保持。
3. 390×844：`#branch-bar` `scrollWidth == clientWidth == 366`（`12 轮` + 用量胶囊同排不溢出）；菜单右缘 378 < 390；截图确认分支行布局。
4. 74.9 / 75 / 92 / 100：`74.9%` / `75.0%`(warn) / `92.0%`(bad) / `100%`(bad)。
5. 选中 ctx 但当天没有 `last.inputTokens`：显示 `500 tok` 且胶囊 disabled，`statPick` 仍为 `ctx`；数据到达后自动回到 `50.0%`。
6. 三项全空：`#stat-usage` 隐藏，分支行仍显示分支。
7. 浏览器控制台无 pageerror / console error。
8. `go vet ./...`、`go test ./...`、构建与本地安装见交付说明。

---

## 8. 不做的事

- 不做两项同显、拖拽排序、自定义指标。
- 不做「上下文快满」提示（>92% 只变红）。
- 不保留速度数据给 `/status`。
- 不把轮次并进菜单。

---

## 9. 三个我自己定的点（已确认）

1. 默认显示上下文占比（这次就是要看它），缓存命中点一下切回。
2. 桌面也只显示一个：三选一在桌面同样成立，少一处分端逻辑。
3. 速度计算整条链路一起删：只删 DOM 会留下写 localStorage、每 320ms 重算的死代码。
