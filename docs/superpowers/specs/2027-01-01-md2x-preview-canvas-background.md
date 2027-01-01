# md2x 预览文档自带画布：修复主题与系统外观不一致时的白底浅字

> 状态：**已批准 · 已实现（待真实窗口截图人工验收）** · 2027-01-01 · 分支 `refactor/kernel-viva`
> 验收记录：`internal/kernel/md2x.go` 新增 `Md2xCanvasCSS`/`InjectMd2xCanvasCSS`，`Md2xPreview`
> 在 `InjectMd2xFrameCSS` 之后注入；`internal/web/md2x_test.go` 新增画布注入/位置/幂等/
> token 对照测试并随契约更新亮色响应断言；`desktop/ui/mdpreview_assets_test.go` 新增
> 改写后保留画布样式的测试。根 `go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`
> （536 通过）、`bash e2e/run-web.sh`（25 通过）通过；`cd desktop && go vet ./... &&
> go test ./... && go tool viva vet` 通过。最小 WKWebView 复测：深色文档 + 浅色系统由
> 白底浅字（255,255,255 / 237,237,239）变为 #33333b 底 + #ededef 字；浅色文档 + 深色系统
> 为 #ffffff 底 + #1f2328 字。真实 cdx-desktop 窗口截图（深/浅 × 系统浅/深、主题切换、
> Safari cdx-web）待人工完成。
>
> 一句话：md2x 预览文档不再靠 iframe 透明露出宿主背景，而是自己画出与宿主 `--panel`
> 相同的画布；应用主题和系统明暗外观任意组合时，正文都不会落在白底或近黑底上。

## 1. 现场与证据

2027-01-01，cdx-desktop 0.16.19，深色主题（`~/Library/Application Support/cdx-desktop/config.json`
里 `theme: "dark"`），macOS 系统外观为浅色。右栏打开 `AGENTS.md` 的 Markdown 预览：

- 预览区整块底色是 `#ffffff`，正文是 `#ededef`（cdx 深色 `--fg`），标题下边框
  `#4d4d58`（cdx 深色 `--border`），行内代码底色是浅色主题的灰（约 `#ebebeb`）。
- 也就是说：文档用的是深色调色板，画布却是浅色。同一份 `AGENTS.md` 在 cdx-web
  （Chrome）里显示正常。

同一台机器上用一个最小 WKWebView（系统外观 light）加载当前 `mdWrapperHTML` 加上经
`rewriteMDDocument` 改写的 `AGENTS.md` 文档，可以逐像素复现同样的白底浅字
（`255,255,255` + `237,237,239`）。在这个最小环境里逐项变因，得到如下结果
（wrapper = 包装页 `html` 的 `color-scheme`，iframe = 嵌入元素上的 `color-scheme`，
未标 iframe 即继承 wrapper）：

| wrapper | iframe | 系统外观 | iframe 区域底色 |
| --- | --- | --- | --- |
| 深色（`html[data-theme="dark"]`） | 继承 | 浅色 | 不透明白 `#ffffff` |
| 深色 | 继承 | 深色 | 透明，露出包装页 `#33333b` |
| 浅色 | 继承 | 浅色 | 透明，露出包装页 |
| 浅色 | 继承 | 深色 | 不透明 `#1e1e1e` |
| 任意 | 强制 light | 浅色 | 透明 |
| 任意 | 强制 light | 深色 | 不透明 `#1e1e1e` |
| 任意 | 强制 dark | 浅色 | 不透明白 `#ffffff` |
| 任意 | 强制 dark | 深色 | 透明 |

去掉 `sandbox`、把文档的 `data-theme` 换成 `light`、换成 `file://` 或 `cdx-md://`
都不改变这张表。规律只有一条：**iframe 文档的 used color-scheme 与系统外观不一致时，
WebKit 给 iframe 画一层不透明的默认画布**（系统浅色 → 白，系统深色 → `#1e1e1e`），
一致时才保持透明。

## 2. 根因

- md2x `--embed` 文档的 `html, body` 是 `background: transparent`，它的画布由宿主提供：
  桌面端由包装页 `html,body{background:<panel>}` 加主题消息 `paint(bg)` 画，Web 端由
  `.filepanel{background:var(--panel)}` 透出。
- 桌面包装页在 8de07a4 为了让滚动条跟随主题，给自身加了
  `html{color-scheme:light}html[data-theme="dark"]{color-scheme:dark}`。`color-scheme`
  会被嵌入元素继承，于是 iframe 的 used color-scheme 跟着**应用主题**走，而不是跟着
  **系统外观**走。
- 两者不一致（本机就是深色应用 + 浅色系统）时，WebKit 给 iframe 画不透明画布，盖住
  包装页的背景；文档文字仍按 `data-theme` 用深色调色板，于是变成白底浅字。反过来
  （浅色应用 + 深色系统）是 `#1e1e1e` 底 + 浅色主题深字，同样不可读。
- Web 端把 `:root{color-scheme:dark}`（浅色时 `:root[data-theme="light"]`）设在宿主
  页上，iframe 同样继承，所以 **Safari（同一 WebKit 规则）打开 cdx-web 时也会出现
  同样的白底浅字**；Chrome/Blink 不会。这就是“预览 md 的行为不一致”。

## 3. 目标 / 非目标

**目标**

1. md2x 预览文档自带不透明、随 `data-theme` 切换的画布，颜色等于宿主预览面板的
   `--panel`：深色 `#33333b`，浅色 `#ffffff`。不再依赖 iframe 透明，也不再受 WebKit
   的 `color-scheme` 规则影响。
2. 应用深/浅 × 系统深/浅 四种组合下，正文、标题、边框、行内代码、代码块、表格和
   图片周围底色都跟随文档主题，颜色正确；主题切换（不重新渲染文档）后画布随之切换。
3. cdx-web 与 cdx-desktop 消费同一份文档（同一处注入），Chrome 与 Safari、Web 与
   Desktop 显示一致。
4. 不改 md2x 本身，不改主题消息协议、包装页滚动模型、滚动条样式和降级路径。

**非目标**

- 不改聊天 Markdown、源码预览、diff、图片预览和 mermaid 图内部配色。
- 不为桌面端或 Web 端各维护一套画布配色；不删除包装页的 `color-scheme`（它只管
  包装页自己的滚动条）。
- 不修 WebKit 的 `color-scheme` 行为，也不把 iframe 的 `color-scheme` 钉成某个值。

## 4. 决策（Ruling）

- **Ruling 1：画布放进 md2x 文档，而不是包装页。** 文档自己画 `html`/`body` 背景，
  主题切换时随 `html[data-theme]` 一起翻转。这样无论系统外观如何、iframe 是否被 WebKit
  画成不透明，看到的都是正确的面板色。
- **Ruling 2：在 kernel 装配 md2x 输出的同一处注入。** 与 `InjectMd2xFrameCSS`、
  调色板注入同层：`Md2xPreview` 对 light 和 dark 都注入一份画布样式；Web 与 Desktop
  拿到同一份 HTML，Web 端（含 Safari）一并修好。不在 desktop 里补 CSS，也不改
  `public/**`。
- **Ruling 3：颜色就是 `--panel` 的两个值。** 浅色 `#ffffff`、深色 `#33333b`，与
  `Md2xDarkPalette` 一样作为 cdx token 的镜像由测试对照 `public/style.css` 防漂移。
- **Ruling 4：选择器同时覆盖 html 与 body。** 注入
  `html,body{background:#ffffff}` 与
  `html[data-theme="dark"],html[data-theme="dark"] body{background:#33333b}`；即使
  md2x 以后改了 body 的透明规则，画布仍由 ours 决定。`.markdown-body` 保持 md2x 的
  透明规则不变（它的 `--color-canvas-default: transparent` 不动）。
- **Ruling 5：加载期仍由现有占位盖住。** iframe 还是 `about:blank` 时 WebKit 的默认
  画布可能仍是白色/近黑；`mdLoadingPlaceholder` 继续盖住 WebView 直到 `painted`，
  本次不改加载协议。

## 5. 行为

### 5.1 颜色矩阵

1. 深色应用（系统浅色或深色）：文档画布 `#33333b`，正文 `#ededef`，边框 `#4d4d58`，
   与 cdx-web 深色一致。
2. 浅色应用（系统浅色或深色）：文档画布 `#ffffff`，正文 `#1f2328`，与 cdx-web 浅色
   一致。
3. 切换主题：包装页仍然只发 `md2x:theme` 消息，文档 `data-theme` 翻转，画布随
   `html[data-theme]` 一起切换；不重新渲染、不重开 WebView、不闪白。
4. 代码块、行内代码、表格、blockquote、链接等块级/行内背景继续用 md2x 自己的
   `--code-bg`/`--color-neutral-muted` 等 token，不因画布改动而变化。

### 5.2 与 Web 一致

1. cdx-web 的 `.filepanel` 本来就是 `var(--panel)`，注入后 iframe 内部画布与之同色；
   Chrome 下视觉无变化，Safari 下修掉白底浅字。
2. 两个宿主拿到的是同一份 HTML（同一注入），不存在“Web 有画布、Desktop 没有”。

### 5.3 不回归

1. 包装页的滚动模型（iframe 高度 = 文档高度、外层滚动）、滚动条样式、`painted`/
   `repaint`/`height` 消息、链接桥、降级路径保持原样。
2. 注入样式不进 `<body>`，仍插在最后一个 `</head>` 之前，与 `data-cdx-frame`、
   `data-cdx-palette` 的相对顺序不变。

## 6. 文件级改动（批准后）

| 文件 | 改动 |
| --- | --- |
| `internal/kernel/md2x.go` | 新增 `Md2xCanvasCSS` 常量（`data-cdx-canvas`）与 `InjectMd2xCanvasCSS(html []byte) []byte`；`Md2xPreview` 在 `InjectMd2xFrameCSS` 之后、调色板兜底之前注入，light/dark 都注入 |
| `internal/web/md2x_test.go` | 先写失败测试：light 与 dark 响应都各含一份 `data-cdx-canvas`；注入位于 `</head>` 前且在 frame 之后；重复调用幂等；缺失 `</head>` 原样返回；画布颜色与 `public/style.css` 的 `--panel`（dark `#33333b`、light `#ffffff`）一致；更新 `TestMd2xPreviewLightOnlyAddsFrameStyle` 等仍按旧契约写死的断言（不是删测试，是随契约修改） |
| `desktop/ui/mdpreview_test.go`（或 `mdpreview_assets_test.go`） | 写失败测试：`rewriteMDDocument` 改写后 `data-cdx-canvas` 与 `data-theme` 都还在，且 `<style>` 内容未被改写成文本；桌面端不再另加画布 CSS（防止两处维护） |
| `e2e/web/tests/files.spec.mjs` | 可选：断言 md2x iframe 内 `html` 的 `background-color` 等于宿主 `--panel` 计算值（Chromium） |

不修改 `public/**`、`desktop/ui/mdpreview_page.go` 的 `color-scheme` 规则、md2x 模板或
主题消息协议。

## 7. TDD 与测试计划（先写失败测试，再写最小实现）

1. kernel/web：`Md2xPreview` 在 light、dark 两种主题以及缓存命中时，输出都带且只带一份
   `data-cdx-canvas`；两种主题同源同序。
2. token 漂移：从 `public/style.css` 读到 `--panel: #33333b;`（深）与 `--panel: #ffffff;`
   （浅），断言与注入的 CSS 一致。
3. 桌面：`rewriteMDDocument` 保留 `data-cdx-canvas`；`mdWrapperHTML` 不新增画布背景逻辑。
4. 真实窗口视觉验收（不可用 headless 快照替代）：在同一台 macOS、同一提交下分别
   - 深色应用 + 浅色系统（当前机器）：打开 `AGENTS.md`，背景 `#33333b`、文字
     `#ededef`；白底浅字消失；
   - 浅色应用 + 深色系统：背景 `#ffffff`、文字 `#1f2328`，不出现 `#1e1e1e` 底；
   - 深/浅主题互相切换后复核，画布随 `data-theme` 切换，无需重开文件；
   - 用 Safari 与 Chrome 各开一次 cdx-web 深色 + 浅色系统，md2x 预览一致。
5. 回归：`cd desktop && go vet ./... && go test ./... && go tool viva vet`；根
   `go vet ./... && go test ./...`；`node --test public/*.test.mjs`；`bash e2e/run-web.sh`。

## 8. 验收标准

1. 深色应用 + 浅色系统下打开 `AGENTS.md`：不再白底浅字，画布 `#33333b`、文字
   `#ededef`、与 cdx-web 一致。
2. 浅色应用 + 深色系统下：画布 `#ffffff`、文字 `#1f2328`，不出现反底。
3. 四种“应用主题 × 系统外观”组合、以及主题切换后，画布与正文颜色始终匹配；切换不
   重载文档、不闪白。
4. cdx-web（Chrome、Safari）与 cdx-desktop 显示一致，Safari 深色 + 浅色系统不再白底。
5. 包装页滚动、滚动条、`painted`/`repaint`、链接桥、降级路径无回归；第 7 节测试与
   真实窗口截图人工对照通过。
