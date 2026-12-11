# 规格：右栏文件 tab 行与会话 tab 行对齐

> 状态：**已批准并实现** · 2026-12-11 · 只改 `public/style.css`
> 范围：桌面端右侧栏顶部 tab 行与顶栏「会话 / 产物」tab 行的垂直对齐

**一句话：** 右侧栏向上延伸 42px，让「文件 / 变更 / 预览」tab 行和「会话 / 产物」落在同一条水平线上；面板内容仍从顶栏下方开始。

---

## 0. 现状

- 会话 tab 行是顶栏里的 `.agent-tabs`：`height: 30px` + 上下各 `6px` 外边距 = **42px**，位于顶栏最后一段（`style.css:889`）。
- 桌面端右侧栏 `.filepanel` 是 `#app` 的第三列，`position: relative; top: var(--topbar-h)`，即从顶栏**下方**开始；高度为 `100dvh - var(--topbar-h)`（`style.css:3188`、`style.css:3401`）。
- 右栏 tab 行 `.fp-tabs` 高 `40px`，于是它的中心比「会话 / 产物」中心低约 41px；两者的底边也不在同一条线上。
- 顶栏右列顶部由 `body.fp-open:not(.fp-full)::after` 补同款背景（`style.css:3411`），右侧栏上移后需要确认它仍遮住第一行、不露出页面底色。

---

## 1. 目标 / 非目标

**目标**

1. 桌面端展开右侧栏时，「文件 / 变更 / 预览」tab 行的垂直中心与「会话 / 产物」一致（误差 ≤1px）。
2. 两个 tab 行的底边与顶栏底边对齐，面板正文（文件树 / 变更 / 预览）仍从顶栏下方开始，不向上侵入。
3. 不改变右栏宽度、拖拽、全屏、手机抽屉行为。

**非目标**

- 不改 tab 的字体、间距、内容或 tabstrip 逻辑。
- 不改顶栏结构与 `.agent-tabs` 的 42px 高度。
- 不处理手机（≤820px）抽屉模式：右栏是覆盖层，仍从 `51px` 开始，避免遮挡右上角按钮。
- 不改全屏模式（`body.fp-full`）。

---

## 2. 方案

### 2.1 新增高度 token

```css
:root {
  /* 顶栏第二行（会话 / 产物 tab）总高：30px 按钮 + 上下各 6px */
  --convo-tabs-h: 42px;
}
```

与 `.agent-tabs` 的 `height: 30px; margin: 6px 0;` 保持同一来源；若以后调整 tab 行高度，两处一起改。

### 2.2 桌面上移右栏

在 `@media (min-width: 821px)` 的 `body.fp-open .filepanel` 中：

```css
top: calc(var(--topbar-h) - var(--convo-tabs-h));
height: calc(100dvh - var(--topbar-h) + var(--convo-tabs-h));
```

- 上移 42px 后，`.fp-tabs` 正好占用顶栏第二行的高度；
- 面板底部仍落在 `100dvh`，不产生纵向滚动条；
- 面板正文起点仍是 `--topbar-h`（tab 行高 + 上移量抵消）。

### 2.3 tab 行高度对齐

```css
@media (min-width: 821px) {
  body.fp-open:not(.fp-full) .fp-tabs {
    height: var(--convo-tabs-h);
  }
}
```

- 42px 行高与 `.agent-tabs` 行完全一致，二者中心线相同；
- `border-bottom` 落在 `--topbar-h - 1px .. --topbar-h`，与顶栏底边重合；
- 全屏与手机不匹配该选择器，维持原 40px / 抽屉位置。

### 2.4 背景与按钮

- `body.fp-open:not(.fp-full)::after` 高度改为 `calc(var(--topbar-h) - var(--convo-tabs-h))`，只铺顶栏第一行；去掉 `border-bottom`，第二行由右栏自己的 tab 行覆盖。这样伪元素左边框与右栏左边框不重叠，竖线保持 1px（修正 2026-12-11：最初保留 `height: var(--topbar-h)` 时，42px tab 行内两条左边框叠加，看起来比下方 resizer 线粗）；
- 右上角「设置 / 右侧栏」按钮固定在顶栏第一行中心，不受右栏上移影响；
- 右栏 `border-left` 从 `--topbar-h - 42px` 开始，与上方伪元素的左边框接上。

---

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/style.css` | `--convo-tabs-h`；桌面 `body.fp-open .filepanel` 的 `top` / `height`；`body.fp-open:not(.fp-full) .fp-tabs` 高度 |

无 JS、无 HTML、无后端改动。

---

## 4. 验收标准

1. 桌面端打开右栏：文件 tab 行与「会话 / 产物」在同一水平线，中心误差 ≤1px，底边与顶栏底边重合。
2. 文件树 / 变更 / 预览的第一行内容仍从顶栏下方开始，没有向上被 tab 行压住。
3. 顶栏右侧第一行（设置 / 右栏按钮所在区域）背景连续，无 42px 空白或页面底色漏出。
4. 右栏宽度拖拽、双击恢复默认、全屏模式行为不变；全屏时 tab 行仍从窗口顶部开始。
5. 手机（≤820px）抽屉仍从 `51px` 开始，不遮挡右上角按钮。
6. 侧栏收起、标签页切换、深浅主题下接缝颜色正常，无 1px 亮线/暗线。
7. `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过（仅 CSS 改动）。

---

## 5. 我自己定的点（不认同可推翻）

1. **只对齐桌面端**：手机右栏是覆盖式抽屉，上移会压住顶栏按钮；桌面端才是并排布局。
2. **上移 42px 而不是缩短顶栏**：顶栏第一行的高度和按钮定位已经稳定，改 tab 行高度会牵连手机与全屏。
3. **用 `--convo-tabs-h` 而不是魔法数字**：与 `.agent-tabs` 的 30+6+6 保持可追踪关系。

---

## 6. 验收记录（2026-12-11）

- `public/style.css` 新增 `--convo-tabs-h: 42px`；桌面 `body.fp-open .filepanel` 上移 42px、高度加 42px；`body.fp-open:not(.fp-full) .fp-tabs` 高度改为 42px。
- `node --test public/*.test.mjs`：126/126 通过。
- `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过；已安装 `/usr/local/bin/cdx`，`cdx --version` → `cdx 0.15.5 (codex web)`。
- 浏览器侧验收留待人工：桌面端两行中心线/底边对齐（42px 行高含 1px 底边，理论中心差 0.5px）、顶栏右侧背景接缝、右栏正文起点、全屏与手机抽屉不变。
- 修正记录：顶栏右侧补底伪元素只铺第一行（`--topbar-h - --convo-tabs-h`）并去掉底边，消除文件 tab 行左侧 2px 竖线；`node --test` 126/126、`go vet` / `go test` / `go build` 复跑通过。

- 修正记录（二）：上移后顶栏第一行的补底伪元素仍带着 `border-left`，那段在 resizer 之外、且比右栏左框偏 1px，视觉上是条多余的竖线；已去掉伪元素的左边框，只保留背景补底。文件 tab 行用 `box-shadow: inset 0 1px 0 var(--border-soft)` 画抽屉顶边线（不占行高，tab 仍居中 42px）。`node --test` 126/126 通过；`go build` + `install` 后 `cdx --version` → `cdx 0.15.5 (codex web)`。
