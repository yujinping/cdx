# cdx-desktop 切换 Markdown 预览时不闪白

> 状态：**已批准 · 已实现** · 2027-01-01
>
> 一句话：暗色桌面端在两个 Markdown 文件或同一文件的新旧预览之间切换时，预览区域必须
> 一直保持当前主题的完整画布，不能先闪出一帧白色系统默认底。

## 1. 现场与原因

cdx-desktop 用一个复用的系统 WebView 承载 Markdown。可信 wrapper 页面里还有一个承载 md2x
输出的 iframe。不同 Markdown 共用这棵树，只替换内部文档。

当前切换到另一份 Markdown 时，宿主先让 wrapper 执行 `clear`：

```text
iframe.src = "about:blank"
```

`about:blank` 是系统 WebView 新建的文档，它会先用自己的白色默认画布合成一帧。父页和
iframe 元素上的透明/深色背景不能可靠地覆盖子文档自己的第一帧；宿主虽然同时切到带主题
底色的加载占位，系统原生 WebView 的这帧仍可能在组合时露出，尤其只在暗色背景上明显。

这是第一层原因，但不是全部。宿主在开始加载下一份文档后还把 `docReady` 设回 false，于是
下一次 paint 不再声明同一个 NativeView。Viva 会把这个系统 WebView 从窗口卸下，等新文档
ready 后再挂回；卸下/挂回过程本身又会露出 WebKit 的默认浅色表面。即使 wrapper 内已经
有 loading，也救不到被卸下的原生视图。

另外，native WKWebView 的 macOS overlay 滚动条不会采用页面 CSS 的暗色，也不能通过 CSS
伪元素或 AppKit 的公开 `NSScrollView` 属性关闭；它在 Markdown 右缘绘制一条浅灰色滑块，
静态时也像一条白色竖边。两个问题必须同时处理：WebView 保持挂载，由 wrapper 内部的
loading 遮住文档切换；纵向滚动改由 wrapper 用 GPU 位移执行，原生 WKWebView 不再承担滚动，
macOS 平台层再用不接收鼠标、随主题变色的 3px 边缘覆盖残留系统指示器。

右抽屉开关还会走另一条白底路径：展开右栏时，Viva 已经把 Markdown NativeView 缩到会话列
宽度并画出文件树，但 WKWebView 的内部合成层会在下一帧暂时越过自身新 bounds，向右溢出到
刚腾出的右栏宽度。该溢出区域先露出 WebKit 的白色表面，随后才被新画布裁掉。高帧率抓取
确认白色矩形的纵向范围与 Markdown WebView 完全相同，横向范围正好是右栏宽度；它不是文件
树背景，也不是 `NSWindow.contentView`。因此根页面、文件树滚动区和原生窗口仍先铺当前
主题背景，而 WKWebView 自身必须把 layer 裁剪到 bounds，并用主题色作为 layer 背景；原生
loading 覆盖层仍要盖住整个 WKWebView，不只依赖 Web 文档或 Viva 占位层。

## 2. 目标行为

### 2.1 切换期间持续有且只有主题画布

- 在暗色主题下，从一个 Markdown 预览切到另一个 Markdown 预览，预览整个矩形区域从旧内容
  消失到新内容出现之间，始终使用当前文件预览面板的不透明底色。不能出现一帧白色、浅色
  或系统 WebView 默认背景。
- 旧文档必须先停止参与显示，然后才能移除或替换它的 URL；新文档必须在加载、应用主题并
  完成首帧合成后才能重新显示。不能通过“先清成白色空白页，再用上层遮罩盖住”实现。
- 可信 wrapper 一旦已经开始显示，切换文档时必须复用并保持同一个 NativeView 挂载，不能
  因为 `docReady` 暂时为 false 就撤下系统 WebView。只替换 wrapper 里的文档 iframe；由
  wrapper 内不透明的主题 loading 遮住旧内容和新文档首帧。首次进入、离开预览页和右栏
  重新挂载仍按现有 native view 生命周期处理。
- 原生 loading 是一个不接收鼠标的 AppKit 覆盖层，位于 WKWebView 之上，包含主题底色、
  spinner 和文案。它在新 WebView 首次挂载、文档切换、右栏缩放或重新挂载时立即可见，直到
  当前代 painted 后才隐藏；Viva 的占位层只能作为第二层保险，不能承担遮挡原生默认底。
- 一旦接受了一个需要重新加载的 Markdown，就必须在切换发生的同一帧显示现有的主题加载
  占位（面板底色、spinner 和“正在加载预览…”），不能只退成一块静止底色，也不能被仍挂载的
  旧 WebView 盖住。加载占位必须连续可见到新文档完成首帧，或明确进入基础预览。
- “旧内容立即消失”“立即出现 loading”“新内容首帧后出现”是一个连续顺序。标题已经切到
  新文件时，不能为了填满画面继续展示旧文件，也不能让预览区先空一帧再补上 loading。
- 不为 loading 设置最短展示时长。文档很快在新文档首帧前同时完成了 ready 与 painted 时，
  可以直接进入新内容；但只要能跨过一个可显示帧，用户就应该看到 loading，不能因为异步
  顺序或原生视图遮挡而跳过它。
- 浅色主题可以保持白色画布，但切换仍应遵循同样的显示/隐藏规则，避免从暗色切到浅色或
  快速切换时产生多余闪帧。
- macOS 原生 overlay 滚动条的滑块与轨道不能采用页面暗色时，纵向滚动由 wrapper 自己执行，
  系统 WebView 不再产生可滚动槽；滚轮、触控板和翻页键继续有效。平台层覆盖 WKWebView 无法
  关闭的残余系统指示器，不能让右侧留下浅色竖线。

### 2.2 显示门槛以真实首帧为准

- 宿主发送新文档后，新代 iframe 不立即参与显示。只有新代文档报告 ready 并报告 painted，
  才移除主题 loading。这里限制的是 wrapper 内的文档可见性，不是反复卸载已经挂载的
  NativeView。loading 是显示门槛的可见面，不只是后端状态位。
- `ready`、页面 load finished 或 iframe 的 load 事件只说明文档可访问，不等于新画布已经
  合成；它们不能单独成为显示许可。
- 被隐藏的旧 iframe 不能截获新文档的 ready/painted 消息。消息仍按当前 generation 和文档
  URL 绑定，新代完成前收到的旧代消息全部丢弃。
- 新文档渲染失败或超时，继续进入现有基础 Markdown 回退；回退切换也不能先经过白色 WebView
  帧。加载占位可以持续到回退内容实际可画。

### 2.3 快速切换与再次显示保持稳定

- A → B、B → C 或快速 A → B → C 时，每次切换都建立新 generation；只有最后一代可以显示。
  A/B 的迟到结果、load 或 painted 都不能把 B/A 的像素重新露在 C 标题下。
- 连续切换仍处于 loading 时，loading 表面必须连续留在原处并继续使用当前主题；generation
  更新可以重启或保留 spinner 动画，但该表面不能短暂消失、退回空背景或露出旧 WebView。
- 从 Markdown 预览切到源码再切回预览不要求清空或重新加载同一文档；现有复用能力保持不变。
  真正加载新文档或重新创建 WebView 时必须走同一套隐藏和首帧门槛。
- 右栏收起、重新挂载、窗口尺寸变化仍沿用现有 native view 重新显示保护，并继续要求新的
  painted 信号。本修复不能破坏那些场景已经覆盖暗色默认底色的行为。
- 右栏展开/收回时，根 Viva 画布和原生窗口底层始终是当前主题背景；文件树滚动区也显式
  使用主题卡片色。WKWebView 的 layer 必须裁剪到自身 bounds，缩放后的内部合成层不能越过
  新边界盖到右栏上，也不能先露出 AppKit/WebKit 默认白底。

### 2.4 不改变 Markdown 展示和沙箱

- md2x 文档本身仍使用 opaque origin 的 sandbox，不加入 `allow-same-origin`，不把可信
  nonce 暴露给 Markdown 或 iframe。
- 主题、图片、链接、锚点、滚动位置、加载超时和基础回退行为不变。切换文件可以按现有行为
  回到顶部，但不能为了隐藏闪帧保留旧文档的可见像素。
- 只改“何时显示承载文档的 WebView/iframe”，不修改 md2x HTML、Markdown 样式或系统
  WebView 的创建方式。

## 3. 接口与生命周期

继续使用现有 wrapper 与宿主的私有消息：

- `doc`：宿主把某一 generation 的文档 URL 交给 wrapper。wrapper 先保持文档不可见，加载它，
  但不向窗口暴露中间空白页。
- `clear`：宿主取消当前文档的显示资格。清空动作不得把可见 iframe 导航到任何新文档，
  尤其不得用 `about:blank` 充当占位画布。wrapper 立即显示主题 loading 并移除旧 iframe；
  已经挂载的 NativeView 保持不动，不能等待 Viva 下一次 repaint 才补上表面。
- `theme`：宿主传递主题和面板底色。文档隐藏或加载时也要记录最新主题；新文档真正显示时
  必须已经使用最新主题，不能先按旧/默认主题画一帧再跟随。
- `ready` / `painted`：保持“只有 painted 才允许显示”的现有契约。wrapper 必须能在文档被
  隐藏时继续接收 md2x 消息，但绝不能报告为当前可见文档已经 painted。

不新增 Go/Web API、环境变量或状态文件。wrapper 的固定 HTML/CSS 由桌面端现有
`mdWrapperDocument` 提供，首条样式仍在使用任何脚本之前给出不透明的当前面板底色，避免
WebView 首次创建时也露出默认白底。

## 4. 规则

### Ruling 1：空白文档也是文档，不能拿来清屏

清屏只能隐藏 wrapper 内的文档，应该露出可信 wrapper 自己的主题 loading 表面。把可见
iframe 指向空白文档会产生新的系统渲染结果，系统有权先显示它的默认背景；这条路径从根上
禁止。把整个 NativeView 卸下同样会产生新的系统默认表面，稳态预览里的文档切换不能这样做。

### Ruling 2：隐藏发生在移除旧 URL 之前

切换顺序必须是“保持 wrapper 挂载 → 显示 wrapper loading → 移除旧 iframe → 加载新
iframe → 等新首帧 → 隐藏 loading”。先导航再遮罩存在合成竞态，窗口管理器可能先呈现
WebView 的白色帧，不能作为实现方案。

### Ruling 3：首帧信号不可用加载完成代替

load finished 只代表请求结束。系统 WebView 和嵌套 md2x iframe 可能仍未合成当前主题像素。
继续要求现有 painted 握手，并让超时落入可见的基础回退，而不是提前放出默认画布。

### Ruling 4：修复清晰文档切换，不冻结旧画面

不能通过一直保留旧 Markdown、延迟更新标题或截屏做覆盖层来避免闪白。那样会让用户看到
错误文件，增加状态复杂度，也无法处理首次进入和快速切换。切换期间允许看到明确的加载
占位，但底色必须连续来自当前主题。

### Ruling 5：loading 是切换的一部分，不是失败后的补偿

只有加载失败才出现 loading 太晚。需要重新渲染 Markdown 时，loading 必须在接受新文件的
那一帧就可见，并一直作为“新内容尚不可信”的明确提示。保留 spinner 和文案也比只留一块
空底色更容易让用户知道切换正在进行。无最短时长规则：不为了展示动画故意阻塞本地已就绪的
内容，但不能在实际仍需等待时把它藏起来。

## 5. 验收标准

1. 暗色主题下已有 Markdown A 正常显示，切到 Markdown B：标题切换后 A 立即消失，B 首帧
   完成前同一帧出现主题 loading（底色、spinner 和“正在加载预览…”）；逐帧检查没有白色或
   系统默认浅色帧，没有 A 的残留，也没有“先空背景、下一帧才出现 loading”的中间帧。
2. 整个 A → B 切换中同一个 NativeView 始终挂载，`declared` 不回落到 0；B 的第一帧包含
   正确暗色背景、文字和主题后才隐藏 loading。仅有 load finished、ready 或 iframe load 时
   文档仍保持不可见。
3. 先切到源码再回同一预览，不重载文档且不闪；从 A 源码切到 B 预览时，B 走完整的隐藏与
   首帧门槛。
4. 快速 A → B → C，以及 B 尚未完成时立即切 C：A/B 的迟到 load、ready、painted 都不能让
   旧代显示在 C 标题下；B 的 loading 到 C 的 loading 保持连续，不闪回空背景，最终只出现
   C 或明确的加载/回退画面。
5. 新文档加载失败、md2x 不可用或 painted 超时：从主题占位直接进入基础 Markdown 回退，
   中间没有白色 WebView 帧。
6. 暗色下右栏收起再打开、窗口尺寸改变仍由主题占位覆盖重新挂载/缩放，只有新的 painted
   后才能显示；已有重新挂载回归继续通过。
7. 亮色和暗色之间切换后立即切换到另一个 Markdown，新文档的首个可见帧已经使用最新主题，
   不先显示另一主题背景。
8. 文档切换后的滚轮/触控板滚动、图片、链接、锚点、主题样式和基础回退与修改前一致；
   macOS 原生 overlay 滚动条不再在 Markdown 右缘画出浅色竖线，sandbox 仍无
   `allow-same-origin`。
9. 本地文档或 md2x 缓存使整个切换在一个渲染帧内完成时不强制等待动画；只要新首帧尚不可
   显示且已经跨过一帧，loading 就必须可见，不能因旧 NativeView 排在上层或状态更新漏
   repaint 而跳过。

## 6. 文件级改动

| 文件或包 | 改动 |
| --- | --- |
| `desktop/ui/mdpreview_page.go`、`mdpreview_page_test.go` | `clear` 不再把可见 iframe 导航到 `about:blank`；先显示 wrapper loading 再移除旧 iframe；wrapper 用 `translate3d` 自管纵向滚动；新文档保持隐藏，收到当前代 painted 后才隐藏 loading |
| `desktop/ui/mdpreview_assets.go`、`mdpreview_assets_test.go` | 嵌入文档禁止根滚动，并把 iframe 内的滚轮、翻页键和锚点滚动转发给 wrapper，保证只有 wrapper 一个纵向滚动容器 |
| `desktop/ui/mdpreview.go`、`mdpreview_test.go`、`mdpreview_paint_test.go` | 可信 wrapper 已显示时，文档切换和右栏缩放都保持同一 NativeView 挂载，不再因 `docReady=false` 卸载重挂；主题 loading 与 generation 对齐，快速切换、超时和回退不露出旧代或系统默认底，保留源码来回切同一文档的复用 |
| `desktop/platform/webview_scrollbars_darwin.{go,h,m}`、非 macOS 空实现 | WKWebView 透明化并把 layer 裁剪到自身 bounds、以主题色为 layer 底色，防止右栏缩放时内部合成层向右溢出；保留 AppKit 原生全尺寸 loading 覆盖、主题化 3px 右缘保护以及原生 scroller 清理；同时把窗口/contentView 底层设为当前主题背景，覆盖层不接收鼠标 |
| `desktop/ui/shell.go`、`rightpanel_view.go` 及测试 | 根页面和右栏文件树滚动区先铺主题背景；右栏缩放时原生窗口与 Viva 根画布都不会露出默认白底 |
| `desktop/ui/mdpreview_loading_ui_test.go` | 固定新文档切换第一帧就显示 spinner/文案、loading 位于旧 NativeView 之上、连续切换不断开、首帧后才撤下，并覆盖旧代消息与重新挂载不回归 |
| `desktop/e2e`（若原生 WebView 切帧可在现有 harness 观测） | 暗色真实窗口连续切 A→B→C，断言过程中不出现白色帧，最终展示末个文档；无法稳定逐帧捕获时保留为真窗口人工验收，不用固定 sleep 假装验证 |

不修改 Web 版 Markdown 预览、md2x 渲染结果、公开 API、主题 token、模型配置或 Markdown
文件本身；不增加依赖。
