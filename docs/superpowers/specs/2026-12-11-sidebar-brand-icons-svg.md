# 规格：左栏品牌行图标换成 16px SVG，与右栏设置 / 右栏开关统一

> 状态：**已批准并实现** · 2026-12-11 · 用户指示「应该统一就对了」
> 范围：`#btn-theme`、`#btn-collapse`、`#btn-sidebar-close`

**一句话：** 左栏品牌行还在用 17px 的文本字形（☾ / « / ✕），光学大小比顶栏右侧 16px SVG（设置、右栏开关）小一截；换同规格 16px 线条 SVG，点击区与行高不变。

---

## 0. 现状

| 位置 | 按钮 | 渲染 | 实际视觉大小 | 点击区 |
| --- | --- | --- | --- | --- |
| 左栏品牌行 | 主题 `☾/☀` | 文本字形 17px | 约 11–12px，且随字体回退变化 | 26×26 |
| 左栏品牌行 | 收起 `«` | 文本字形 17px | 约 8×9px（`«` 本身是小型字符） | 26×26 |
| 左栏手机 | 收起 `✕` | 文本字形 17px | 约 11px | 26×26 |
| 顶栏右上 | 设置 / 右栏开关 | SVG 16×16，stroke 1.7 | 16px | 30×30 |

## 1. 目标 / 非目标

**目标**

1. 三个按钮一律换成 `viewBox="0 0 24 24"`、16×16、`stroke-width: 1.7`、圆角端点的线条 SVG，与 `.icon-btn svg` 同规格。
2. `.brand .mini` 26×26 点击区与品牌行 42px 总高不变（用 `padding: 5px` 让内容盒正好 16×16）。
3. 主题图标仍随深浅主题切换（☾ ↔ ☀），切换逻辑抽成可测函数 `themeIcon(t)`。
4. hover / 手机 `.only-mobile` 显隐规则不变。

**非目标**

- 不改右栏 / 顶栏按钮尺寸（30×30），不改 tab 行。
- 不改主题切换、收起侧栏、关闭抽屉的行为与 aria 文案。
- 不引入图标库，仍是内联 SVG。

## 2. 方案

1. 新增 `public/brandicons.js`：`themeIcon(theme)` 返回太阳 / 月亮 SVG 字符串（月为默认）。
2. 新增 `public/brandicons.test.mjs`：浅色→太阳（含 `<circle`）、深色/缺省→月亮、两者都是 24 viewBox SVG。
3. `public/index.html`：
   - `#btn-theme` 初始内容换成月亮 SVG；
   - `#btn-collapse` 的 `«` 换成双左箭头 SVG；
   - `#btn-sidebar-close` 的 `✕` 换成 X SVG。
4. `public/app.js`：`applyTheme` 里 `btn.textContent = …` 改为 `btn.innerHTML = themeIcon(t)`，`import { themeIcon } from './brandicons.js'`。
5. `public/style.css`：
   - `.brand .mini`：`padding: 0` → `padding: 5px`，删掉只为文本字形服务的 `font-size: 17px; line-height: 26px; text-align: center`；
   - 新增 `.brand .mini svg { width: 16px; height: 16px; display: block; fill: none; stroke: currentColor; stroke-width: 1.7; stroke-linecap: round; stroke-linejoin: round; }`。
   - 不覆盖 `display`，`.only-mobile` 显隐继续生效。

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/brandicons.js` | 新增：`themeIcon(theme)` + 月亮 / 太阳 SVG |
| `public/brandicons.test.mjs` | 新增：3 条单测 |
| `public/index.html` | 三个按钮内容改 SVG（月亮 / 双左箭头 / X） |
| `public/app.js` | import + `applyTheme` 用 `innerHTML` |
| `public/style.css` | `.brand .mini` padding 5px、删文本字号；新增 `.brand .mini svg` 规则 |

## 4. 验收标准

1. 左栏主题、收起（手机为关闭）图标视觉大小与顶栏右上设置 / 右栏开关一致（16px 线条）。
2. 深浅主题切换时图标在月亮 / 太阳间切换，`title` / `aria-label` 仍正确。
3. 品牌行总高 42px 不变，工作区列表位置不动；240px 最窄侧栏不溢出。
4. 手机（≤820px）« 隐藏、✕ 显示，点击区仍 26×26。
5. `node --test public/*.test.mjs`（含新增用例）、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 5. 我自己定的点（不认同可推翻）

1. **换 SVG 而不是继续放大字形**：`«` 在任何字体里都是小字符，纯放大字号会连行高和基线一起变，仍然和 16px 线条图标不在一个体系。
2. **点击区保持 26×26**：保持不变行高 42px；图标统一到 16px 已解决「偏小」。
3. **月亮为初始图标**：与现有“默认深色”首屏一致，避免浅色首屏闪一下月亮（现状同样会先渲染 ☾ 再切 ☀）。

---

## 6. 验收记录（2026-12-11）

- 新增 `public/brandicons.js`（`themeIcon`：浅色太阳 / 其余月亮）与 `public/brandicons.test.mjs`（3 条用例，先红后绿）。
- `public/index.html`：`#btn-theme` / `#btn-collapse` / `#btn-sidebar-close` 内容改为 24 viewBox SVG；`public/app.js` 引入 `themeIcon`，`applyTheme` 用 `innerHTML` 切换。
- `public/style.css`：`.brand .mini` 改 `padding: 5px`，删除文本字号 / 行高 / 居中；新增 `.brand .mini svg` 16px、1.7 描边规则。品牌行仍 26+2+14 = 42px。
- `node --test public/*.test.mjs` 129/129 通过；`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 已安装 `/usr/local/bin/cdx`，`cdx --version` → `cdx 0.15.5 (codex web)`。
- 浏览器侧待人工确认：左栏三个 SVG 与顶栏设置 / 右栏开关的视觉大小、深浅主题切换图标、手机抽屉显示。
