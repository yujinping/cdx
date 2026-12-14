# 规格：iOS 27 主屏 PWA 顶部「渐进模糊」带（第三轮）

> 状态：**已实现并经真机验证（第三轮）** · 2026-12-14 · 只改 `public/index.html`、`public/style.css`，追加前端测试
> 批准：2026-12-14 — 用户「按照你的想法处理，批准」，本轮再确认「iOS27，iPhone 17，Safari 正常」并要求「实现」
> 前序：`docs/superpowers/specs/2026-12-14-pwa-topbar-blur.md`（第一轮删 `backdrop-filter`、第二轮让顶部安全区，均未彻底解决）
> 范围：安装态 PWA 顶部 12px 实色「压边条」，压制 iOS 自绘的渐进模糊

**一句话：** 这条糊不是网页画出来的，是 iOS 26/27 给**安装态 PWA** 顶部自绘的渐进模糊（progressive blur / Liquid Glass）；网页侧没有开关，但可以在页面顶端放一个**真实、fixed、贴顶、实色、够高**的元素，让顶边采样到纯色，iOS 就不再糊——本次只对 `display-mode: standalone` 生效，Safari 标签页 / 桌面 / Android 零变化。

---

## 0. 现象与已有结论

### 0.1 三轮时间线

| 轮次 | 改动 | 用户反馈 |
| --- | --- | --- |
| 一 | 删 `#topbar` / 两处补块 `::after` 的 `backdrop-filter`；`hideBoot()` 改 `remove()`；首屏不聚焦 | 「还是一样的新会话三个字的上半部分是模糊的，顶栏图标的上半部分也是模糊的」 |
| 二 | `#app` / 抽屉 / 全屏右栏让出 `safe-area-inset-top` | 「刚进来不糊，然后马上变糊，不过好像字上边部分糊的面积变小了」 |
| 三（本 spec） | 顶部实色压边条 | **真机验证通过：「修正了，不糊了」** |

新增关键情报：**iOS 27 · iPhone 17 · Safari 标签页打开同一地址完全正常**。

### 0.2 定位

1. 同一份 CSS/JS，Safari 标签页清晰、主屏 App 糊 → 与页面内容无关，是**安装态**才有的系统层。
2. 第二轮把内容下移一个安全区后，糊带「面积变小」但仍在 → 系统模糊带比 `safe-area-inset-top` 更深，约再深 12px。
3. 「刚进不糊、随后变糊」= 启动遮罩（`.boot`，`z-index:200`，实色 `--bg`）淡出、被 `remove()` 之后才露出系统模糊。
4. 「点 ☰ 就消失」= 抽屉 `transform` 过渡 + `#backdrop` 插入触发整页重合成。
5. Chrome headless（无玻璃状态栏，`env()` 为 0）与 iOS 16.2 模拟器均复现不出，符合「系统行为」判断。

结论：网页无法关闭这层模糊（iOS 26/27 未提供开关），但社区已验证的绕法是——**在页面顶端放一个真实元素**（不是 `::before` / `::after`）、`position: fixed`、离顶 ≤ 4px、**高度 ≥ 6px**（1px 无效，实测 11–12px 可用）、宽度 ≥ 80%、**实色背景且不带 `backdrop-filter`**，iOS 就把顶边当实色处理，不再叠加模糊。

## 1. 目标 / 非目标

**目标**

1. iOS 27 主屏 PWA 冷启动后，顶栏标题 / ☰ / 右上角图标上半截清晰，不再随时间变糊。
2. 只改安装态：Safari 标签页、桌面浏览器、Android 的外观逐像素不变。
3. 启动遮罩、抽屉、全屏右栏、深/浅色主题都不被压边条破坏（不挡点击、不盖内容、颜色跟随主题）。
4. 测试钉死「压边条存在且参数正确」「只在 standalone 生效」。

**非目标**

- 不猜 iOS 内部实现，不申请私有 API，不改 manifest / `theme-color` / `apple-mobile-web-app-*`。
- 不撤销前两轮改动（删 blur、除安全区、首屏不聚焦都保留，它们各自消掉了一部分问题）。
- 不引入 `transform: translateZ(0)` / `will-change` 之类的合成层补丁（可能让文字整体发虚）。
- 不发版：不动 `internal/version/version.go`、`CHANGELOG.md`、`RELEASE_NOTES.md`；不改后端。

## 2. 设计

### 2.1 结构：页面顶部加一个真实元素

`public/index.html`，`<body>` 下 `#boot` 之后、`#app` 之前：

```html
<div id="top-strip" aria-hidden="true"></div>
```

必须是真实 DOM 元素：WebKit 对伪元素不套用这条「实色顶边」判定，这是该绕法的前提。

### 2.2 样式：默认不渲染，只在安装态出现

```css
/* 默认不存在：桌面 / Safari 标签页 / Android 完全不参与布局与绘制。 */
#top-strip { display: none; }

@media (display-mode: standalone) {
  /* iOS 26/27 给安装态 PWA 的顶边自绘渐进模糊；顶部铺一条贴顶实色条，
     让顶边采样到纯色。必须：真实元素、fixed、top≤4px、高≥6px、实色、无滤镜。 */
  #top-strip {
    display: block;
    position: fixed;
    top: 0;
    left: 0;
    right: 0;
    height: calc(env(safe-area-inset-top) + 12px);
    background: var(--bg);
    pointer-events: none;
    z-index: 190; /* 低于 .boot(200)，高于抽屉 / 右栏(56–60) */
  }
  /* 内容整体再让 12px，避免顶栏首行被压边条盖住。 */
  #app { padding-top: calc(env(safe-area-inset-top) + 12px); }
  body.fp-full.fp-open .filepanel { padding-top: calc(env(safe-area-inset-top) + 12px); }
}
```

- 颜色用 `var(--bg)`（深色 `#2d2d34` / 浅色 `#f7f7f8`），与 `body` 背景一致；`--topbar-bg` 叠在 `--bg` 上合成结果就是 `--bg`，所以视觉上顶栏「往上延长」了 12px，而不是多出一条异色带。
- `#sidebar` 竖屏 / 横屏已有 `padding-top: calc(14px + env(safe-area-inset-top))`，比压边条高 2px，**不需要再改**。
- `#app` 第二轮规则保留（非安装态仍是纯 `env()`）；standalone 覆盖为 `calc(env() + 12px)`，`height: calc(100dvh - var(--kb-inset))` + 全局 `box-sizing: border-box` 保证总高不变。
- `z-index: 190`：低于启动遮罩（200，实色 `--bg`，启动期间顶边本来就是实的），高于抽屉（20/60）、全屏右栏（56）、`#backdrop`（58）——抽屉顶部是 `padding-top`，被压边条覆盖无害。
- `pointer-events: none`：不吞 ☰、不吞下拉手势。

## 3. 回归测试（先红后绿）

在 `public/pwa-topbar.test.mjs` 追加：

1. `index.html` 有 `<div id="top-strip" aria-hidden="true"></div>`，且位于 `#app` 之前（真实元素，不能是伪元素）。
2. 基线 `#top-strip` 规则 `display: none`（非安装态不参与布局）。
3. `@media (display-mode: standalone)` 内的 `#top-strip`：`position: fixed`、`top: 0`、`height: calc(env(safe-area-inset-top) + 12px)`（12 ≥ 6）、`background: var(--bg)` 实色（不含渐变 / 半透明 / 滤镜）、`pointer-events: none`、`z-index` 数值 < 200。
4. standalone 里 `#app` 的 `padding-top` 为 `calc(env(safe-area-inset-top) + 12px)`，且非 standalone 的 `#app` 主规则仍是裸 `env(safe-area-inset-top)`（桌面零变化）。
5. standalone 里 `body.fp-full.fp-open .filepanel` 同样叠加 12px。

## 4. Rulings

1. **不改 manifest / `theme-color` / 状态栏样式**：与系统玻璃无关，改了只会换一套视觉问题。
2. **12px 而不是更大**：糊带实测约「安全区 + 十来个像素」；再大会明显压缩首屏内容。若仍糊，下一步加到 20px 仍属本方案参数调整。
3. **不做 UA 判定**：用 `display-mode: standalone`，标准媒体查询，桌面 / Safari 自动排除；Android standalone 也会多 12px 顶部留白，但那条位置本来就是状态栏区域，观感无差。
4. **不删前两轮改动**：它们是本方案的前置条件（`#app` 让位后压边条才不会盖住顶栏）。
5. **不加合成层提示**（`will-change` / `translateZ`）：字体发虚风险大于收益。

## 5. 验收标准

1. `node --test public/pwa-topbar.test.mjs` 先红后绿；`node --test public/*.test.mjs` 全绿。
2. `go build ./...`、`go vet ./...`、`go test ./...` 通过（后端零改动）。
3. 桌面 1440×900 与 Chrome 390×844：`display-mode` 不匹配，DOM 多一个 `display:none` 的节点，外观逐像素不变。
4. **人工真机**（重启 cdx 后，主屏 App 彻底划掉再开）：顶栏首行完整清晰、不再随时间变糊；打开 / 关闭抽屉、全屏右栏、切深浅色时不出现色带或缝隙。

## 6. 风险与回退

- 风险：iOS 27 若改了顶边判定（要求更高 / 要求不透明纯色）→ 仍糊；下一步把高度提到 20px 或改用 `--topbar-bg` 实色（不带透明），属参数级调整。
- 风险：`display-mode: standalone` 在个别 iOS 版本对主屏 App 返回 `minimal-ui` → 压边条不生效，但也不会有副作用；届时补 `(display-mode: minimal-ui)` 同上规则。
- 回退：删掉 `#top-strip` 节点 + 该 `@media` 块即可，前两轮改动不受影响。
