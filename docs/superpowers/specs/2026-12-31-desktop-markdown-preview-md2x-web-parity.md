# Desktop Markdown 文件预览复用 Web md2x 渲染

> 状态：**已批准 · 已实现（待真实窗口截图人工验收）** · 2026-12-31 · 分支 `refactor/kernel-viva`
> 验收记录：`cd desktop && go vet ./...`、`go tool viva vet` 通过；`go test ./...` 除既有无关失败
> `TestFILES01` 外全绿（`TestFILES01` 在 HEAD 上同样失败）；根 `go vet ./...`、`go test ./...`、
> `node --test public/*.test.mjs`（499）通过；`cdx 0.16.19` 与 `cdx-desktop 0.16.19`（DMG）
> 已构建安装。第 6 节「真实窗口视觉验收」需要人工打开 cdx-web 与 cdx-desktop 对照截图完成。
>
> 一句话：Desktop 不再把 README 的安全 HTML 近似转换成 Viva Markdown，而是在文件预览
> 内容区使用 Viva 的系统 WebView 承载 Web UI 使用的同一份 `md2x --embed` 文档，使居中
> 布局、HTML 表格、SVG 徽章文字、图片尺寸、字号、间距和主题颜色都由同一渲染器决定。

## 1. 现状与证据

同一份仓库 `README.md`、同一台机器、同一版本、深色主题下，用真实窗口对比 cdx-desktop
0.16.19 与 cdx-web，差距是结构性的：

1. Web 顶部 `CDX`、说明、四枚 Shields 徽章和导航位于居中的阅读栏；Desktop 从小字号
   左对齐开始，正文占满预览区，没有阅读栏。
2. Web 的 Shields 徽章显示完整文字和颜色；Desktop 只剩几条彩色或灰色矩形，文字消失。
3. Web 保留 README 的 `width="100%"` 图片、HTML 双列表格、图标 22px 尺寸、`<sub>`
   图注和 `<br>`；Desktop 的表格和图片退化成顺序块，列宽、图片尺寸和图注层级丢失。
4. Web 的标题、段落、列表、行内代码、引用和代码块使用 md2x 的 GitHub 风格排版；
   Desktop 使用 Viva `markdown` 的近似字号、行高和块间距，与 Web 不一致。

原因已经定位：

- Web 文件预览在 `public/app.js` 先画基础 Markdown，再调用
  `GET /api/md2x/preview`；成功后用 sandbox iframe 承载完整的
  `md2x --embed` HTML，失败才停在基础渲染。md2x 自带完整 CSS、HTML/CSS 布局、
  SVG、表格、Mermaid 和主题规则，这是 Web 截图的真实来源。
- Desktop 的 `markdownFileView()` 仍走
  `mdfile.Convert → Viva markdown.View`。转换器会丢掉 `align`、图片宽高和 HTML
  表格布局，Viva Markdown 又只有固定的字号和块间距；SVG 经 `oksvg` 栅格化时不会画出
  依赖 `<text>` 的 Shields 徽章文字。这不是某个样式值不对，而是两套渲染器不同。
- 现有 `TestDesktopReadmePreviewLoadsAllLocalImages` 只证明 19 张图片进入了 bitmap
  缓存，不能证明阅读栏、徽章文字、表格列、图片尺寸或排版正确。
- Viva 0.7.2 已提供 `app.WebHost`、`app.WebView` 和
  `Canvas.NativeView`，可在一个 Viva 窗口内承载系统 WebKitGTK、WKWebView 或
  WebView2 页面。旧 spec 因当时只考虑 Viva `markdown` 而明确排除了 WebView 和完整
  HTML/CSS 布局；这个近似方案已被用户截图的真实差距否定。

## 2. 目标 / 非目标

**目标**

1. Markdown 文件预览成功路径使用 Web 的同一份 md2x HTML、同一版本、同一主题和相同的
   内容区宽度；不在 Desktop 重写 md2x 的 CSS 或重新解释 README 的 HTML。
2. README 的居中阅读栏、HTML 表格与列宽、图片 `width/height`、`<sub>/<sup>`、SVG
   徽章文字、图标尺寸和所有 md2x 支持的 Markdown/HTML 展示结构自然呈现，与 Web 不再
   存在结构性差异。
3. 标题、正文、列表、代码、引用、表格、链接、图片间距和深/浅主题颜色直接沿用
   md2x 与 `internal/kernel` 注入的 cdx 调色板，不新增第二份 Desktop 配色常量。
4. Markdown 预览区可滚动、可选中和复制，窗口缩放、分栏宽度变化、文件切换、源码/预览
   切换及主题切换后不空白、不裁切、不显示旧内容。
5. md2x 文档按不可信页面隔离：无持久化 Cookie/存储、无同源权限、无任意导航、无下载和
   弹窗；外部图片仍遵守 Desktop 已有的远程图片安全边界，WebView 自己不能直接访问
   任意网络地址。
6. WebView 或 md2x 不可用时保留现有基础预览作为可读兜底，并明确标识为降级预览；降级
   结果不能冒充视觉对齐。

**非目标**

- 不改聊天、思考、最终答复、命令过程、diff、源码预览或图片 lightbox 的渲染。
- 不用 Viva 控件重新实现 HTML/CSS 布局，也不继续扩充 `mdfile` 转换器来追平 README。
- 不修改 Web UI 的 md2x 协议、模板、主题变量或回退行为；Desktop 复用其已有接口和
  输出。只有 Web 与 Desktop 共同受益的 md2x 缺陷才另立 spec 修复。
- 不承诺 Chrome/Blink 与各平台系统 WebView 在字体抗锯齿、系统滚动条外观和次像素字体
  度量上逐像素相同。验收对象是内容栏、块顺序、列与图片几何、字号层级、间距、颜色、
  换行和交互；相同 CSS 下的系统字体栅格差异不算偏差。
- 不把 Markdown 预览变成通用浏览器，不新增地址栏、前进后退、历史、标签页或任意网页
  浏览能力。

本 spec 取代
`2026-12-31-desktop-markdown-readme-html-preview.md` 中“不引入 WebView、不还原
`align`/列宽/`width`/`sub`、只做内容与安全语义近似”的结论；旧 spec 的实现仍保留为
无法使用 WebView/md2x 时的降级路径。

## 3. 决策（Ruling）

- **Ruling 1：视觉对齐以同一 md2x 产物为唯一依据。** Desktop 通过现有
  `GET /api/md2x/preview` 取得与 Web 相同的完整 HTML，由 daemon 统一负责 md2x 版本、
  `--embed`、主题、缓存、超时和输出上限。UI 不在本地直接运行 md2x，也不复制模板 CSS。
- **Ruling 2：只替换 Markdown 文件预览的内容视口。** 会话标签、文件标题栏、源码切换、
  文件操作菜单和右栏仍是 Viva 原生控件。只有预览内容区声明一个系统
  `app.WebView` 的 `NativeView`；Viva 弹层在同一页面之上，文件操作菜单必须仍能盖住
  WebView 并接收点击。
- **Ruling 3：一个窗口只复用一张 Markdown WebView。** 同一时间只显示当前活动预览的
  页面。切换文件时重新加载，离开 Markdown 预览时不再声明该 `NativeView`；不按标签页
  累积 WebView。宽度或主题变化只作用于当前页。一次加载用 generation 标识，迟到的
  HTML/图片结果不能覆盖新文件。
- **Ruling 4：用受信包装页包住不可信的 md2x 文档。** WebView 主文档由应用自有的内存
  scheme 提供，只包含固定包装器和最小消息桥；md2x 输出放在
  `sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox"` 的子 iframe
  中，且**绝不添加 `allow-same-origin`**，与 Web 的现有边界一致。包装页只把经过 schema
  校验的消息交给 Viva，不透传原始 HTML。
- **Ruling 5：md2x 文档没有直接联网能力。** 文档响应使用 kernel 的
  `Md2xFrameCSP` 同等策略：内联样式与 md2x/Mermaid 运行所需的内联脚本可以运行，
  `connect-src 'none'`、`frame-src 'none'`、`object-src 'none'`、`form-action 'none'`；
  `img-src` 只允许 `data:`、`blob:` 和应用自有资源 scheme。md2x 已内嵌的本地图片继续
  使用 data URL；HTML 中残留的 http/https 图片在装载前改写成不可猜的资源令牌，由原生
  资源提供器异步调用现有安全远程图片接口。WebView 不直接请求远端地址。
- **Ruling 6：消息桥有会话 nonce，且所有动作重新验权。** nonce 只在受信包装页闭包中
  存在，sandbox 子文档读不到。没有正确 nonce 的 Viva 消息一律忽略；有正确 nonce 的
  `link` 也只接受“切换到当前工作区内已存在的 Markdown 文件”或“用系统浏览器打开
  http/https/mailto”，不能执行命令、隐藏 API、文件打开器或任意 URL。包装页使用
  `BridgeMainFrameOnly`，md2x 源文件里的脚本即使运行也拿不到应用桥、Cookie 或工作区数据。
- **Ruling 7：文档自己滚动。** Web 的 md2x iframe 固定在预览内容区并由 iframe 根文档
  滚动；Desktop 不把整篇文档交回 Viva `Scroll` 撑成巨大画布。WebView 填满内容区并处理
  滚轮、触控板和选择。预览区不额外减去滚动条 gutter，也不加 Viva 的 16px 内边距；
  md2x 自己的阅读栏宽度与内边距是唯一布局来源。
- **Ruling 8：主题沿用现有 md2x 消息，不维护 Desktop 临时色表。** 初始化时请求当前主题
  的 md2x HTML；切换主题时向当前文档发送 md2x 的 theme 消息，使其在已加载文档内切换。
  页面未就绪时用当前宿主面板底色占位，加载完成前不能闪白。颜色以 kernel 注入的 cdx
  token 和 md2x 输出为准。
- **Ruling 9：系统 WebView 是成功路径，Viva Markdown 是降级路径。** 系统引擎打开失败、
  md2x 返回不可用/超时/渲染失败，或安全改写无法完成时，退回现有 Viva Markdown 和图片
  管线，并在预览顶部用低干扰提示说明“系统 WebView 不可用，正在显示基础预览”。提示只
  在降级时出现，不改变成功路径的视觉。

## 4. 对齐后的行为

### 4.1 版式与内容

1. Desktop 的 WebView 边界等于 Web `.fp-view-body.has-md2x` 的内容边界：无额外 padding、
   无额外 max-width、无 Viva 自绘滚动条占位。阅读栏居中、最大宽度和块间距全部来自
   md2x。
2. 同一 README 中的顶部居中 hero、说明、四枚 Shields 徽章、导航、hero 截图、双列和
   混合列 HTML 表格、22px SVG 图标、`<sub>` 图注、`<br>`、长代码块和架构图保持与 Web
   相同的块顺序、列关系、图片比例和可见文字。徽章里的 SVG `<text>` 必须可读。
3. 标题字号与下边框、段落间距、列表缩进、引用、代码块圆角与高亮、表格边框和隔行底色、
   链接颜色等由 md2x 决定；不通过 Viva `markdown.Style` 再覆盖。
4. 图片按源码的 `width/height`、`max-width` 和比例布局；过宽图片缩到内容栏内，不把表格
   列撑出预览区。宽表格和宽代码块按 md2x 规则在自己的滚区内横向滚动。

### 4.2 交互

1. 文档内锚点在当前文档滚动；工作区内的 `.md/.markdown/.mdx/.dbml` 链接沿用 Web
   `md2xLinkTarget` 的路径解析，切换为 cdx 的对应预览标签；http/https/mailto 交给系统
   浏览器。越界路径、未知 scheme 和主文档跳转被取消。
2. 文本选择、复制、滚轮、触控板、键盘 PageUp/PageDown/Home/End 和调整窗口宽度均可用。
   文件操作菜单、右键菜单和源码/预览切换继续由 Viva 管理；WebView 不得挡住盖在其上的
   原生弹层。
3. 切到源码、切到其他文件、关闭预览标签、关闭右栏或切换会话时，旧 NativeView 立即不再
   声明；迟到加载不能重新显示。再从源码切回预览或从其他标签返回时重新显示并恢复内容。
4. 深色与浅色切换后正文、背景、边框、表格、代码、Mermaid 和图片周围底色同时更新，页面
   不重新闪白；重新打开文件时主题仍与 Desktop 当前主题一致。

### 4.3 图片与资源

1. md2x 内嵌的本地 WebP、PNG、JPEG、GIF、SVG 支持图、架构图与远程 Shields 徽章都按
   Web 的尺寸显示。SVG 用浏览器文本引擎绘制，不能再用 `oksvg` 丢字结果冒充成功。
2. http/https 图片由 Desktop 后端边界读取，复用已有协议、主机/IP、重定向、MIME、大小、
   超时、缓存和失败规则；页面只看到本机自有的资源 URL。读取失败显示 alt 或破图位置，
   不显示另一个无关图片，也不阻塞其余正文。
3. `data:` 图片允许在 sandbox 文档内显示；`javascript:`、`file:`、相对工作区逃逸和
   不支持的内容类型被拒绝。改写使用 HTML 解析与固定属性重建，不能靠正则改源码。
4. 图片缓存以规范化来源和当前文件 generation 为键；切换文件、主题或宽度不会重复下载
   同一已缓存资源，迟到结果不会越过已关闭的预览。

### 4.4 安全与隔离

1. App 自有的包装页和资源响应用显式 CSP 与 MIME；md2x 文档没有 `allow-same-origin`，
   不能读父包装页、Viva 页面、daemon Cookie 或工作区文件。页面使用 Ephemeral 存储，
   不持久化 Cookie、localStorage、IndexedDB 或缓存。
2. `Navigate` 默认拒绝主文档离开包装页；`NewWindow` 只把已校验的 http/https/mailto
   交给系统浏览器；`Download` 一律拒绝；`DownloadDestination` 不设置。无地址栏、历史
   和开发者入口暴露给用户。
3. 包装页到原生的每条消息都校验类型、长度、nonce 和参数；原生从当前文件路径重新计算
   并验证目标，不信任消息里自报的绝对路径、根目录或“已授权”标志。未知消息静默丢弃。
4. 外部资源桥在发出请求前执行与 `RemoteImage` 相同的 SSRF、重定向逐跳、MIME 和体积
   检查；禁止携带 daemon 凭据、Cookie、Authorization 或代理认证。CSP 的“不允许联网”
   不能代替这层检查。

### 4.5 降级

1. macOS 找不到 WKWebView、Windows 找不到 WebView2、Linux 缺可承载页面的 WebKitGTK，
   或安全页面无法创建时，不崩溃、不空白；当前已能显示的 Viva 基础预览接管内容，并显示
   降级提示。
2. md2x 缺失、版本不兼容、超时、输出超过 16MiB 或 HTML 改写失败同样降级。降级提示不
   覆盖文件标题栏和操作按钮，关闭提示或换文件后不残留。
3. 降级模式仍执行旧路径的本地/远程图片白名单、危险 HTML 过滤和代码块隔离，不因回退
   放宽安全边界。

## 5. 文件级改动（批准后）

| 文件 | 改动 |
| --- | --- |
| `desktop/app/backend.go`、`desktop/app/apptest/apptest.go` | Backend 增加 md2x 预览读取；测试 fake 记录 cwd/path/theme 并返回可控 HTML 或错误码 |
| `desktop/cdxclient/adapter.go` | 适配现有 `Client.Md2xPreview`，保留 success HTML、版本、warnings 与机器错误码；不新增 daemon API |
| `desktop/ui/mdpreview.go`（新） | 管理每窗口唯一 WebView 的打开/复用/关闭、generation、当前路径与主题、NativeView 边界、源码/标签切换和降级状态 |
| `desktop/ui/mdpreview_page.go`（新） | 固定包装页、md2x 子 iframe、CSP/响应头、nonce 桥、主题/链接消息 schema 与安全校验 |
| `desktop/ui/mdpreview_assets.go`（新） | 解析 md2x HTML，把外部 `<img>` 改写为自有资源令牌；异步取远程图片、缓存和失败回退，保持固定 DOM 与属性白名单 |
| `desktop/ui/rightpanel_view.go` | Markdown 预览不再调用 `mdfile.Convert` 和 Viva `markdown.View`；成功路径声明 NativeView，降级才调用旧实现；保留源码视图、文件操作菜单及弹层 |
| `desktop/ui/model.go`、`desktop/main.go` | 把 `app.WebHost` 接入窗口配置，并把窗口线程回调、重绘和关闭生命周期交给页面模型；不改变其他页面配置 |
| `desktop/ui/mdpreview_test.go`、`mdpreview_page_test.go`、`mdpreview_assets_test.go`（新） | 覆盖生命周期、消息桥、CSP、HTML 改写、导航/资源白名单、主题与降级（先红） |
| `desktop/ui/markdown_file_preview_test.go` | 保留旧 Viva 降级测试并改名/改断言为降级路径；新增成功路径必须创建 WebView 且不再走 Markdown 转换的失败测试 |

不修改 `public/**`、`internal/web/**`、`internal/kernel/md2x.go`、聊天 Markdown、源码
高亮、diff 或版本文件。Desktop 只消费现有 `/api/md2x/preview` 和
`RemoteImage` 能力；若实测发现 md2x 输出本身不是 Web 截图的原因，先停在调查并更新本
spec，不能用 Desktop CSS 补丁掩盖。

## 6. TDD 与测试计划（先写失败测试，再写最小实现）

**纯函数与适配层**

1. `Md2xPreview` 适配：cwd/path/theme 原样传入；成功保留 HTML/version/warnings；404、
   超时、`md2x_unavailable`、`render_failed`、非 HTML 响应映射为可识别错误，不得把错误
   JSON 当网页显示。
2. 包装页：md2x 文档始终位于无 `allow-same-origin` 的 sandbox iframe；响应 CSP 禁止
   `connect`、嵌套 frame、object、form 和外部 img；main 文档有 `BridgeMainFrameOnly`。
3. 桥：无/错 nonce 的消息丢弃；合法 `link` 只生成工作区内 Markdown 目标或安全的系统
   浏览器 URL；绝对路径伪造、`../` 越界、`file:`、`javascript:`、协议相对 URL、过长
   消息和未知 type 均被拒绝。原始脚本不能读取 nonce 或父页面 DOM。
4. 资源改写：README 中含 `width="100%"`、`<br>`、HTML 表格、`<sub>` 和 SVG 图片的
   节点在改写后保持标签、顺序和属性；本地 data 图片不重复下载；外部 `<img>` 变成不可猜
   令牌；HTML 注入、事件处理器、CSS `url()`、meta refresh 和畸形标签不会绕过 CSP。
5. 生命周期：一次只打开一个 Markdown WebView；源码/非 Markdown 标签不声明 NativeView；
   切文件使旧 generation 失效；主题切换只发消息不重开；关闭页面后所有回调无效。
6. 降级：引擎不可用、md2x 失败和资源改写失败分别回退 Viva 预览并出现一次降级提示；
   旧过滤测试继续通过；恢复可用资源后新打开的预览重新走成功路径。

**真实窗口视觉验收（不可用 headless 快照替代）**

1. 在同一台 macOS 机器、同一仓库提交、同一 md2x 版本下，用 Chrome 打开 cdx-web，用
   cdx-desktop 打开 cdx-desktop；两边窗口均为 1680×958，右栏预览内容区实际宽度调到
   相同值（从 Web `.fp-view-body` 与 Desktop NativeView 边界读取并记录），打开同一
   `README.md`。分别截取深色和浅色真实窗口图。
2. 逐项对照首屏和向下三屏：居中阅读栏左右边界、CDX/说明/导航排列、四枚徽章文字、
   hero 图片宽高、双列截图表格、22px 图标、`<sub>` 图注、标题/段落/列表/代码的字号与
   间距、宽表的横向滚动。允许系统字体栅格和系统滚动条单列差异；不允许居中、列数、块
   顺序、图片比例、徽章缺字或明显间距差。
3. 在相同窗口把预览区从 520px 拖到 1100px 再拖回，确认 md2x 按自身断点重排、没有横向
   整页溢出和文字裁切；切换浅/深色、源码/预览、两个 Markdown 文件和两个会话后复核。
4. 打开含 `http://127.0.0.1`、私网地址、重定向到私网、超大响应、坏 MIME 和伪造消息的
   安全样例，确认 WebView 不直接发请求、资源桥逐项拒绝、原生菜单和链接没有越过 Ruling
   5/6 的边界。

**回归**

- `cd desktop && go vet ./... && go test ./... && go tool viva vet`；
- 根模块 `go vet ./... && go test ./...`；`node --test public/*.test.mjs`；
- 构建 CLI、Desktop app 与 DMG，按仓库规范安装并校验版本；只提示用户手动重启，不自动
  重启 daemon。

## 7. 验收标准

1. 同一 README、同一内容区宽度和主题下，Desktop 成功路径实际显示的 md2x 版本与 Web
   一致；README 的居中阅读栏、徽章文字、HTML 表格列、图片尺寸、图标、图注、标题字号与
   块间距与 Web 没有结构性差异，真实窗口截图中不再出现彩色空条、全左对齐或表格退化。
2. 深/浅主题、窗口缩放、分栏拖动、源码/预览切换、文件/会话切换和分析图片加载后，内容
   始终完整且颜色正确；不闪白、不叠旧文件、不出现两套滚动条或右侧非法留白。
3. 文档内链接、工作区 Markdown 链接和外部链接按 4.2 工作；文件操作菜单、右键菜单等
   Viva 弹层能盖住 WebView 并正常点击；没有通用浏览器导航、下载或弹窗。
4. sandbox、Ephemeral、CSP、nonce 消息校验、导航/下载策略和远程图片桥通过单测与真实
   安全样例；恶意 README 不能访问 daemon、Cookie、工作区数据或原生能力。
5. WebView/md2x 不可用时仍可阅读并明确显示降级提示；成功路径不出现提示。聊天、源码、
   diff、图片预览和 Web UI 均不回归。
6. 上述 TDD、Desktop/根模块测试、静态检查、构建与本地安装通过；最终以真实 cdx-web 与
   cdx-desktop 窗口截图人工对照完成，不以图片数量、primitive 数量或自行改写的 CSS
   代替视觉验收。

## 8. 对旧 spec 的取代关系

本 spec 只取代 `2026-12-31-desktop-markdown-readme-html-preview.md` 中决定 Desktop
Markdown 文件预览“只能做内容近似、不能还原布局、不得使用 WebView”的部分。旧 spec 的
安全过滤、图片路径/格式/尺寸限制、代码块隔离和异步失败规则仍用于 4.5 的降级路径；
它记录的 `mdfile` 与 `oksvg` 实现不再作为成功路径，也不能再作为 README 视觉验收结果。
