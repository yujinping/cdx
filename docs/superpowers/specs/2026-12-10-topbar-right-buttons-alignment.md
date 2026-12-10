# 规格：顶栏右上角「设置 / 右侧栏」与标题行垂直居中对齐

> 状态：**已批准并实现** · 2026-12-10 · 只改前端（`public/`），不动后端
> 方案：折中版 —— 按钮保持 `position: fixed`，`top` 改为读 JS 实测写入的 CSS 变量 `--topbar-row1-center`。

**一句话：** 让「设置」「右侧栏」两个固定按钮的垂直中心等于顶栏第一行（标题行）的中心，用实测变量代替写死的 `top: 15px`。

---

## 0. 问题

实测（headless Chrome，`getBoundingClientRect()` 垂直中心）：

| 视口 | ☰（手机才有） | 标题块 | 设置 / 右栏按钮 | 偏差 |
| --- | --- | --- | --- | --- |
| 1440×900（有副标题） | display:none | 12–47 → 29.5 | 15–45 → 30 | 0.5px（可接受） |
| 1440×900（无副标题） | display:none | 12–34 → 23 | 15–45 → 30 | **7px** |
| 800×900（≤820 布局） | 10–40 → 25 | 14–36 → 25 | 15–45 → 30 | **5px** |

原因：左组（`#btn-menu` + `.title-wrap`）在 `#topbar` 的 flex 流里，中心 = `padding-top + 第一行高/2`；右组是 `position: fixed; top: 15px; height: 30px`（`style.css:3342`、`3404`），写死像素。桌面 `12 + 35/2 = 29.5` 刚好凑上 30，手机 `10 + 30/2 = 25` 就对不上；副标题为空时桌面也偏 7px。

另注：`#topbar` 永远是两行（`.agent-tabs` 是 `flex: 1 0 100%`），所以**不能**用 `--topbar-h/2` 当基准——总高 90px 的中心 45px 落在 tab 行里。

---

## 1. 目标 / 非目标

**目标**

1. 桌面与手机、有/无副标题，四个元素（☰、标题行、设置、右栏开关）的垂直中心差 ≤ 0.5px。
2. 变量由 JS 实测写入，顶栏 `padding-top` / 标题行高再变时自动跟随，不新增第二处常量。
3. 按钮仍是 `position: fixed`：右栏开合、侧栏收起时位置不动（沿用现有手感与 `z-index: 55`）。
4. JS 未跑的首帧不出现可见跳动：CSS 默认值与实测值一致。

**非目标**

- 不把按钮挪进 `#topbar`（不改 DOM 结构、不改 `::after` 补条、不动 `#topbar{padding-right:100px}`）。
- 不改标题字号 / 行高 / 顶栏 padding。
- 不修 `.filepanel { top: 51px }`（`style.css:3140`）这个与两行顶栏脱节的旧值——单独开条。
- 不动 `--topbar-h`（文件栏、浮层仍用它）。

---

## 2. 方案

1. `public/topbar.js`（新）：纯函数
   ```js
   rowCenterCss({ top, height })   // (top + height/2) 取 0.5px 精度 → "29.5px"
   ```
2. `public/app.js` 的 `syncTopbarHeight()`（`app.js:5080`）顺带量 `.title-wrap`：
   - `.title-wrap` 是标题行里最高的元素，`align-items: center` ⇒ 它的几何中心就是第一行中心（无需知道 padding 或行高）。
   - 实测为 0（顶栏未布局 / boot 阶段）时跳过，不写变量。
   - 写 `--topbar-row1-center`，保留现有 `--topbar-h` 写入不动。
   - 调用点不变：`paintHeader()`、`paintAgentTabs()`、`window resize`。
3. `public/style.css`：
   - `:root { --topbar-row1-center: 29.5px; }`；`@media (max-width: 820px) { :root { --topbar-row1-center: 25px; } }` —— 与 JS 实测值一致，避免首帧跳动。
   - `#btn-files { top: calc(var(--topbar-row1-center) - 15px); }`（`3342`）
   - `.settings-btn { top: calc(var(--topbar-row1-center) - 15px); }`（`3407`）
   - 两处 `top: 15px` 删除；`right` 与 `z-index` 不动。

为什么量 `.title-wrap` 而不是写 `padding-top + (行高 - 30)/2`：后者是两处常量相减，副标题隐藏、字号变化、`body.side-collapsed` 的 `padding-left` 分支都会让它悄悄失准；量元素中心则天然跟随。

**已知局限（接受）**：`position: fixed` 依赖页面不滚动。当前 `#app` 是 `100dvh` 网格、只有 `#messages` 内部滚动，顶栏常驻顶部，所以成立；若将来顶栏参与页面滚动，这条要重新评估。

---

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/topbar.js`（新） | `rowCenterCss(rect)` |
| `public/topbar.test.mjs`（新） | 用例：`{top:14,height:22}`→`"25.0px"`；`{top:12,height:35}`→`"29.5px"`；`{top:12,height:22}`→`"23.0px"`；`height:0`→`null`（不写） |
| `public/app.js` | `syncTopbarHeight()` 追加量 `.title-wrap` 并写 `--topbar-row1-center`；注释更新 |
| `public/style.css` | 变量默认值（含 ≤820 覆盖）；两处 `top` 改用 `calc()` |

测试命令：`node --test public/*.test.mjs`。

---

## 4. 验收标准

1. 先写 `topbar.test.mjs`：模块/函数不存在时红；最小实现后绿。
2. 用 headless Chrome（无头 + `--dump-dom` 内嵌测量脚本，同本次排查手法）量四元素 `getBoundingClientRect` 中心，以下每种组合差 ≤ 0.5px：
   - 1440×900，有副标题（`~/repo/cdx · 5f3c2a1`）
   - 1440×900，无副标题
   - 800×900（≤820 布局，☰ 可见）
   - 1440×900 + `body.side-collapsed`（胶囊在左上，标题行右移）
   - 1440×900 + `body.fp-open`（右栏展开）
3. 右栏开合前后，`#btn-settings` / `#btn-files` 的 `right`/`top` 值不变（差值 0）。
4. 临时删掉 `app.js` 的模块脚本重截首帧：按钮中心与最终状态差 ≤ 0.5px（无 4.5px 跳动）。
5. 截图核对 1440 / 800 顶栏 200px：两个图标笔画垂直中心与 ☰ 一致；深浅色主题各一张。
6. `node --test public/*.test.mjs` 全绿；`go build ./...`、`go test ./...` 通过。
7. `cdx --version` 前先按 AGENTS.md 安装：`install -m 755 cdx /usr/local/bin/cdx`，装完提示手工重启（不自动重启）。

---

## 5. 我自己定的小项（不认同可推翻）

1. 变量名 `--topbar-row1-center`，单位 px，保留一位小数（0.5px 精度足够，`Math.round(v * 2) / 2`）。
2. CSS 默认值写成与实测一致的具体数（29.5 / 25），不在 CSS 里写 `calc()` 推导。
3. 不引入 `ResizeObserver`，沿用现有三个 `syncTopbarHeight()` 调用点。
4. 按钮高度 30px 仍写死在 `calc(... - 15px)` 里——`#btn-settings` / `#btn-files` 都是 `.icon-btn`（30×30），若要更彻底可再加 `--topbar-icon-size`，本次不做。

---

## 6. 实现备注（2026-12-10）

- 新增 `public/topbar.js` + `public/topbar.test.mjs`（5 例，先红后绿）；`app.js` 的 `syncTopbarHeight()` 写第二个变量；`style.css` 两处 `top` 改用 `calc(var(--topbar-row1-center) - 15px)`。
- 实测（headless Chrome，`getBoundingClientRect` 中心，含 JS 写入后的值）：

| 场景 | `--topbar-row1-center` | 标题块 | 设置 | 右栏 | 离散度 |
| --- | --- | --- | --- | --- | --- |
| 1440，有副标题 | 29.5px | 29.5 | 29.5 | 29.5 | 0 |
| 1440，无副标题 | 23.0px | 23 | 23 | 23 | 0 |
| 800（≤820） | 25.0px | 25 | 25 | 25 | 0 |
| 1440 + `side-collapsed` | 29.5px | 29.5 | 29.5 | 29.5 | 0 |
| 1440 + `fp-open` | 29.5px | 29.5 | 29.5 | 29.5 | 0 |

- 首帧（不跑 `app.js`，只用 CSS 默认值）：1440 → 按钮中心 29.5（`top: 14.5px`）、800 → 25（`top: 10px`），与 JS 写入值一致，无跳动。
- 已知的固有偏移，不改：桌面有副标题时，**标题文字本身**的中心是 23，比对齐基准（标题块中心 29.5）高 6.5px——这是两行标题块的几何结果；若改成对齐标题文字，图标会往上 6.5px，反而比侧栏 «（中心约 27）更高，左右两组更不齐。
- 顺带记录：桌面左组的抽屉开关是侧栏头里的 «（中心约 27），不在 `#topbar` 内，本规格不动它。
