# 规格：右栏打开时右上角底带、全屏图标、文件树标签不可关

> 状态：**已批准并实现**（按用户当次指令）· 2026-12-10 · 只改前端（`public/`）+ README
> 补充（同日反馈）：补条不再画阴影（亮色下会在顶栏上拖出一条灰带）；亮色主题右栏不画阴影，只用 1px 边框分隔；「文件」标签加 `no-x`，左右 padding 对称（9px / 9px，实测文字左右间隙相等）。

**一句话：** 右栏打开时在右上角补一条和顶栏同色的底带，「全屏」换成展开/收起 SVG 图标，「文件」标签去掉关闭按钮。

---

## 0. 问题

| # | 现象 | 原因 |
| --- | --- | --- |
| 1 | 右侧栏弹出后，右上角「设置 / 右侧栏」两个图标下面露出页面底色，和顶栏有一条色差 | 顶栏在 `#main` 列内，右栏打开后顶栏右缘停在栏左缘；`#filepanel` 从 `--topbar-h` 开始，右上角 `--topbar-h × --fp-w` 这块没人画底色；两个按钮又是 `position: fixed` 悬在那里 |
| 2 | 全屏按钮是文字字形 `⤢ / ⤡`，和旁边的线性图标不搭 | `fpSyncChrome()` 直接改 `textContent` |
| 3 | 「文件」标签带 ✕，能关掉，关掉后右栏就没文件树了 | `fpRenderTabs()` 给所有标签都渲染关闭按钮，中键也走同一个出口 |

---

## 1. 目标 / 非目标

**目标**

1. 右栏打开且非全屏时（≥821px），右上角补一条底带：`background: var(--topbar-bg)` + 同样的 `backdrop-filter: blur(8px)`，`height: var(--topbar-h)`、`width: var(--fp-w, 300px)`，左/下边框与文件栏对齐，阴影与文件栏一致；`pointer-events: none`，层级在文件栏（45）之下、图标按钮（55）之上。
2. 「全屏」按钮换成四周扩展的线性 SVG；进入全屏后换成向内收起的 SVG，`title` / `aria-label` / `aria-pressed` 同步。
3. `kind === 'files'` 的标签不渲染 ✕；`closeFpTab()` 对文件标签直接返回，中键也不会关。
4. 「变更」、改动、文件预览标签仍可关闭；关闭最后一个可关标签时行为不变。

**非目标**

- 不改 `--topbar-h` / `--fp-w` 的计算方式。
- 不把「文件」标签做成可隐藏（要收面板用右上角 ✕）。
- 不改移动端（≤820px 时顶栏横贯整行，没有这条缝）。

---

## 2. 实现要点

1. `public/style.css`
   - `@media (min-width: 821px) { body.fp-open:not(.fp-full)::after { … } }`：fixed、`top:0; right:0; width: var(--fp-w,300px); height: var(--topbar-h)`、`z-index: 44`、`pointer-events:none`、`border-left`/`border-bottom`；**不加阴影**（亮色下会糊到顶栏上）。
   - `:root[data-theme="light"] .filepanel { box-shadow: none }`：亮色下左边缘的深色阴影换成 1px 边框。
   - `.fp-actions .mini { display:inline-flex; align-items:center; justify-content:center }`，`.fp-actions .mini svg { 14px、stroke 1.7 }`。
2. `public/index.html`：`#fp-full` 里放展开 SVG（首屏无字形闪烁）。
3. `public/fptabs.js`（新）+ `fptabs.test.mjs`（新）：`tabClosable(kind)`、`tabHtml(tab, {active, count})`；文件标签不输出 `data-close` 并带 `no-x` 类（左右 padding 对称、文字居中），变更标签保留数量徽标（0 时 hidden），标题统一转义。
4. `public/app.js`：`fpRenderTabs()` 改用 `tabHtml()`；`closeFpTab()` 先判 `tabClosable`；`FP_EXPAND_SVG` / `FP_COMPRESS_SVG` + `fpSyncChrome()` 改 `innerHTML`。

---

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/fptabs.js`（新） | 标签 HTML 与可关闭判定 |
| `public/fptabs.test.mjs`（新） | 5 个用例：文件标签无 ✕、预览标签有 ✕、active/tabindex、变更徽标、转义 |
| `public/index.html` | `#fp-full` 换 SVG |
| `public/app.js` | `fpRenderTabs` / `closeFpTab` / `fpSyncChrome` |
| `public/style.css` | 右上角补条、`fp-actions` 图标样式 |
| `README.md` | 右栏标签与工具栏描述 |

---

## 4. 验收标准

1. 先写 `fptabs.test.mjs`，改动前红；实现后 `node --test public/*.test.mjs` 全绿。
2. 1200×800 打开右栏：截图右上角，`--topbar-h = topbar 实际高度`，补条底边与顶栏下边框齐平；像素取样顶栏 / 补条均为 254（亮）与 15,15,17（暗），左缘无阴影带（x 840–910 全部同色）。
3. 右栏拖到 420px：补条左缘与文件栏左缘对齐（截图核对）。
4. 打开一个文件：`文件` 标签无 ✕，`AGENTS.md` 标签有 ✕；中键点文件标签无效；关闭预览后回到文件树。
5. 全屏按钮：初始 `aria-pressed=false`、展开 SVG；点击后 `fp-full` 生效、图标变收起、`aria-label=恢复窗口`；再点恢复。
5b. 「文件」标签：`class="fp-tab active no-x"`，`padding: 0 9px`，label 左右间隙均为 9px（43px 宽的 tab 里 25px 文字居中）。
6. 全屏模式下补条不再绘制（文件栏自身盖满）。
7. 控制台无报错；`go vet` / `go test` 通过；构建安装后 `cdx restart`（人工）。
