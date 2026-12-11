# 规格：右栏 tab 行图标放大到与左栏顶栏一致

> 状态：**已批准并实现** · 2026-12-11 · 只改 `public/style.css`
> 范围：右侧栏 `.fp-tabs` 右上角三个操作按钮（刷新 / 全屏 / 关闭）

**一句话：** 右栏 tab 行的三个图标现在比左栏品牌行、工作区行小一圈（14/13px vs 16/17px），统一成 26×26 点击区、16px 图标，行高与 tab 位置不变。

---

## 0. 现状

| 位置 | 按钮 | 选择器 | 图标尺寸 | 点击区 |
| --- | --- | --- | --- | --- |
| 左栏品牌行 | 主题 `☾` / 收起 `«` / 手机 `✕` | `.brand .mini`（`style.css:301`） | 字形 **17px** | **26×26**，无边框，圆角 7px |
| 左栏工作区行 | 搜索 / 视图 / 加目录 | `.ws-head-acts .icon-btn`（`style.css:239`） | SVG **16×16** | **26×26**，无边框，圆角 6px |
| 右栏 tab 行 | 刷新 `↻` / 全屏 / 关闭 `✕` | `.fp-actions .mini`（`style.css:2901`） | 字形 **13px**、SVG **14×14** | 宽度约 25–26px、高度仅约 **18–20px**（`padding: 2px 6px` 撑出） |

左栏两个 26×26 圆角块视觉重量一致；右栏三个按钮更小、更扁，同一屏并列时明显不是一个量级。

## 1. 目标 / 非目标

**目标**

1. `.fp-actions .mini` 统一 **26×26** 点击区，`padding: 0`，圆角 7px，去掉边框（与左栏一致）。
2. 图标统一 **16px**：SVG 16×16；`↻` / `✕` 字形 `font-size: 16px`（与 17px 的 `☾/«` 光学大小接近，且不与 16px SVG 冲突）。
3. 三个按钮之间 `gap: 2px`：16px 图标在 26px 盒内左右各留 5px，加 2px 间隙 = 12px，与现状 `padding: 6px` 的节奏一致，总宽只多几像素，tabstrip 继续 `flex: 1` 吃掉余量。
4. tab 行高度不变（桌面 42px / 手机 40px），tab 与按钮仍垂直居中；tab 行底边、与「会话 / 产物」的对齐不受影响。
5. 手机抽屉同样生效（触屏点击区变大，40px 行高仍放得下 26px 按钮）。

**非目标**

- 不改 tab 本身、`.fp-tab-x`（tab 内的关闭 ✕）、tabstrip 逻辑。
- 不改左栏尺寸；不改 `#btn-files` / `#btn-settings`（顶栏 30×30 那组）。
- 不换图标字形、不引入新 SVG。

## 2. 方案（CSS only）

`public/style.css` 替换现有 `.fp-actions` / `.fp-actions .mini` 两条：

```css
.fp-actions { display: flex; align-items: center; gap: 2px; flex: none; }
.fp-actions .mini {
  display: inline-flex; align-items: center; justify-content: center;
  width: 26px; height: 26px; padding: 0;
  border-radius: 7px;
  font-size: 16px;
}
.fp-actions .mini svg {
  width: 16px; height: 16px; display: block;
  fill: none; stroke: currentColor; stroke-width: 1.7;
  stroke-linecap: round; stroke-linejoin: round;
}
```

`.mini` 的 `border: none; background: none` 保持不变；hover 背景仍是 26×26 圆角块。

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/style.css` | `.fp-actions` 加 `gap: 2px`；`.fp-actions .mini` 固定 26×26、`padding: 0`、圆角 7px、字号 16px；`svg` 由 14 改 16 |

无 JS / HTML / 后端改动。

## 4. 验收标准

1. 桌面端展开右栏：`↻`、全屏、`✕` 三个图标的视觉大小与左栏 `☾/«`、工作区行 SVG 一致，点击区都是 26×26。
2. 三个按钮垂直居中于 tab 行（桌面 42px、手机 40px），tab 行高度与「会话 / 产物」的对齐无变化。
3. 最窄 280px 右栏下，tabstrip 与三个按钮不换行、不挤出横向滚动条；多个 tab 时 tabstrip 仍可横向滚动。
4. hover / active（全屏按钮 `aria-pressed="true"`）底色块为 26×26 圆角，不出现边框。
5. 深浅主题下图标颜色仍走 `--muted-2` / `--text`，无硬编码色。
6. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 5. 我自己定的点（不认同可推翻）

1. **字形用 16px 而不是 17px**：左栏 `☾/«` 的 em 内留白大，16px 的 `✕/↻` 光学大小已接近；且与 16px SVG 统一成一个数字，便于以后核对。
2. **保留无边框**：左栏两组都是无边框图标按钮，右栏也去掉边框，只靠 hover 底色表达可点。
3. **`gap: 2px` 而不是 0**：26px 盒 + 5px 内留白 + 2px 间隙 = 原 6px padding 的 12px 节奏，视觉间距不变但点击区变大。

---

## 6. 验收记录（2026-12-11）

- `public/style.css`：`.fp-actions` 加 `gap: 2px`；`.fp-actions .mini` 固定 26×26、`padding: 0`、圆角 7px、字号 16px；`.fp-actions .mini svg` 14→16。
- `node --test public/*.test.mjs` 126/126 通过；`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 已安装 `/usr/local/bin/cdx`，`cdx --version` → `cdx 0.15.5 (codex web)`。
- 浏览器像素复核留待人工：三枚图标与左栏 `☾/«`、工作区行 SVG 的视觉大小、26×26 hover 块、280px 最窄宽度不换行。
