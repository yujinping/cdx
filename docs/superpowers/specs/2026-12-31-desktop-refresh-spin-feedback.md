# Desktop 右栏「刷新」按钮：点击反馈（旋转 + 失败提示）

> 状态：**已批准** · 2026-12-31 · 分支 `refactor/kernel-viva`
>
> 一句话：右栏头部的「刷新」现在点击后没有任何反馈，看起来像没反应；按 Web 的
> `#fp-refresh.spinning` 行为补上旋转动画（至少 0.6s）与失败 toast。

## 1. 用户需求

> 右栏的刷新按钮点击没有动画效果，会让人以为没有反应，还是真的没有反应？

结论：**真的有刷新**（`RefreshFileTree` / `RefreshChanges` 会重新请求），但按钮点击后
没有任何可见变化（无旋转、无 toast），本地很快返回时用户感知为「没反应」。

## 2. 决策（Ruling）

- **Ruling 1**：对齐 Web（`public/app.js` `#fp-refresh` 点击处理 + `style.css` `#fp-refresh.spinning`）：
  - 点击后图标旋转至少 0.6s（Web 最少 0.5s、`fpSpin 0.7s` 一圈；桌面取 600ms 转满一圈，
    结束时正好回到 0°，不跳变）。
  - 旋转窗口内重复点击忽略（Web `if (btn.classList.contains('spinning')) return;`）。
  - 刷新失败 `toast("刷新失败：" + err)`（Web：`toast(err.message || '刷新失败')`）；
    成功不 toast（与 Web 一致）。
  - 刷新语义不变：会话列停在「变更」时刷变更，否则刷文件树。
- **Ruling 2**：动画时钟用 `vui.Canvas().Now()`（driver 虚拟时钟可测）与
  `vui.Canvas().RequestFrame()` 驱帧；角度经 `gfx.IconTransform{Rotate}` 画在图标上
  （不改变按钮布局与点击区）。不引入全局 ticker，窗口关掉后不再请求帧。
- **Ruling 3**：不做「刷新中」禁用态、不显示成功 toast、不做骨架屏（与 Web 一致的最小反馈）。

## 3. 行为

- 点「刷新」：立即调用刷新（变更/文件树），记录 `refreshStart = canvas.Now()`，`refreshSpin = true`；
  错误 → `toast("刷新失败：…")`。
- 每帧：`elapsed = now - refreshStart`；`0 ≤ elapsed < 600ms` 时图标角度
  `elapsed/600ms × 360°`，并 `RequestFrame()`；`elapsed ≥ 600ms` 时停止（`refreshSpin=false`），
  图标回到静止角度。
- 旋转期间再次点击：忽略（不重复请求）。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/rightpanel.go` | `refreshSpinWindow` 常量、`refreshSpinAngle`、`refreshIconButton`、`refreshActivePanel` 防重入 + 失败 toast、`panelState.refreshSpin/refreshStart` |
| `desktop/ui/refresh_test.go`（新） | `TestPanelRefreshButtonSpinsForFeedback`、`TestPanelRefreshFailureToasts` |

## 5. 验收标准

1. 点「刷新（文件）」→ 后端 `FS` 被再次调用；图标几何在窗口内变化（旋转），窗口后回到原样；
   窗口内重复点击不再请求。
2. 会话列停在「变更」时点「刷新」→ 调 `GitStatus` 刷新变更。
3. 刷新失败 → `toast` 文本含「刷新失败」。
4. `cd desktop && go vet ./... && go test ./... && go tool viva vet` 全绿。

## 6. 不做的事

- 不改 Web UI。
- 不把刷新改成异步/并发（仍同步请求，窗口内按钮不 disable 视觉态）。
- 不刷新「变更」计数（属于 变更 标签自己的 10s TTL 逻辑）。
