# 规格：回到底部按钮改成正圆

> 状态：**已实现** · 2026-12-11 · 依据用户反馈「回到底部的按钮看起来不是圆的」
> 范围：`#btn-latest`

**一句话：** 现在 `border-radius: 999px` + `padding: 6px 12px`，盒子约 32×28，是个胶囊；改成 32×32 固定方形 + `border-radius: 50%`，内容居中。

---

## 0. 现状

- `.latest-btn`（`style.css:1938`）：`border-radius: 999px; padding: 6px 12px; font-size: 11.5px`。
- 内容只有一个 `↓` 字形，盒子宽度由字形 + 左右 padding 撑出，约 32px；高度约 28px（字高 ~14 + 12 padding + 2 border）。
- 圆角把两端拉满，但宽高不等，视觉是胶囊而不是圆。

## 1. 目标 / 非目标

**目标**

1. 固定 32×32，`border-radius: 50%`，`display: inline-flex` 居中内容，`padding: 0`。
2. 保留 `↓` 字形（不换图标、不改 HTML / JS），字号 11.5→13px，`line-height: 1`。
3. `hidden`、移动端 `right/bottom` 定位、阴影、配色不变。

**非目标**

- 不改点击行为（`scrollToBottom(true)`）。
- 不改位置、z-index、显隐阈值。

## 2. 方案（CSS only）

```css
.latest-btn {
  position: absolute;
  right: 28px;
  bottom: 190px;
  z-index: 15;
  width: 32px;
  height: 32px;
  padding: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  font-size: 13px;
  line-height: 1;
  background: var(--panel-2);
  border-color: var(--border);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.45);
}
```

`.latest-btn[hidden] { display: none; }`（0,2,0）仍高于 `display: inline-flex`，显隐不受影响。

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/style.css` | `.latest-btn` 固定 32×32 圆形、flex 居中、字号 13px |

## 4. 验收标准

1. 按钮宽高相等、四角圆弧连续，看起来是正圆。
2. `↓` 在圆内水平垂直居中。
3. 会话滚离底部时出现、点击回到底部后隐藏；手机 16px / 168px 定位不变。
4. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 5. 我自己定的点（不认同可推翻）

1. **保留 `↓` 字形而不是换 SVG**：这次只解决「不圆」，不扩大改动面。
2. **32px**：与相邻的 `.mini` 26px、`.icon-btn` 30px 同一量级，又不至于在窄屏挡内容。

---

## 6. 验收记录（2026-12-11）

- `.latest-btn` 改为 32×32、`padding: 0`、`inline-flex` 居中、`border-radius: 50%`、字号 13px；`[hidden]` 规则仍优先。
- `node --test public/*.test.mjs` 129/129 通过；`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 已安装 `/usr/local/bin/cdx`，`cdx --version` → `cdx 0.15.5 (codex web)`。
- 正圆外观待人工确认。

- 修正记录：浅色主题下 `box-shadow: none`，背景改中性灰 `#e9edf1`、边框 `#d7dde4`、字形 `--text-dim`，hover `#dfe5ec`；不使用发送按钮的 `--accent` 蓝。`node --test` 129/129、`go build` + `install` 通过。
