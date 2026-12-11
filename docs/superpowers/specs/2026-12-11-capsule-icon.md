# 规格：收起侧栏后的胶囊改成抽屉图标

> 状态：**已实现** · 2026-12-11 · 依据用户要求
> 范围：`#capsule` 与 `body.side-collapsed #topbar`

**一句话：** 收起侧栏后左上角的「● Codex Web」胶囊太占横向空间，改成 33×33 的抽屉图标按钮，顶栏左内边距随之从 146px 收到 57px。

---

## 0. 现状

- `#capsule`：`height: 33px; padding: 0 13px`，内容为圆点 + 「Codex Web」，宽度约 120px。
- `body.side-collapsed #topbar { padding-left: 146px }` 是为了给胶囊让位。
- 抽屉图标沿用面板图形（竖线在 x=8.5），与左栏收起按钮同一套。

## 1. 目标 / 非目标

**目标**

1. 胶囊内容换成 16px 抽屉 SVG（边距与其它图标一致：`stroke-width: 1.7`）。
2. 胶囊盒改为 33×33、`padding: 0`、居中、圆角 10px；位置 `top: 12px; left: 12px` 不变。
3. 桌面收起态顶栏 `padding-left: 146px → 57px`（12 + 33 + 12），标题行左移 89px。
4. `title` / `aria-label` / 点击展开 / 深浅主题样式不变。

**非目标**

- 不改展开侧栏按钮（`#btn-collapse`）与右侧栏开关。
- 不改手机端 20px 的收起态内边距（手机上胶囊本来不显示）。

## 2. 方案

`public/index.html`

```html
<button id="capsule" class="capsule" title="展开侧栏" aria-label="展开侧栏" hidden>
  <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/><path d="M8.5 4.5v15"/></svg>
</button>
```

`public/style.css`

```css
body.side-collapsed #topbar { padding-left: 57px; }
.capsule { ... width: 33px; height: 33px; padding: 0; justify-content: center; border-radius: 10px; }
.capsule svg { width: 16px; height: 16px; display: block; fill: none; stroke: currentColor; stroke-width: 1.7; stroke-linecap: round; stroke-linejoin: round; }
```

删除 `.capsule .dot`（内容里不再有圆点）。

## 3. 验收标准

1. 收起侧栏后左上角只剩一个方形圆角图标按钮，不再显示文字与圆点。
2. 顶栏标题起点左移，左侧空出约 89px；不与胶囊重叠。
3. 点击胶囊仍能展开侧栏；hover 边框、浅色主题底色、阴影不变。
4. 展开侧栏后胶囊隐藏，其余按钮不受影响。
5. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 4. 验收记录（2026-12-11）

- `#capsule` 内容换成 16px 抽屉 SVG，盒改 33×33、圆角 10px、居中；`.capsule .dot` 删除。
- `body.side-collapsed #topbar` 左内边距 146 → 57px。
- `node --test` 130/130、`go vet`、`go build` + `install` 通过；运行中的 cdx 需手动重启才能看到新资源。

- 修正记录：胶囊初版 33×33、`color: var(--text)`、hover 只换边框，与顶栏图标按钮不一致。现改为 30×30、圆角 8px、`top: calc(var(--topbar-row1-center) - 15px)`、常态 `--muted`，hover `--text` + `--panel-2` 底色；`body.side-collapsed #topbar` 左内边距 57 → 54px。保留 1px 边框与阴影（浮在内容上需要边界）。`node --test` 130/130、`go build` + `install` 通过。

- 修正记录（二）：按用户要求彻底去掉外框和阴影——`border: 0`、`background: transparent`、删除浅色主题的白底+阴影覆盖；hover 只保留 `--panel-2` 底色 + `--text`，与顶栏 / 右栏图标效果完全一致。`node --test` 130/130、`go build` + `install` 通过。

- 修正记录（三）：收起后胶囊图标线条看起来比左栏品牌行图标细。根因是定位：`--topbar-row1-center` 带 0.5px 精度（29.5px），固定定位的胶囊 / 设置 / 右侧栏按钮落在半像素上，1x 屏抗锯齿把 1.7 描边摊成两行浅色。改为 `rowCenterCss()` 取整到 1px（整数 CSS px 在 1x / 2x 下都落在整设备像素），图标线宽观感与品牌行一致。新增 / 更新 `public/topbar.test.mjs` 5 例。

- 修正记录（四）：用户对比后要求抽屉类图标描边提到 1.8。新增规则 `.capsule svg, #btn-collapse svg, #btn-files svg { stroke-width: 1.8; }`（三处面板轮廓图标统一，主题 / 设置图标保持 1.7）；`brandicons.test.mjs` 增加 1 例守住该规则。
