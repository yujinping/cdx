# Desktop Markdown 预览加载占位、源码 HTML 高亮与简易编辑保存

> 状态：**已批准 · 已实现** · 2026-12-31 · 分支 `refactor/kernel-viva`
> 验收记录：根 `go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`（499 项）、
> `bash e2e/run-web.sh`（18 项）通过；`cd desktop && go vet ./... && go tool viva vet` 通过，
> `go test ./...` 全绿（既有无关失败 `TestFILES01`）。已安装 `/usr/local/bin/cdx`（0.16.19）、
> `/Applications/cdx-desktop.app`（0.16.19）并生成 `desktop/dist/cdx-desktop.dmg`。
> 第二轮反馈修复（加载态转圈、能力握手重启旧守护进程、权限箭头改用弱化色）后已重跑同一套
> 验证并重新构建安装两者；等待用户重开桌面应用后人工复核编辑器与首帧。
> 真实窗口首帧 / 编辑器确认待手动重启后复核。
> 一句话：打开 Markdown 预览时用当前主题的加载界面盖住尚未绘制的系统 WebView；源码视图识别
> Markdown 中的原生 HTML 标签，并升级为可直接编辑、校验冲突后保存文件的简易编辑器。

## 0. 反馈补记（2026-12-31 第一轮手动验收后）

1. **加载态改成转圈。** 用户认为三根静态骨架条效果不好，占位改为在面板正中显示
   Viva 16px `Spinner` 加“正在加载预览…”，底色仍为 `filePreviewColors().panel` 的不透明面。
2. **旧守护进程导致源码只读。** 桌面端更新后 `cdx start` 会直接复用升级前仍在跑的
   daemon；旧进程的 `GET /api/file` 没有 `revision`/`editable`，桌面端遂判为只读。
   修复：`/api/health` 增加 `capabilities`（当前含 `file.save`，常量
   `api.CapabilityFileSave`）；桌面启动时校验必需能力，缺项时用解析到的 `cdx`
   执行一次 `cdx restart` 再重连，仍缺则报错提示手动 `cdx restart`（不循环重启）。
   这是“重开桌面应用即生效”的契约，不是安装脚本自动重启守护进程。
3. **权限选择器箭头颜色。** 输入框「完全权限」把红色危险色传给了按钮，箭头也被染红；
   `pickerIconButton` 的 `ChevronDown` 改用 `m.muted2()`，与 Web `.dd-chev` 一致。

## 1. 现状与问题

1. **预览首帧会闪白。** `mdWrapperHTML` 把 `html`/`body`/`iframe` 背景设为
   `transparent`，系统 WebView 自身在页面首次合成前是白色。现有实现虽然等
   `docReady` 后才声明 `NativeView`，但声明、WebView 首次合成和主题消息在时间上仍有
   空档，所以 README 预览刚打开时先出现一帧白色。`ready` 只表示 md2x 文档报告就绪，
   不证明系统 WebView 已把主题底色合成到窗口。
2. **Markdown 源码不识别原生 HTML。** `syntax.highlighter.markdownLine` 只处理标题、
   引用和行内代码；README 顶层的 `<div align="center">`、`<img>`、`<table>` 等作为
   普通文本显示。同一内容在 `.html` 文件里却会走 `markupLine` 获得标签高亮。
3. **源码视图只能看，不能改。** `sourceFileView` 使用只读 `textview`，行号还是拼进
   文本的前缀。Desktop 目前没有任何保存文件的能力：`/api/file` 只有 GET，kernel 只有
   `ReadFileView`，Desktop `Backend` 也没有写入方法。

## 2. 目标 / 非目标

**目标**

1. 打开、切换或重新加载 Markdown 预览时不再出现白色空帧；无法保证系统 WebView 的
   首次合成时机时，用与当前深浅主题一致的不透明加载界面占位，直到文档确实画出一帧。
2. Markdown 源码中的原生 HTML 开闭标签、自闭合标签和 HTML 注释按现有 `.html` 源码的
   同一套颜色规则高亮；行内代码和 fenced code 中的示例文本不被误当成标签。
3. 普通文本和 Markdown 的源码视图可以直接输入、选择、撤销/重做、复制粘贴和保存。
   Markdown 保存后，下一次进入预览使用新内容；不要求新增 Markdown 工具栏或富文本编辑。
4. 保存只修改当前工作区内已存在、可无损按 UTF-8 读取的文本文件。路径穿越、符号链接
   逃逸、二进制、超大文件和外部并发修改都不能造成误写或静默覆盖。
5. 未保存内容、保存失败和冲突都明确可见，不因切文件、切预览或关闭标签而静默丢失。

**非目标**

- 不修改 Web UI 的 Markdown 源码/预览界面；Web 仍只读。新增写接口由 Desktop 使用，
  不改变 `public/**` 的行为。
- 不引入 Monaco、LSP、补全、多光标、搜索替换、工程级编辑、快捷键配置、自动保存、
  文件格式化或新建/删除文件。
- 不把预览加载态做成品牌启动页；它只在预览内容尚未绘制时短暂出现。
- 不改变 md2x 的 HTML/CSS、安全沙箱、远程图片策略、降级预览内容或文件操作菜单。
- 不保证系统 WebView 与 Chrome 的抗锯齿、滚动条或次像素字体完全一致。

## 3. 决策（Ruling）

- **Ruling 1：加载占位必须位于 WebView 之上，并沿用当前面板配色。** 预览区在文档
  未画完时声明一个不透明的 Viva 加载面，覆盖系统 `NativeView`，使用
  `filePreviewColors()` 的 panel、正文/弱化文字、边框和选中色；不新增白色或固定灰色
  常量。加载面显示低干扰骨架或进度标记以及“正在加载预览…”，且挡住底层 WebView 的
  交互。浅色主题使用浅色面板色，深色主题使用深色面板色；主题切换时占位本身立即换色。
- **Ruling 2：用“已绘制”而不是“已加载”关闭占位。** 受信包装页已有的 `ready` 继续表示
  md2x 文档就绪；新增一个只由包装页主 frame 发出的 `painted` 信号，它在子文档就绪、
  iframe 完成一次布局并跨过真实 frame 绘制时机后发送。原生收到有效的 `painted` 后，
  才在下一帧移除占位。仅收到 `ready`、`OnLoad`、HTML 返回或 `window.load` 都不能移除
  占位。包装页首次响应也必须直接带当前主题背景色，不能先输出透明的默认白页。
- **Ruling 3：占位只覆盖需要的状态，不给已完成的切换加闪烁。** 首次打开、切换文件、
  重新加载、从源码回到一个已失效的预览、以及 WebView 重建时显示占位。当前已成为可见
  预览且只是深浅主题变化时，继续向当前页发送主题消息，内容留在原位，不显示加载占位。
  从源码切回同一 generation 且已经绘制过的预览时直接恢复，不重复显示占位。打开失败、
  包装页超时或降级时不显示占位和空白 WebView，改为现有降级预览及提示。
- **Ruling 4：源码视图统一换成可编辑代码编辑器，退化文件保持只读。** 未退化文本文件
  使用 Viva `codeeditor`/`text.Editor`，内置行号、光标、选择、输入法、剪贴板、撤销重做、
  滚动和语法高亮；行号不再作为文本前缀。文件内容、光标和选择不得因普通重绘而重建。
  `FileViewState.Degraded`（当前阈值为 400000 字符或 15000 行）的文件仍使用只读纯文本
  视图并明确显示“文件过大，只读”。二进制、超过 2 MiB 或无法无损作为 UTF-8 文本读取的
  文件不可编辑，不能把替换字符写回磁盘。
- **Ruling 5：保存是显式动作，不做自动保存。** 编辑内容与加载基线一致时不是 dirty；
  有差异后标题栏显示“未保存”，保存按钮可用。文件标题栏提供“保存”和“放弃更改”，
  编辑区获得焦点时按 macOS `⌘S`、Windows/Linux `Ctrl+S` 也执行保存。保存期间显示
  “保存中…”并阻止重复提交；成功后保持同一个编辑器实例、光标和撤销栈，更新基线、
  revision 和文件大小，清除 dirty 并提示“已保存”。Markdown 下一次进入预览必须按保存
  后的内容重新取 md2x HTML，不能继续显示旧 generation 的页面。
- **Ruling 6：未保存内容不能静默丢失。** 切换文件、关闭当前文件标签或切到预览会在
  dirty 时被拦截，并就地提示“有未保存的更改”，要求先保存或经过确认后放弃。仅切换
  右栏的“变更/文件”等外层标签不销毁当前文件缓冲。放弃更改是显式且需再次确认的操作。
  保存失败、冲突或网络错误都保留编辑内容和 dirty 状态，不能退回已加载文本。
- **Ruling 7：保存使用 revision 做乐观并发校验。** 读取响应返回原始字节的 SHA-256
  revision；保存必须带上打开时收到的 revision。写入前重新解析路径、读取并计算当前
  revision；不一致返回 `409 file_conflict`，不写文件。冲突后编辑器内容原样保留，显示
  “文件已被外部修改”，只有用户确认“放弃并重新载入”才丢弃本地编辑并读取磁盘版本。
  文件被删除返回 404，同样不重建文件、不静默覆盖；权限错误和超限保留内容并显示原因。
- **Ruling 8：写接口不越过现有工作区与认证边界。** 使用同一认证中间件和工作区文件解析
  规则，只允许覆盖传入工作区根目录内已存在的普通文件；拒绝 `..`、绝对路径逃逸、符号
  链接逃逸、目录、缺失文件、NUL/无效 UTF-8 和超过 2 MiB 的内容。保存只创建目标目录内
  的临时文件，写完并保留原权限位后原子替换目标；失败清理临时文件，目标保持原内容。
  不提供新建文件、移动文件、改权限或写工作区外路径的能力。
- **Ruling 9：Markdown 的 HTML 高亮复用 HTML 词法规则。** `markdownLine` 在跳过行内
  代码和 fenced code 后，调用与 `.html` 相同的标签/注释扫描，不另建一份颜色表。开标签、
  闭标签、自闭合标签、属性所在完整标签和 `<!-- ... -->` 注释的颜色与 `.html` 一致；
  普通比较符、转义文本以及代码 span 中的 `<tag>` 不着色。高亮只产生显示 span，不能改变
  编辑器文本或保存结果。

## 4. 行为契约

### 4.1 预览加载态

1. README.md 首次进入预览时，面板底色先出现，中央显示当前主题的加载界面；在任何时刻
   都看不到白色 WebView 空帧或上一个文件的内容。
2. 文档画出第一帧并上报 `painted` 后占位消失，文字和图片区域可滚动、选择、点击；占位
   存在时点击落在占位上，不能激活下面的链接。
3. 从 A.md 切到 B.md 时保留相同的面板边界，不保留 A 的内容；B 未绘制前显示加载态。
   源码切换、右栏宽度变化、主题切换和窗口 resize 不重置当前编辑器或已完成的预览。
4. 包装页超时、md2x 拒绝、WebView 不可用或安全改写失败时，现有 Viva Markdown 降级
   预览接管，并显示原降级提示；迟到 `painted`/`ready` 不得把 WebView 重新露出来。

### 4.2 可编辑源码视图

1. Markdown 的“源码”模式以及非 Markdown 文本文件的源码区都可输入，初始文本与磁盘一致。
   Tab/Shift-Tab 缩进/反缩进，Enter 保持文件换行约定，UTF-8 中文和输入法组合输入不丢字、
   不跳光标。复制/粘贴、全选、撤销/重做可用。
2. 行号是编辑器 gutter，不属于源文本。复制时不带行号；保存字节也不带行号。语法高亮随
   输入更新，HTML 标签在高亮更新后仍保持正确颜色和位置。
3. 普通源码编辑器的位置和滚动在窗口重绘、主题切换、右栏宽度变化后保持；只有文件真正
   替换或重新载入时才换成新的文档。退化大文件继续有行号和只读文本，但不能输入。
4. 保存成功后不重建编辑器，光标、选择和撤销栈保留，dirty 归零。撤销回保存前内容时
   重新变为 dirty；再次保存发出当前完整文本，不做行级补丁。

### 4.3 保存与文件状态

1. `GET /api/file` 继续返回 `ok/path/size/text`，并增加：
   - `revision`：原始文件字节的 SHA-256 十六进制值；
   - `editable`：读取内容是否可无损作为 UTF-8 文本写回（存在 NUL、非法 UTF-8 时为
     false）。Desktop 还会结合 `Degraded` 决定是否启用编辑器。
2. 新增 `PUT /api/file`，请求体为 `{cwd, path, text, revision}`，响应与 GET 相同的新
   `FileViewResponse`。成功必须返回保存后重新计算的大小、文本和 revision。缺少 revision、
   缺少路径、超出内容和请求上限、非法文本、二进制、超大文件、目录或路径越界均不写文件。
   错误使用稳定的机器码，至少区分 `file_conflict`、`file_not_found`、`file_not_editable`、
   `file_too_large`、`path_outside_workspace` 和权限/IO 失败。
3. CRLF 文件在编辑器内按 LF 编辑，保存时恢复为 CRLF；LF 文件保持 LF；尾随换行是否
   存在原样保留。保存不能把 UTF-8 BOM 当作可见文本复制，若检测到 BOM 要么无损保留并
   正确编辑，要么将该文件标为只读；不能静默丢弃。
4. 目标权限位（含只读文件）不因保存改变。只读文件保存失败时保留内容并提示无权限，
   不会先截断或改权限。保存使用同目录临时文件替换，崩溃或失败不能留下半个目标文件。
5. 外部程序修改文件后，旧 revision 的保存返回冲突；用户选择重新载入前，磁盘上的外部
   修改不被覆盖。重复点击保存只产生一次请求；第一次失败后按钮恢复可用。

### 4.4 Markdown HTML 高亮

1. README 中的 `<div align="center">`、`</div>`、`<img ...>`、`<table>`、`<p>`、`<br>`、
   自闭合 SVG/HTML 标签和 HTML 注释与同主题 `.html` 文件使用同一颜色。
2. `` `<div>` `` 这样的行内代码、```html 围栏中的标签示例以及 `&lt;div&gt;` 不被当作
   原生 HTML 标签。一行多个标签逐个着色；未闭合标签只着色到行尾且不导致越界。
3. 标题、引用、行内代码和现有语言高亮的既有行为保持；高亮扫描只基于当前行，不引入
   新的后台解析或对保存文本的改写。

## 5. API 与内核契约

1. `internal/kernel.ReadFileView` 返回 `Revision` 和 `Editable`，revision 以读到的原始
   字节计算；是否加入可编辑标记不能改变现有读取大小和二进制拒绝规则。
2. 新增 `internal/kernel.WriteFileView`（或等价命名）：
   - 复用 `ResolveWorkspaceFile` 的工作区约束，并在写入前再次解析；
   - 校验 revision、普通文件、2 MiB 上限、有效 UTF-8、无 NUL、文本格式；
   - 以同目录临时文件写入、`Chmod` 保留原权限，原子替换并清理失败临时文件；
   - 返回与读取相同的 `FileView`，其中 revision 来自实际写入并重新读出的字节。
3. `PUT /api/file` 只做 HTTP 解析、鉴权、请求体限制和错误映射；路径、大小、冲突和原子写
   逻辑全部留在 `internal/kernel`。请求体硬上限必须大于 2 MiB 文本但不足以造成无界内存
   分配。错误响应使用 `failCode`，客户端按 code 而不是中文文案判断冲突。
4. Desktop `Backend` 增加保存方法，`cdxclient` 新增 `SaveFile`，测试 fake 可控制成功、
   冲突和失败；`app.State` 只保存 revision、基线、dirty/saving/error 纯状态，不导入 Viva，
   编辑器实例仍由 UI 持有。
5. Web UI 不增加编辑入口。现有 GET 响应新增字段保持向后兼容；`public/**` 不需要改动。

## 6. 文件级改动（批准后）

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/mdpreview.go`、`desktop/ui/mdpreview_page.go` | 跟踪 `painted`、generation 和占位可见性；包装页首次响应注入当前主题背景，在真实绘制后发 painted；控制 WebView/占位的层级、超时和清理 |
| `desktop/ui/rightpanel_view.go`、`desktop/ui/rightpanel.go`、`desktop/ui/model.go` | 绘制主题加载面；源码 mode 改用持久 `codeeditor`；标题栏 dirty/保存控件、保存快捷键、错误/冲突条和放弃确认；退化文件保留只读分支 |
| `desktop/app/panels.go`、`desktop/app/backend.go`、`desktop/app/apptest/apptest.go` | `FileViewState` 增加 revision、基线与保存状态；实现加载/编辑/保存/放弃/重载的状态转换和未保存保护；Backend 与 fake 增加保存 |
| `desktop/cdxclient/client.go`、`desktop/cdxclient/adapter.go` | 读取 revision，新增 `PUT /api/file` 保存并保留服务端错误码；补客户端请求/错误测试 |
| `internal/kernel/fileview.go`、`internal/kernel/fileview_test.go` | 读取 revision/editable；增加带 revision 校验、UTF-8/大小限制、权限保留、同目录临时文件原子替换的写函数及安全测试 |
| `internal/web/fileview.go`、`internal/web/server.go`、`internal/web/fileview_test.go` | 支持 `PUT /api/file`，限流/限体积、鉴权、状态码与稳定错误码；GET revision 兼容测试 |
| `api/wire.go`、`api/golden_test.go` | `FileViewResponse` 增加 revision/editable，增加保存请求结构和接口 golden |
| `desktop/ui/syntax/lexer.go`、`desktop/ui/syntax/lexer_test.go` | Markdown 复用 HTML 标签/注释扫描并跳过代码 span；覆盖 README 代表性标签和误判边界 |
| `desktop/ui/mdpreview_test.go`、`desktop/ui/source_editor_test.go`（新） | 先红：占位覆盖/绘制信号/主题/超时、编辑器输入与行号、dirty/save/冲突/未保存保护、保存后预览刷新 |

不修改 md2x 渲染器、远程图片桥、聊天 Markdown、diff、Web UI 或版本号。若实现时发现
`codeeditor` 无法可靠承载输入法或持久撤销栈，先停下来更新本 spec 并说明替代控件，不
能用可输入但丢内容的伪编辑区掩盖。

## 7. TDD 与测试计划（先写失败测试，再写最小实现）

### 7.1 加载占位

1. 文档尚未收到 `painted` 时，预览内容区必须有与深/浅主题 panel 同色的不透明占位和
   “正在加载预览…”；WebView 即使已声明也在它下面，不能把白底透出来。
2. 仅收到 `ready`、`OnLoad` 或切到同一已绘制 generation 不应错误改变占位；收到伪造、
   重复或过期 generation 的 `painted` 不移除当前占位。主题切换时占位颜色立即变化。
3. 文件切换和首次打开显示占位；已是当前预览的纯主题切换不显示闪烁；超时/失败后占位
   消失并显示降级预览，新文件可以重新走成功路径。
4. 包装页首次 HTML 不透明且带传入主题背景；painted 消息仍遵守 nonce 和主 frame 校验。

### 7.2 HTML 高亮

1. README 代表性的 `<div align="center">`、`</div>`、`<img ...>`、`<table>`、`<br>`、
   自闭合标签和 `<!-- -->` 在 Markdown 中得到与 `html` 语言相同的 span 颜色。
2. 行内代码、fenced code 示例、转义文本、普通 `<`/`>`、单行多标签、未闭合标签均正确；
   不产生越界 span，不改变原始文本。
3. 既有标题、引用、Markdown 行内代码和其他语言高亮测试继续通过；源码编辑器与只读
   textview 使用同一高亮结果。

### 7.3 编辑器与保存

1. 普通和 Markdown 源码使用可编辑 `codeeditor`，初始 value 精确等于文件内容；关闭
   read-only、行号由控件产生、复制/保存不带行号。中文输入、撤销重做、方向键和
   Tab/Shift-Tab 的输入回调不丢失或重复字符。
2. dirty 由编辑器内容与基线比较产生；保存按钮和 `⌘/Ctrl+S` 只在有变更时提交一次。
   保存成功不重建编辑器、不移光标、不清撤销栈，清 dirty 并刷新 revision/大小；保存失败
   （冲突、权限、超限、网络）保留所有文本和 dirty。
3. 保存的字节覆盖空文件、尾随换行、CRLF/LF、Unicode、含 HTML 的 Markdown；无 BOM 破坏。
   外部改动后的旧 revision 明确冲突，未确认重新载入前磁盘内容保持不变。
4. dirty 时切文件、关闭标签、切预览被拦截；保存或确认放弃后可继续。退化大文件和不可
   无损 UTF-8 读取的文件不可输入、不可保存。
5. Markdown 保存成功后再切预览会按新 revision 获取 md2x HTML，晚到的旧 HTML 不能覆盖新页。

### 7.4 kernel、HTTP 与契约

1. kernel：工作区内保存成功、路径穿越/绝对路径逃逸/符号链接逃逸拒绝、缺失文件不创建、
   目录/二进制/非法 UTF-8/超 2 MiB 拒绝、只读权限失败、权限位保留、临时文件失败清理、
   成功为原子替换、旧 revision 409 且原文件字节不变。
2. HTTP：GET 新字段和旧字段兼容；PUT 成功返回新 revision；缺参、认证失败、请求超限、
   冲突、缺失、不可编辑和越界分别映射稳定状态/code；成功和失败路径都不泄漏绝对路径给
   不相关响应。
3. Desktop client/fake：请求方法、路径、JSON 字段、错误 code 映射；状态机保存期间不
   重复提交、失败后可重试、放弃/重载只影响当前 buffer。

## 8. 验收与验证

1. 实现后先跑定向测试：`go test ./internal/kernel ./internal/web ./api`、
   `cd desktop && go test ./ui/... ./app/... ./cdxclient/...`。
2. 桌面必跑：`cd desktop && go vet ./... && go test ./... && go tool viva vet`；根仓库跑
   `go vet ./... && go test ./... && node --test public/*.test.mjs`。若已知的无关
   `TestFILES01` 仍失败，记录为既有问题，不通过改它来伪装本次通过。
3. 本次触及共享 HTTP 路由，再跑 `bash e2e/run-web.sh`，确认 Web 读预览行为未回退。
4. 真实窗口验收（macOS 深色和浅色各一次）：打开 README.md 预览，录屏或逐帧检查首帧没有
   白色空帧且加载态与主题一致；切 Markdown 文件、源码/预览和主题后无旧内容、无残留占位。
5. 在源码模式直接修改 README 的一段文字，确认 HTML 标签有高亮、中文能输入、行号不进入
   复制文本；用按钮和快捷键各保存一次，外部读取文件确认字节和换行不变、权限不变；从
   预览确认新文字生效。制造外部并发修改，确认保存被拒绝且编辑器内容不丢。
6. 按仓库“本地安装”规则构建并安装改动后的二进制，`cdx --version` 校验；提示用户手动
   重启 cdx，禁止自动重启。提交、推送、打 tag 和发布都必须等用户完成本地测试确认。
