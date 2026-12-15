# 规格：macOS Safari 安装态打开右侧栏后出现整页滚动条

> 状态：**已批准、实现并通过 Safari PWA 人工复测** · 2026-12-15 · 只改前端布局与测试
> 来源：macOS 26 Safari 生成的 PWA 中，点击右侧栏开关后出现滚动条，需要适配。
> 修订记录：首版把右栏改成 Grid 拉伸后，静态测试和短内容页面通过，但真实长文件树 / 文档预览仍可把整行撑高。本次修订补上 Grid 子项的最小高度约束，首版不算完成。
> 实现验证：`node --test public/*.test.mjs` 193/193；`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过；已安装 `/usr/local/bin/cdx`，`cdx --version` → `cdx 0.15.16 (codex web)`。真实 Safari PWA 内已人工复测通过。

**一句话：** 桌面右栏改用 `#app` 网格的实际剩余高度贴底，不再用整窗 `100dvh` 加顶部偏移拼高度；这样无论应用因为 PWA 顶部适配多出多少顶距，右栏都不会把文档撑出视口。

---

## 0. 根因

这不是右栏内容本身需要滚动，而是右栏外框比视口高了 12px：

1. 安装态 PWA 的顶部适配通过 `@media (display-mode: standalone)` 给 `#app` 加了 `padding-top: calc(env(safe-area-inset-top) + 12px)`。这个媒体查询不只匹配 iOS，也匹配 macOS Safari 生成的 PWA。
2. 桌面右栏打开后是 Grid 第三列，并用“相对顶部偏移 + 整窗高度”定位：
   - `top: calc(var(--topbar-h) - var(--convo-tabs-h))`
   - `height: calc(100dvh - var(--topbar-h) + var(--convo-tabs-h))`

   两部分相加正好是一个 `100dvh`，但 Grid 内容从 `#app` 的 12px 顶距之后开始，所以面板底边落在视口下方 12px。
3. 首版把右栏改成 `height: auto; align-self: stretch` 后，仍漏掉了 Grid 子项的自动最小高度。`#app` 没有显式行轨道，右栏占用的隐式行仍是 `auto`；而 `.filepanel` 的 `min-height` 仍为 `auto`，会采用文件树或预览内容的最小高度。
4. 因此内容一长，隐式 Grid 行就比 `#app` 的固定高度更长，右栏随之拉伸，把同一行的主区连同底部输入区一起推到视口外。`html, body` 的 `overflow-x: hidden` 又使另一轴计算为可滚动，最终表现为整页纵向滚动条。12px standalone 顶距会让外框更容易超出视口，但不是长内容撑高整行的必要条件。

单纯隐藏根滚动条只会把多出的面板截掉；单纯把顶部压边条限制到触屏能消掉这次触发条件，但以后任何顶部安全区或布局顶距仍会再次撑出视口。本次修右栏的定位不变量。

Chrome 1200×800 下的可控复现（给 `#app` 加 12px 顶距、右栏打开、文件树塞入 300 行）：

- 首版：Grid 行高 8281.64px，右栏底边和输入区底边均为 8293.64px，`body.scrollHeight` 为 8294px。
- 给桌面普通右栏补 `min-height: 0` 后：Grid 行高 788px，右栏底边和输入区底边均为 800px，文件树内部可滚动 7494px，`body.scrollHeight` 回到 800px。

## 1. 目标 / 非目标

**目标**

1. macOS 26 Safari 安装态 PWA 打开或关闭右侧栏时，不出现整页纵向滚动条；右栏底边与应用可视区底边齐平。
2. 右栏顶部继续与顶栏第二行对齐：标签栏仍占 `var(--convo-tabs-h)`，面板从该行顶部开始。
3. 右栏高度跟随 `#app` 的实际可用高度，且内容的最小高度不能反向撑大 Grid 行；非安装态、带安全区、缩小窗口、长文件树和长文档预览时都成立。
4. 保留已有的 iOS 顶部压边条及 12px 内容让位，不扩大本次视觉改动。

**非目标**

- 不允许改变右栏内部文件树、预览等区域的正常滚动；全局禁止滚动不是修复。
- 不改 PWA manifest、`theme-color`、顶部压边条高度或 standalone 判定。
- 不改手机竖屏抽屉、手机横屏常驻“对话”Tab、右栏全屏模式。
- 不改右栏宽度上限、拖拽逻辑、开合动画或后端。
- 不发版，不修改版本号、变更日志和发布说明。

## 2. 方案

### 2.1 桌面右栏贴在 Grid 内容区底部

在现有 `min-width: 821px` 的桌面布局中，只对“普通、非全屏”的右侧栏改为由 Grid 拉伸定位：

- 右栏仍占第三列，宽度仍由 `var(--fp-w)` 对应的 Grid 轨道提供；
- 用非自动的顶部外边距保留 `var(--topbar-h) - var(--convo-tabs-h)`，模拟原来从顶栏第二行开始的位置；
- `align-self: stretch` 让底部直接贴住 Grid 内容区底部，不再设置基于 `100dvh` 的高度；
- 加 `min-height: 0`，把 Grid 子项的自动最小高度从内容最小高度改成零。这样隐式 `auto` 行会被 `#app` 的固定高度约束，右栏只占剩余空间；已有的 `.fp-tree`、`.fp-changes`、`.fp-view-body` 等 `min-height: 0 + overflow: auto` 就会在各自区域内部滚动；
- 将原先 fixed 基准留下的 `top` / `right` / `bottom` 明确归零为 `auto`，避免相对定位偏移参与计算。

选择器必须排除全屏右栏与手机横屏布局。全屏右栏依赖 `inset: 0`；手机横屏使用两行 Grid，并由后置规则自行指定行列。把本规则限定到桌面普通右栏，二者不会继承顶部外边距。

这样底部约束来自同一个 `#app` 内容盒：顶部安全区、PWA 的 12px 让位、软键盘写入的 `--kb-inset`，以及实际 Grid 行高都会自然被算进去，不需要再把这些值逐个从 `100dvh` 中扣除。

### 2.2 为什么不选另外两种做法

- **只隐藏 `html` / `body` 的纵向滚动**：能遮住滚动条，但右栏仍长出视口 12px，底部内容会被裁掉；只是把可见故障改成隐性故障。
- **只把顶部压边条限定到触屏设备**：macOS 这次会恢复正常，但右栏仍错误地把“视口高度”当成“自己的可用高度”。以后改动安全区或 `#app` 顶距时还会复发。
- **给右栏加 `overflow: hidden` 来强制最小高度归零**：虽然能解决 Grid 撑行，但右栏的拖拽手柄绝对定位在左缘外 4px，会被一起裁掉。使用 `min-height: 0` 即可断掉内容对行高的贡献，不改变右栏外框的溢出属性。

## 3. 文件级改动（批准后）

| 文件 | 改动 |
| --- | --- |
| `public/style.css` | 在桌面普通右栏的现有规则上补 `min-height: 0`；不加 `overflow: hidden`；继续排除全屏与手机横屏 |
| `public/right-panel-layout.test.mjs`（新） | 源码回归测试：桌面右栏不再以 `100dvh` 算高，改为贴底拉伸并显式允许收缩；不作用于全屏或手机横屏 |

不修改 `public/index.html` 与 `public/app.js`。

## 4. TDD 与验收

先写 `public/right-panel-layout.test.mjs` 并确认它在现有 CSS 上失败，再改样式。测试覆盖：

1. 桌面普通右栏的规则含 `align-self: stretch` 与从顶栏第二行开始的顶部外边距，不再含以 `100dvh` 为底的 `height`。
2. 桌面普通右栏含 `min-height: 0`，且不加 `overflow: hidden`，避免裁掉左缘外伸的拖拽手柄。
3. 该规则排除 `.fp-full` 与 `html[data-layout="phone-landscape"]`，全屏的 `inset: 0` 和横屏的行列规则仍保持原样。
4. `html, body` 仍保留现有的 `overflow-x: hidden`；没有用全局 `overflow: hidden` 掩盖问题。
5. iOS standalone 的顶部压边条、`#app` 顶距与全屏右栏安全区规则保持不变。

人工验收：

1. 在 macOS 26 Safari 生成的安装态 PWA 中，打开含数百个项目的文件树和长 Markdown 文档，再反复开关右侧栏：不出现整页滚动条；右栏底边和输入区都留在视口内，文件树 / 预览只在自身区域滚动。
2. 打开文件树、改动列表和文件预览时，只有对应内容区内部按需滚动，右栏外框不移动。
3. 右栏标签中心线与顶栏“会话 / 产物”一致；拖宽右栏、展开/收起左栏、缩放窗口后仍贴底。
4. 右栏全屏时仍铺满整个应用窗口，退出全屏后重新贴底且无滚动条。
5. Safari 标签页、Chrome 桌面、iPhone 竖屏和手机横屏的布局没有变化。
6. `node --test public/right-panel-layout.test.mjs` 与 `node --test public/*.test.mjs` 全绿，`go test ./...` 通过。

## 5. Rulings（按最保守解释）

1. **只修桌面普通右栏**：全屏和手机横屏都有独立高度模型，不借本次改写。
2. **不限制顶部压边条的运行平台**：它在 macOS standalone 里可能仍有既有视觉作用；本次只消除由它暴露出的高度计算错误，不顺手改变外观。
3. **不隐藏根滚动条**：验收要求外框真正不超出视口，而不是让溢出不可见。
4. **不改右栏内部滚动**：文件树和预览内容仍可滚动，这是功能而不是缺陷。
5. **用 `min-height: 0`，不用 `overflow: hidden` 收紧右栏**：前者只消除 Grid 子项的内容最小高度，右栏左缘外伸 4px 的拖拽手柄仍可命中。
