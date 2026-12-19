# 窗口缩放自适应：修复 WKWebView 高度塌陷 + 右栏窄窗覆盖

> 状态：**已实现（本地验收通过）** · 2026-12-19
>
> 范围：`public/app.js`、`public/style.css`、`desktop/main.go`、新增 `public/window-resize-layout.test.mjs`

## 1. 问题

在 `cdx-desktop.app`（mygo / WKWebView）里拖动窗口改大小后，布局不自适应：窗口内容高度 572px 时，`#app` 只剩 272px 高，界面缩在顶部一条，下方大片空白；再把窗口拉大也回不来，只有刷新才恢复。

实测（macOS 12.7.6 / mygo v1.0.0-beta.14，测试程序 `win.SetSize(900, 600)` 后用 `Page.Eval` 读取）：

| 时刻 | innerHeight | `--kb-inset` | `body.className` | `#app` 高 |
| --- | --- | --- | --- | --- |
| 初始 1400×900 | 872 | 0px |  | 872 |
| 缩到 900×600 | 572 | **300px** | **kb-open** | **272** |
| 再拉到 1100×700 | 672 | 0px |  | **272（未恢复）** |

## 2. 根因

1. `initVisualViewport()`（`public/app.js:5312`）给所有设备装了 iOS 软键盘补偿：监听 `visualViewport` 的 resize/scroll，算 `inset = 100dvh 探针高 − vv.height − vv.offsetTop`，大于 60px 就当软键盘弹出 → 写 `--kb-inset` + `body.kb-open`。
   桌面窗口缩放的一瞬间，`visualViewport` 先变成新高度（572）而 `100dvh` 探针还是旧值（872）→ `inset = 300` → 误判成软键盘。缩放结束后不再有 vv 事件，误判一直挂着。
2. `#app` 的高度是 `calc(100dvh - var(--kb-inset, 0px))`（`public/style.css:132`）。macOS 12 的 WKWebView 在 `--kb-inset` 变化后不会重新计算这个 calc 高度（实测把 var 改回 0px 后 `getComputedStyle(#app).height` 仍是 271.98px，切一次 `display` 才恢复 572px）。所以后来即使 var 复位，页面也还是塌的。
3. 桌面浏览器 / Chrome 里不会触发：没有 vv 与 dvh 的瞬时错位、也没有这个 WebKit 失效问题；所以只在 WKWebView 桌面窗口里看到。
4. 实现期实测补充（macOS 12 WKWebView）：窗口 `SetSize` 缩放后 `window.innerHeight` / `document.documentElement.clientHeight` 已是新值，但 `100vh` / `100dvh` 等**视口单位**会卡在上一次布局的像素值上（探针 `height:100dvh` 实测 900×600 → 1100×700 时停在 572 不变），`#app` 因此跟着停在旧高度；直到根元素发生一次样式失效（改写根元素上的自定义属性、切一次 `display`）才恢复。而且这次样式失效**必须在下一个任务里**（`setTimeout`）触发——在 `resize` 事件里同步改会被 WebKit 随后的视口更新吞掉。
5. 附带：右栏（`#filepanel`）打开时，三栏在 821px 宽就开始并排，窗口 900px 时会话区只剩 312px，输入框下方「完全权限 / 模型 / 强…」全截断（实测 900×640：side 288 + main 312 + fp 300）。

## 3. 目标

1. 桌面窗口任意缩放（缩小、放大、最大化、快速拖动）后，布局高度始终贴住视口，不出现空白条、不需要刷新。
2. 触摸设备（手机 / iPad PWA）的软键盘弹出/收起仍正常（输入框抬到键盘上方）。
3. 窄窗口下三栏不硬挤：并排只在宽度足够时；不够时右栏改成覆盖层。
4. 窗口有最小尺寸，不会拖到不可用。

## 4. 方案

### 4.1 软键盘补偿只在触摸设备启用（app.js）

- `initVisualViewport()` 开头：`if (!window.matchMedia('(pointer: coarse)').matches) return;`——桌面鼠标 / WKWebView 没有软键盘，不参与。
- 触摸设备加固：`window.addEventListener('resize', schedule)`，且 resize 后 ~250ms 再跑一次 `apply()`，瞬时错位不会把 `kb-open` 挂住。

### 4.2 不再用 `--kb-inset` + calc 改 `#app` 高度（style.css + app.js）

- `style.css`：`#app` 去掉 `height: calc(100dvh - var(--kb-inset, 0px));`，保留 `height: 100vh; height: 100dvh;`，注释同步。
- `app.js` `apply()`：算出 kb 后直接操作 `#app`：
  - `kb > 0` → `app.style.height = (layoutH - kb) + 'px'`；
  - `kb === 0` → `app.style.height = ''`（回到 CSS 的 `100dvh`）。
  - 仍设 `body.kb-open`（composer 内边距用）；删除 `--kb-inset` 的写入。
- 绕开 WebKit「custom property + calc + dvh 不失效」的问题（元素内联高度变化能稳定触发重排）。

### 4.3 三栏只在宽窗口并排（style.css + app.js）

- CSS：`@media (min-width: 821px)` 里 `body.fp-open #app` 的网格规则、`side-collapsed.fp-open` 变体、右栏 `position: relative` 的规则，断点改为 `@media (min-width: 1100px)`。821–1099px 时右栏走默认 `fixed` 覆盖样式（不挤会话区）；≤820px 手机样式不变。
- JS `widthCap()`：并排钳制由「给会话区留 300px」改为「留 480px」（`MAIN_MIN_W`），且仅当 `innerWidth >= 1100` 且 `fp-open` 时生效；`GRID_MIN_W = 1100` 常量与 CSS 注释互相引用。
- `resize` 监听到时间照旧按 localStorage 里的宽度重新 `applyWidth` 钳制。

### 4.4 桌面窗口最小尺寸（desktop/main.go）

- 主窗口 `WindowOptions` 加 `MinWidth: 640, MinHeight: 480`。
- 错误窗口加 `MinWidth: 480, MinHeight: 320`。

### 4.5 刷新 WKWebView 卡住的视口单位（app.js，实现期补充）

- 新增 `initViewportUnitRefresh()`：`(pointer: coarse)` 直接 return（触摸设备走 4.1 的键盘补偿）；否则监听 `window resize`，在**下一个任务**（`setTimeout(..., 0)`，合并同一帧内的多次 resize）里把根元素上的 `--viewport-refresh` 改成递增序号，逼 WebKit 重算 `100vh/100dvh`（该自定义属性只用于触发失效，CSS 不消费它）。
- 启动时在 `initVisualViewport()` 后调用 `initViewportUnitRefresh()`。
- 实测：`resize` 事件里同步改无效（连续拖动后 `#app` 仍停在 572）；`setTimeout(0)` 有效，连续拖动（20 步 × 30ms）结束 300ms 后 `#app` 高度 == `innerHeight`，拖动过程中最多滞后一帧。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/app.js` | `initVisualViewport` coarse gate + resize 复算 + 改用 `#app.style.height`；新增 `initViewportUnitRefresh`（窗口缩放后刷新视口单位）；`widthCap` 480 / 1100 |
| `public/style.css` | `#app` 高度去 `--kb-inset` calc；右栏三栏断点 821 → 1100 |
| `desktop/main.go` | 窗口最小尺寸 |
| `public/window-resize-layout.test.mjs`（新建） | 源码断言：coarse gate、无 `--kb-inset` calc、`style.height`、`initViewportUnitRefresh`、1100 断点、480 钳制、`MinWidth/MinHeight` |
| 本 spec | 实现后补验收记录 |

不动：根 `go.mod` / `go.sum`、服务端、token、状态文件、桌面的其它行为。

## 6. 测试与验收

自动化：

1. `node --test public/*.test.mjs`：新增断言通过，其余 464 项不回归。
2. 根 `go test ./...`、`cd desktop && go vet ./... && go test ./...` 通过。
3. WKWebView 实测（mygo 测试程序）：1400×900 → 900×600 → 1100×700，每步 `#app` 高度 == `innerHeight`；`--kb-inset` 不再出现；body 无 `kb-open`。
4. Chrome 视口实测（CDP）：1100 宽 fp 打开 → 三栏；1000 宽 fp 打开 → 右栏覆盖、主区 = 视口 − 侧栏；无横向溢出。

手工：

1. `cdx-desktop.app` 拖动改大小（缩/放/最大化）→ 布局始终贴合，无空白条。
2. 右侧栏打开时把窗口缩到 ~1000 宽 → 右栏覆盖在内容上而不是把会话挤窄；拉宽回去变并排。
3. 窗口最小只能拖到 640×480。
4. 手机（如有）键盘弹出/收起：输入框在键盘上方，收起后恢复。

## 7. 非目标

- 不改其它排版（内容列 1040px 上限、侧栏宽度拖拽范围、字号等）。
- 不做侧栏 icon rail 折叠态。
- 不改 mygo / 桌面壳其它逻辑。

## 8. 验收记录（2026-12-19）

自动化：

- `node --test public/*.test.mjs`：471 pass（含新增 7 项）。
- `go vet ./... && go test ./...`、`cd desktop && go vet ./... && go test ./...`：通过。

WKWebView 实测（mygo，候选 cdx 隔离实例；1400×900 打开会话 + 右栏，逐步 `SetSize`，每次 1.2s 后 `Page.Eval` 读取）：

| 窗口 | innerWidth×innerHeight | `#app` 高 | `--kb-inset` | body | 列 / 右栏 |
| --- | --- | --- | --- | --- | --- |
| 1400×900 | 1400×872 | 872 | 空 | 空 | 288 / 1112（右栏关） |
| 打开右栏 | 1400×872 | 872 | 空 | fp-open | 288 / 812 / 300，右栏 relative |
| 900×600 | 900×572 | 572 | 空 | fp-open | 288 / 612，右栏 fixed 覆盖 |
| 1100×700 | 1100×672 | **672** | 空 | fp-open | 288 / 512 / 300，右栏 relative |
| 1000×700 | 1000×672 | 672 | 空 | fp-open | 288 / 712，右栏 fixed 覆盖 |
| 640×480 | 640×452 | 452 | 空 | fp-open | 640，侧栏收起、右栏 fixed |
| 1400×900 | 1400×872 | 872 | 空 | fp-open | 三栏 |

（修复前：900×600 时 `--kb-inset=300px`、`kb-open`、`#app=272`；再放大到 1100×700 后 `#app` 仍是 272，必须刷新。）

Chrome（CDP headless，同样五档宽度）：`docScrollW == vw` 无横向溢出；1400/1100 三栏并排（1100 会话区 512 ≥ 480）；1000/900 右栏 fixed 覆盖、会话区 = 视口 − 侧栏（712 / 612）；640 进入手机样式。触摸模拟（390×844，`pointer: coarse`）：`#app` = 844 = innerHeight，无 `kb-inset` / `kb-open`。

待手工验收：`cdx-desktop.app` 手动拖动改大小（缩/放/最大化）；手机软键盘如可用再确认一次。
