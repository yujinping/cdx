# 规格：图片预览的双指缩放（手机）

> 状态：**代码已交付，待人工验收** · 2026-12-10 · 只改前端

**一句话：** 全屏图片预览支持双指捏合缩放、放大后拖动平移，并且手势期间页面本身不跟着缩放。

---

## 0. 现状与问题

`#lightbox` 里只有鼠标路径：

| 已有 | 实现 |
| --- | --- |
| 滚轮缩放 1–8x（锚点=光标） | `wheel` + `Math.exp(-deltaY * 0.0015)` |
| 放大后拖动平移 | `pointerdown/move/up`，仅 `scale > 1` 时启动 |
| 单击空白关闭 / 双击还原 | `click` / `dblclick` |

手机上：

1. `.lightbox img` 带 `touch-action: none`，**双指捏合被吞掉**，既不缩放图片，也不会触发浏览器缩放；
2. 单指拖动只在放大后可用，而手机根本放不大；
3. 结果就是「看图太费劲」，只能退出去看原图。

右栏文件面板的 `.fp-file-img` 更是纯 `<img>`，一点缩放能力都没有。

---

## 1. 目标 / 非目标

**目标**

1. 双指捏合缩放 1–8x，锚点为两指中点，缩放时跟随中点平移。
2. 放大后单指拖动平移，边界受限，不会把图片拖出屏幕。
3. 缩回 1x 时自动回中；不到 1x 立即夹到 1。
4. 手势期间页面不缩放、不滚动、不选中文字。
5. 手势中的任何移动都不触发关闭；只有「点一下」才关闭。
6. 桌面鼠标行为完全不变（滚轮、拖动、双击还原）。
7. 右栏图片点击后进入同一个全屏预览（一套手势只维护一份）。

**非目标**

- 不做双击缩放（保留现有「双击还原」）。
- 不做左右滑动切换上/下一张。
- 不做惯性滑动、旋转、裁剪。
- 不改图片服务端（`/api/image`）与右栏预览的加载逻辑。

---

## 2. 手势定义

| 手势 | 条件 | 行为 |
| --- | --- | --- |
| 双指捏合 | 同时 2 个 pointer | `scale = startScale × (dist / startDist)`，夹到 1–8；锚点 = 两指中点；同时把中点位移加到平移量上 |
| 双指平移 | 2 个 pointer 且距离基本不变 | 跟随中点移动（同一次捏合里连续生效，不需要单独判定） |
| 单指拖动 | 1 个 pointer 且 `scale > 1` | 平移；边界 clamp |
| 单指轻扫 | 1 个 pointer 且 `scale = 1` | 不动；松手不关闭（移动 >6px 视为手势） |
| 轻点 | 位移 ≤6px、无第二指、非双击 | 关闭预览（沿用现状） |
| 滚轮 | 桌面 | `scale × exp(-deltaY × 0.0015)`，锚点=光标（现状不变） |

缩放公式（与现有滚轮一致，抽成纯函数复用）：

```
x' = px - ((px - x) / s) * s'
y' = py - ((py - y) / s) * s'
```

其中 `(px, py)` 是锚点相对预览区中心的坐标。`s' ≤ 1` 时直接归位 `{scale:1, x:0, y:0}`。

**边界**：设图片在 `scale=1` 时的显示宽高为 `(w, h)`、预览区为 `(W, H)`，则

```
maxX = max(0, (w * s - W) / 2 + 24)    // 留 24px 余量，边缘可稍过头
maxY = max(0, (h * s - H) / 2 + 24)
x ∈ [-maxX, maxX]，y ∈ [-maxY, maxY]
```

不做回弹动画（避免多一层状态），越界即夹住。

---

## 3. 与页面缩放的关系

- `.lightbox` 增加 `touch-action: none`（现在只有 `img` 有），整个遮罩层都不参与页面滚动/缩放。
- 关闭预览后不残留任何 `touch-action` 或 `overflow` 改动——`.lightbox` 是 `position: fixed` 覆盖层，隐藏即结束。
- iOS Safari 上双指缩放页面（双击放大、捏合缩放页面）在遮罩内都被 `touch-action: none` 阻断，图片手势由 Pointer Events 处理。
- 不设置 `user-scalable=no`，页面其余部分保持可缩放。

---

## 4. 多指状态机（实现约束）

`lightboxView` 增加 `pointers: Map<pointerId, {x, y}>`，并保留 `pinch: { dist, midX, midY, scale, x, y }`：

1. `pointerdown`：记录该指；第 2 指落下时立刻快照 `pinch`（起始距离、中点、当前 scale/x/y）。
2. `pointermove`：两指时按 §2 计算；一指时（且 `pinch` 未结束）先按「抬起一指」重建快照，避免跳变。
3. `pointerup / pointercancel`：移除该指；从 2 指变 1 指时重建快照（`startScale` 取当前值、`startDist` 留空待重算），从 1 指变 0 指时结算 `draggedAt`。
4. 任一阶段 `scale` 变化后调用一次 `paintLightbox()`；用 `transform` + `will-change`，不触发重排。
5. `setPointerCapture` 按 pointerId 逐个处理；`pointercancel` 必须清理，防止状态卡死。

---

## 5. 右栏图片

`renderFileViewBody` 的图片分支给 `<img>` 加点击：

- 点击 → `openLightbox(withBase('/api/image?path=…'))`，全屏后可捏合。
- `cursor: zoom-in`，`title="点击全屏预览"`。
- 保持现有 `error` 兜底（破图 → 错误页 + 打开方式）。

---

## 6. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/zoom.js` | 新增纯函数：`clampScale`、`zoomAt`、`panBounds`、`clampPan`、`pinchScale`、`distance/midpoint` |
| `public/zoom.test.mjs` | 上述函数单测（锚点不变式、边界、1x 归位、除零保护） |
| `public/app.js` | lightbox 增加多指状态机（§4）；滚轮改调 `zoomAt`；右栏图片点击进 lightbox |
| `public/style.css` | `.lightbox { touch-action: none; overscroll-behavior: none; }`；`.fp-file-img { cursor: zoom-in; }` |
| `internal/*` | 不改 |

---

## 7. 验收标准

1. 模拟双指张开（两触点从 80px 间距到 320px）：`data-zoom` 从 100% 变大，图片 `transform` 的 scale 同步；中点位置的内容大致不动（锚点正确）。
2. 捏合回 1x 以下：`scale` 停在 1，`x/y` 归零，徽标回到 100% 并隐藏。
3. 放大后单指拖动：图片跟随手指；继续拖到边界后不再移动（`x`/`y` 被 clamp）。
4. 1x 时单指滑动 100px 后松手：不关闭、不移动。
5. 轻点空白：关闭；轻点图片（1x）：关闭（沿用现状）。
6. 手势期间 `visualViewport.scale` 保持 1，页面不缩放、不滚动。
7. 桌面：滚轮缩放、放大后拖动、双击还原，与 0.11.1 行为一致。
8. 右栏图片点击 → 全屏 lightbox，可捏合。
9. `node --test public/*.test.mjs` 全绿（67 + 新增）；`go vet` / `go test ./...` 通过。

---

## 8. 不做的事

- 不做双击放大（移动端双击仍只用于还原，桌面不变）。
- 不做滑动切图、惯性、旋转。
- 不改 `#lightbox` 的 z-index 与视觉样式（除 `touch-action`）。
- 不做图片方向（EXIF）处理。

---

## 9. 两个我自己定的点（不认同可推翻）

1. **1x 时单指滑动不关闭**：现在滑一下也会触发 `click` 关闭，容易误关；改成移动 >6px 不算轻点。
2. **右栏图片点击进全屏**：手机上右栏宽度有限，直接复用 lightbox 比在右栏内做缩放手势省一半代码。
