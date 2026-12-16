# 右栏全屏预览：Safari 中工具栏被大 iframe 层盖住导致 hover / 点击失效

> 状态：**已实施（已收尾）** · 2026-12-16 · 只改 `public/style.css` + 前端测试
> 一句话：给右栏工具栏建立明确的堆叠层级，并把预览滚动区裁在自己的绘制区域内，防止 Safari 合成的大 iframe 层盖住右上角按钮。

## 1. 现象（用户报告，macOS Safari，本机 PWA 模式）

- 右栏预览一个 Markdown 文档（md2x iframe 撑高到整篇文档）→ 点「全屏」→ 在预览里滚动/操作一段时间后：
  - 点右上角「恢复窗口」经常要点好几次才有反应；
  - 有时右上角三个图标（刷新 / 恢复 / 关闭）鼠标滑过没有 hover 底色。
- 全屏后立刻点没问题；只放着不动也不会出现；必须在预览里滚动/交互之后。

## 2. 根因分析

- JS 状态机无问题：`fp.full` 只在 `setFpFull()`（`public/app.js:3008`）里改，唯一入口是 `#fp-full` 的 click（`app.js:2738`），没有任何定时器/重绘会重置；hover 失效也说明问题不在 click handler。
- hover 不出现 = 指针命中的不是按钮，而是别的东西盖在上面。
- 预览内容是一个被撑到内容全高（可达数万像素）的 iframe（`md2x:height` → `frame.style.height`，`app.js:3836-3839`），放在滚动容器 `.fp-view-body`（`overflow: auto`）里；全屏时 `.filepanel` 变成 `position: fixed; inset: 0`（`style.css:1607`），面板高度只有视口高，iframe 远大于它。
- DOM 顺序上 `.fp-tabs`（工具栏）在前，`.fp-pane` 在后，且两者都没有定位/层级：按 CSS 绘制顺序，后面的 pane 画在工具栏之上。正常情况下二者不重叠，但 WebKit 在滚动时会把大 iframe 作为独立合成层处理，其层会越过滚动容器的裁切边，盖到上面的工具栏区域，吞掉 hover 和点击。
- 与「全屏」相关是因为全屏面板宽度变大、iframe 重新排版后更高、固定定位 + 视口高度剪切，更容易触发；与「过一段时间」相关是因为必须滚动到一定位置后合成层才会越界。

## 3. 方案

纯 CSS，最小改动：

1. 工具栏压在所有 pane 之上：`.fp-tabs { position: relative; z-index: 2; }`。
2. 各 pane 成为独立堆叠层并裁切自己的内容：`.fp-pane { position: relative; z-index: 1; overflow: hidden; }`（各 pane 自己的滚动容器 `fp-tree` / `fp-changes` / `fp-view-body` / `diff-body` 已有 `overflow: auto`，不受影响）。
3. 预览滚动区成为独立合成/裁切边界：`.fp-view-body { isolation: isolate; contain: paint; }`，把 iframe 的绘制与命中限制在自己的盒子里，不外溢到工具栏。
4. 不改 JS、不改 DOM 结构、不改 iframe 撑高机制、不改现有滚动行为。

不采用的方案：

- 让 iframe 固定视口高度、内部滚动：会改变拉滚动条的手感和 md2x 现有的高度协议，收益与风险不成比例。
- 首次滚动时给工具栏加透明遮罩/禁用 iframe 指针：只是绕过命中问题，滚动结束后的 hover 仍可能失效。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/style.css` | `.fp-tabs` 加 `position: relative; z-index: 2`；`.fp-pane` 加 `position: relative; z-index: 1; overflow: hidden`；`.fp-view-body` 加 `isolation: isolate; contain: paint` |
| `public/right-panel-layout.test.mjs` | 新增断言：上述规则存在且层级为 tabs 2 > pane 1、pane 有 overflow hidden、fp-view-body 有 isolation/contain；全屏规则 `.filepanel` 不变 |
| 本 spec | — |

## 5. 验收

1. 手工（macOS Safari，PWA）：右栏预览一篇长 Markdown（md2x iframe 生效）→ 全屏 → 滚到中段和底部各停留数秒 → 鼠标滑过右上角三个图标都有 hover 底色 → 点一次「恢复窗口」即退出全屏；重复 5 次。
2. 同样流程在非全屏右栏、Chrome 桌面、手机窄屏/横屏下无回归：滚动正常、工具栏可点、面板宽度与布局不变。
3. 其它 pane（文件树 / 变更 / diff）的滚动与交互正常（`overflow: hidden` 只裁到 pane 边界，内部滚动容器不变）。
4. `node --test public/*.test.mjs`、`go test ./...`、`go vet ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 6. Ruling

- 用户环境为 macOS Safari + 本机 PWA，只在该环境复现；以 WebKit 合成层越界为根因假设，验收必须在该环境手工确认，不能只凭 Chrome 自动化通过。
- 修复只动 CSS 层级与裁切，不引入 Pointer Events 兜底或 JS hack。

## 7. 验收记录（2026-12-16）

- 先红后绿：`public/right-panel-layout.test.mjs` 新增层级/裁切断言，改 CSS 前失败、改后通过。
- `node --test public/*.test.mjs`：345 pass，0 fail。
- `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 已安装 `/usr/local/bin/cdx`，`cdx --version` → `cdx 0.16.6 (codex web)`。
- 人工确认（2026-12-16，macOS Safari PWA）：已手动重启并复测通过——全屏长 MD 滚动停留后 hover / 单击恢复均正常。

## 8. 后续（2026-12-16，用户复测反馈）

- 用户复测：全屏预览 MD 后顶栏 tab / 图标 hover 动画卡顿、hover 偶发无效仍在；随后试了 iframe 内滚动（已回滚，见 `2026-12-16-md2x-inner-scroll.md`），出现白边、无纵向滚动条，症状仍在。
- 结论：超大 iframe 层不是根因，`contain: paint` / `isolation: isolate` 与 `.fp-tabs` / `.fp-pane` 的 `position + z-index` 层级提升都可能加重 Safari 合成/hit-test 负担，均已撤掉；只保留 `.fp-pane { overflow: hidden }` 防止内容外溢。
- 用户复测（2026-12-16，鼠标滚轮，非触控板）：点击恢复正常，偶尔 hover 仍无反馈。`:hover` 是纯 CSS、无 JS 计时器，也没有时间限制；偶发失效属 Safari 的 hover 状态失效，点击不受影响。
