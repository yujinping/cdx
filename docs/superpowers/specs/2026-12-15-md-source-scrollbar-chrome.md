# 规格：Markdown 源码视图滚动条不再透出文字，暗色右下角不再是白块

> 状态：**已批准并实现（已安装，待手动重启）** · 2026-12-15 · 仅前端 CSS 与测试
> 实现范围：只改 `public/style.css`，新增 `public/cm-scrollbar-chrome.test.mjs`；未改 vendor CodeMirror 与 JS。
> 验收记录：新增 3 例源码测试先红后绿；`node --test public/*.test.mjs` 243/243 通过；`go build ./cmd/cdx` 通过。headless Chrome（`--disable-features=OverlayScrollbar` 强制经典滚动条）对比：修复前文字透出滚动条、交角为 `rgb(255,255,255)`；修复后文字在滚动条边缘被遮断，暗色交角与 `--code-bg` 一致、浅色为 `#fbfcfd`。已安装 `/usr/local/bin/cdx`，`cdx --version` → `cdx 0.15.19 (codex web)`；未自动重启。尚未在真实 Safari PWA 中人工复测。

**一句话：** 右栏 Markdown「源码」视图用 CodeMirror 时，滚动条是叠在正文上的透明轨道，文字从轨道和半透明滑块下透出；两条滚动条交角的 `.CodeMirror-scrollbar-filler` 沿用上游白色背景，暗色下在右下角露出一块 12×12 白块。把这两处滚动条底色改成与编辑器背景同色即可。

---

## 0. 现象与根因

两个现象都出现在右栏「源码」视图（`#fp-view-body.has-cm`，CodeMirror 5 只读实例）里：

1. 长行 + 长文档同时出现右侧纵向滚动条和底部横向滚动条时，行文字一直画到容器右缘/底缘，从滚动条轨道与滑块下面透出来，看起来是「文字叠在滚动条上」。
2. 暗色主题（含 Safari PWA）下，两条滚动条交汇的右下角有一块白色小方块；右栏全屏时它正好落在应用窗口右下角。

根因（已用 headless Chrome 复现并量到）：

- `public/filecm.js` 用 `scrollbarStyle: 'native'` 创建 CodeMirror。CM5 这条路径并不让 `.CodeMirror-scroll` 自己显示滚动条，而是用 `margin-right: -50px` 一类的技巧把真实滚动条藏掉，再在 wrapper 边缘绝对定位两个假滚动条容器 `.CodeMirror-vscrollbar` / `.CodeMirror-hscrollbar`（`z-index: 6`，宽/高 12px），叠加在正文上方。实测：`nativeBarWidth=12`，`barWidth=12 barHeight=12`，纵向容器 `x=526 w=13 h=346`，横向容器 `y=366 h=13`，两者都压在正文区域上；CM 给 `.CodeMirror-sizer` 的 `padding-right/padding-bottom` 只是把可滚动到的最右/最底多留 12px，挡不住当前视口里滚动条下面的文字。
- cdx 全局滚动条样式（`public/style.css` 的 `::-webkit-scrollbar*`）本来就是「透明轨道 + 半透明滑块」设计。普通滚动容器里滚动条占布局宽度，内容不会跑到它下面，所以没问题；CodeMirror 的滚动条是叠层，于是轨道透明就把正文露出来了。
- `public/vendor/codemirror/codemirror.css` 给 `.CodeMirror-scrollbar-filler` / `.CodeMirror-gutter-filler` 写了固定的 `background-color: white`。两条滚动条同时出现时 CM 把 filler 设为 `display: block`（实测 filler `x=527 y=367 w=12 h=12`，计算背景 `rgb(255, 255, 255)`），cdx 从未覆盖它，所以暗色下是白块。
- 浅色主题下编辑器背景是 `#fbfcfd`，不是 `var(--code-bg)`；覆盖颜色要同时跟两套主题一致。

## 1. 目标 / 非目标

**目标**

1. Markdown 源码视图里，纵向/横向滚动条区域完全不透明的盖住下方正文：文字到滚动条边缘为止，不透过轨道和滑块。
2. 两条滚动条交角不再出现白色 filler；暗色为编辑器暗底（`--code-bg` = `#35353d`），浅色为 `#fbfcfd`。
3. 只改 CodeMirror 的滚动条底色；滚动条宽度（12px）、滑块配色、滚动方式（原生滚动 + wheel/触控板/拖动）、只读行为、虚拟机滚动逻辑一律不变。
4. 所有用 CodeMirror 预览的文件（不只是 Markdown）同样受益；非 CodeMirror 的普通滚动容器（`.fp-view-body`、文件树、diff 等）外观不变。

**非目标**

- 不改 `public/vendor/codemirror/` 下的任何文件，不改 CM 的 `scrollbarStyle` 选项，不改 `public/filecm.js`、`app.js` 或右栏布局。
- 不改全局 `::-webkit-scrollbar-track { background: transparent }`；不给所有滚动容器都铺不透明轨道。
- 不改 md2x 预览（iframe）、Markdown 基础渲染、超大文件 `.fp-src` 兜底视图的行为。
- 不用隐藏滚动条、改 padding 预留槽位、换 overlay 滚动条等方式绕开问题。
- 不发版，不改版本号、CHANGELOG、RELEASE_NOTES。

## 2. 方案取舍

1. **（采用）给编辑器滚动条铺编辑器底色。** 在 `.cm-host` 作用域内把 `.CodeMirror-vscrollbar`、`.CodeMirror-hscrollbar` 的底色和 `::-webkit-scrollbar-track` 都设成编辑器背景色，把 `.CodeMirror-scrollbar-filler`、`.CodeMirror-gutter-filler` 的背景也设成编辑器背景色。滚动条仍叠在正文上，但它现在是不透明的，正文被遮住；交角与编辑器底色一致。改动只在 `style.css` 一处作用域，CM 的尺寸/滚动计算完全不动。
2. **不给 `.CodeMirror` 加内边距腾出滚动条槽。** CM5 用 `wrapper.clientWidth/clientHeight` 当作视口宽高来做滚动条与渲染计算，wrapper 上的 padding 会把这两个值算大，可能让滚动范围、横向滚动条长度出现偏差；收益和方案 1 的视觉效果完全相同，风险却更高。
3. **不改全局滚动条轨道。** 透明轨道是 cdx 的整体视觉语言，其他容器里滚动条占布局宽度、没有透字问题；把轨道全局改实会改变所有滚动容器的观感，超出本问题范围。

## 3. 设计

`public/style.css` 的「源码高亮：CodeMirror 只读实例」小节：

- 增加主题变量 `--cm-bg`：`:root` 默认 `var(--code-bg)`，`:root[data-theme="light"]` 覆盖为 `#fbfcfd`；`.cm-host .CodeMirror`、浅色主题下的 `.CodeMirror-gutters` / `.fp-src-nums` 继续用现有值（不强行改它们，只让新规则引用同一颜色）。
- 新增规则：

```css
.cm-host .CodeMirror-vscrollbar,
.cm-host .CodeMirror-hscrollbar,
.cm-host .CodeMirror-scrollbar-filler,
.cm-host .CodeMirror-gutter-filler { background: var(--cm-bg); }
.cm-host .CodeMirror-vscrollbar::-webkit-scrollbar-track,
.cm-host .CodeMirror-hscrollbar::-webkit-scrollbar-track { background: var(--cm-bg); }
```

写在 vendor `codemirror.css` 之后（`style.css` 本来就在它后面加载），且选择器带 `.cm-host` 前缀，特异性高于 vendor 的裸类规则，能覆盖 `background-color: white`。

已验证：在 headless Chrome 强制经典滚动条（`--disable-features=OverlayScrollbar`）下加载 cdx `style.css` + vendor CodeMirror，施加上述规则后，文字在滚动条边缘被遮断，右下角 filler 变成编辑器暗底；未施加时能复现透字与白块。

## 4. 文件级改动（批准后）

| 文件 | 改动 |
| --- | --- |
| `public/style.css` | 在 CodeMirror 小节新增 `--cm-bg` 主题变量与上述滚动条底色规则；不改现有 `.CodeMirror` 布局属性 |
| `public/cm-scrollbar-chrome.test.mjs`（新） | 源码回归测试：断言 `--cm-bg` 两套主题取值、四条底色规则存在且作用域为 `.cm-host`、未改 vendor `codemirror.css`、未改全局 track 规则 |

不改 `public/vendor/codemirror/codemirror.css`、`public/filecm.js`、`public/app.js`、`public/index.html`。

## 5. TDD 与验收

1. 先写 `public/cm-scrollbar-chrome.test.mjs`，在改 CSS 前失败；改完转绿。
2. `node --test public/*.test.mjs` 全部通过。
3. Chrome（强制显示经典滚动条）与 Safari / Safari PWA 手动验收，亮色 + 暗色各一次：
   - 右栏打开一份长行 + 长内容的 Markdown，切到「源码」：文字在右/下滚动条边缘被遮住，不再从轨道或滑块下透出；
   - 右下角无白块，交角颜色与编辑器背景一致；
   - 横向/纵向滚动、拖动滑块、触控板滚动正常；浅色主题交角为浅色而不是白块；
   - 普通文件树、diff、Markdown 预览的滚动条外观不变。
4. 不需要改后端测试；若改动了 `public/**`，按仓库习惯跑一遍 `go build` 确认静态资源仍能内嵌。

## 6. 待人工确认

- 本次报告的「Safari PWA 暗色右下角白块」按「CodeMirror 交角 filler」这一根因处理。若实际白块不在源码视图右下角（例如是 PWA 安全区 / 系统滚动条交角），请在批准时指出，我会按最保守解释扩大范围前先补 spec。
