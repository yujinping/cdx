# 规格：把「会话 / 产物」tab 的底部指示条改成真矩形

> 状态：**已批准并实现**（选 `border-radius: 0`）· 2026-12-10 · 只改前端一行 CSS（`public/style.css:876`）

**一句话：** 指示条的 `border-radius: 3px 3px 0 0` 与 3px 的高度相等，两端成了 1/4 圆——手机 DPR 2/3 下看着像一颗蓝色胶囊；改成直角即恢复长方形。

---

## 0. 问题（实测）

`style.css:869-880`：

```css
.agent-tab::after {
  left: 8px; right: 8px; bottom: 0;
  height: 3px;
  border-radius: 3px 3px 0 0;   /* ← 半径 = 高度 */
  background: var(--accent);
}
```

`border-radius` 的 3px 吃满了 3px 的高度，左右上角各是一个 1/4 圆，矩形只剩中间一段；在 DPR 2/3 的手机上被放大后非常明显。

390×120 视口、DPR 3、headless Chrome 截图逐行量指示条宽度（device px，蓝 `#4f8cff` 像素）：

| 行（自上而下） | 现状 r=3 | r=0（直角） |
| --- | --- | --- |
| 第 1 行 | **73** | 87 |
| 第 4 行 | 84 | 87 |
| 最后 3 行 | 87 | 87 |

现状顶行比底行窄 14 device px（两端各收 7），所以看着是"两头圆的胶囊"而不是长方体。

---

## 1. 目标 / 非目标

**目标**

1. 指示条四条边都是直角，任意一行像素宽度一致（DPR 3 下逐行宽度差 ≤ 1 device px）。
2. 桌面 1x 与手机 2x/3x 一个样；深浅色主题一致。

**非目标**

- 不改高度（3px）、左右内缩（8px）、位置（`bottom: 0`）、颜色、`opacity` 过渡。
- 不改 tab 自身的 8px 圆角、hover 底色、文字。
- 不动顶栏 6px 的下边距（指示条与顶栏下边框之间那道空隙是既有设计）。
- 不动 `.fp-tab`、设置页等其他下划线。

---

## 2. 实现要点

`public/style.css:876`：`border-radius: 3px 3px 0 0;` → `border-radius: 0;`

**备选**（若嫌 1x 屏上直角边缘有锯齿）：`border-radius: 1px;` —— DPR 3 实测顶行 85 / 中间 87，肉眼仍是矩形。二选一，一行即可切换。

---

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/style.css` | `.agent-tab::after` 的 `border-radius` 改 0（一行）；注释补一句"半径不能等于高度，否则两端成半圆" |

---

## 4. 验收标准

1. 390×120 @ DPR 3 截图：指示条蓝色像素逐行宽度全部相等（±1），不再是"顶窄底宽"。
2. 375 / 480 / 390 三个宽度 + 深浅色主题，肉眼为长方形；`prefers-reduced-motion` 下不变（只影响 `transition`）。
3. 1440×900 @ DPR 1 截图：与现状对比只差两端直角，宽度/位置/颜色不变。
4. 两条 tab（会话 active、产物 inactive）active 切换时仍是 0.14s 淡入，不出现跳动。
5. `node --test public/*.test.mjs`、`go build ./...`、`go test ./...` 通过。
6. 构建后 `install -m 755 cdx /usr/local/bin/cdx`，`cdx --version` 校验；提示人工重启，不自动重启。

---

## 5. 实现备注（2026-12-10）

- 落地 `border-radius: 0`，并在原地补了注释说明"半径不能等于高度"。
- 复测（headless Chrome 逐行量蓝色像素，390 / 375 / 480 @ DPR 3）：

| 视口 | 行数 | 每行宽度（device px） | 起始/结束 x |
| --- | --- | --- | --- |
| 390 @3x | 9 | 全部 87 | 60 / 146 |
| 375 @3x | 9 | 全部 87 | 60 / 146 |
| 480 @3x | 9 | 全部 87 | 60 / 146 |

  对比改动前的"顶行 73 / 底行 87"，两端各收的 7 device px 已消失。
- 1440 @1x：指示条 3 行，每行 29 device px，位置与改动前一致（仅两端变直角）。
- 构建安装后 `strings /usr/local/bin/cdx` 已找不到 `border-radius: 3px 3px 0 0`，能找到 `border-radius: 0`，确认新资源进了二进制。
