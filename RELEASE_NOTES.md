# v0.12.2 — 2026-12-10

## 修复

- **手机端会话区能左右滑了**（上下滑动时冒横向滚动条、内容跟着左右晃）
- 三处一起收口：
  1. `#messages` 之前只有 `overflow-y: auto`，按规范 `overflow-x` 被算成 `auto`，整列就成了横向可滚区域 → 显式设成 `hidden`，并关掉横向的滚动链
  2. `html` / `body` 加 `overflow-x: hidden`，任何溢出元素都拖不动整页
  3. diff、表格、代码块这些本来就要横向滚的容器加 `overscroll-behavior-x: contain`，手势不再冒泡到会话区（iOS 上「竖着滑却左右晃」的常见成因）
- 长代码行、宽表格、diff 仍可在各自容器里横向滚动，内容不会被裁掉

## 验证

- 320 / 390 / 1280 三档实测：`document.scrollWidth` 恒等于视口宽，`#messages` 的 `overflow-x` 为 `hidden`
- 注入超长代码行与超宽 diff：两者在各自容器内仍可横向滚动（`scrollWidth > clientWidth`），会话列宽度不变
- 截图核对小屏排版未受影响

## 升级

```
cdx stop && cdx start
```
