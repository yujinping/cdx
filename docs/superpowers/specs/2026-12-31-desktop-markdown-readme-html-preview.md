# Desktop Markdown 文件预览支持 README 原始 HTML 安全子集

> 状态：**已批准 · 已实现（已构建安装，待手动重启验收）** · 2026-12-31 · 分支 `refactor/kernel-viva`
>
> 一句话：Desktop 当前把 Markdown 文件原文直接交给 Viva 的轻量 Markdown 组件，
> 它只认少量行内 HTML 标签，会丢掉 `<img>`、把 `<table>` 压成普通文本，也不支持
> `<sub>` 等展示标签；本轮只对本地 Markdown 文件预览增加与 Web 回退预览一致的
> 安全 HTML 子集，并接通工作区图片和表格显示。

## 1. 现状与证据

本仓库 `README.md` 使用了 GitHub README 常见写法：

- 顶层 `<div align="center">` 包住 Markdown 标题、说明和徽章；
- `<img src="docs/assets/readme/hero-workbench.webp" alt="…" width="100%">`；
- 多个 HTML `<table><tr><td width="50%">…</td></tr></table>`，单元格里有
  `<img>`、`<br>`、`<sub>`、`<b>`、`<code>` 和 `<p>/<ul>/<li>`；
- `docs/assets/readme/icons/*.svg` 和 `architecture.svg`；
- 顶部 Shields 徽章是外部图片链接。

Desktop 文件预览链路是
`desktop/ui/rightpanel_view.go` 的 `markdownFileView()` → `markdown.Style` →
Viva `markdown.View`：

- Viva `markdown` 只解释 `b/strong/i/em/s/s/code/kbd/br/pre` 等少量标签；
  `<img>` 是 void 标签，不会生成图片，也没有设置 `Style.Image` 回调；
- `<div>`、`<table>`、`<td>`、`<sub>` 等未知标签会被删掉，只留下文本，因此
  README 的表格会退化成一串普通段落，`<sub>` 的层级也消失；
- `markdown.Style` 支持 `Image func(destination string) (gfx.Bitmap, bool)`，
  但 `markdownFileView()` 当前没有设置它，所以 Markdown `![]()` 图片也不会加载；
- Desktop 的图片预览只解码标准库支持的 PNG / JPEG / GIF，README 的本地图片主要是
  WebP 和 SVG。

Web 端已经在
`docs/superpowers/specs/2026-12-15-cdx-markdown-raw-html-preview.md` 中为文件预览
定义了安全展示子集和本地图片解析规则；本项要让 Desktop 在原生自绘控件里达到相同的
**内容与安全语义**，而不是嵌入 WebView 或实现完整 HTML/CSS。

## 2. 目标 / 非目标

**目标**

1. 打开本仓库 `README.md` 时，HTML 标签作为展示结构生效，而不是消失或变成普通文本：
   图片可见、HTML 表格成为表格、`<br>` 换行、粗体/斜体/删除线/行内代码生效。
2. Markdown 原生图片 `![alt](dest)` 与 HTML `<img src>` 都通过同一套本地图片解析、
   白名单、异步加载和缓存显示；README 的本地 WebP / SVG 图片可以显示。
3. 只允许路径位于当前工作区内的本地图片；越界、协议 URL、查询串、fragment、非图片
   扩展名、外链和 `data:` / `javascript:` 等都不会发起请求，改为显示 alt 文本。
4. 危险标签和内容（`script`、`style`、`iframe`、`object`、`embed`、`form` 等）完全
   丢弃；属性中的事件处理器、`style`、`class`、`id`、`data-*` 不会进入渲染结果。
5. 只改 Markdown **文件预览**；聊天、思考、最终答复、命令过程、源码视图、diff 和
   Web UI 行为保持不变。
6. Markdown 代码块和行内代码里的 `<img>` / `<table>` 等保持源代码文字，不被转换。

**非目标**

- 不做任意 HTML、CSS、JavaScript、表单、iframe、video/audio 或内联 SVG 元素渲染。
- 不实现完整浏览器布局：`div align`、HTML 表格单元格的 `width`、`colspan`、
  `rowspan` 和 `<sub>/<sup>` 的基线下移不做像素级还原；标签去掉后内容必须保留。
- 不读取外部 URL 图片。顶部 Shields 徽章不联网，只显示 alt 文本；本地相对/绝对图片才
  读取工作区文件。
- 不改聊天 Markdown，不给聊天增加 HTML 白名单，不改 `/api/file`、`/api/image` 或
  服务端协议。
- 不引入 WebView，不把 Desktop 文件预览改成浏览器 iframe。

## 3. 方案取舍

### 采用：文件预览专用的安全 HTML → Markdown 规范化

在 Desktop 增加一个只用于文件预览的纯函数预处理层：用 HTML 解析器读取片段，按固定
白名单把允许的标签转换成 Viva Markdown 已经支持的 Markdown 文本和固定标签；图片
节点生成经过路径校验的 Markdown 图片，HTML 表格转换成 Markdown 管道表格。最终仍由
Viva `markdown.View` 排版。

优点：复用现有 Markdown 文本选择、链接、代码高亮、主题和布局；不会引入第二套排版
引擎；安全边界只看“规范化后产生了哪些固定 Markdown 结构”。代价是不能保留完整
HTML/CSS 布局，表格宽度和居中只能近似。

### 未采用：把 README 写进 WebView/iframe

需要启动/打包 Web 资源、CSP、滚动高度同步、主题同步和链接桥，等于在 Desktop 内复制
Web UI。用户当前要的是原生预览正确显示 README，不需要完整网页容器。

### 未采用：只修 `<img>` 正则

无法正确处理嵌套标签、属性引号、注释、代码块隔离和表格边界，也无法证明脚本/事件
属性不会泄漏。必须使用 HTML 解析器并按白名单重新生成固定结构。

## 4. 安全子集与转换规则

### 4.1 使用范围

只作用于 `markdownFileView()` 的预览分支。输入是 `/api/file` 返回的 Markdown 文件
全文，带有当前文件路径和已登记工作区根列表。聊天、模型答复和其它 Markdown 入口继续
使用现有 Viva 解析器，不经过本转换。

### 4.2 标签白名单

标签名和属性名大小写不敏感。只转换下列展示标签：

| 类别 | 标签 | Desktop 处理 |
| --- | --- | --- |
| 块排版 | `div`、`p`、`blockquote`、`h1`–`h6`、`hr` | 转成段落/引用/标题/分隔线；`div` 只保留内容 |
| 列表 | `ul`、`ol`、`li` | 转成 Markdown 列表 |
| 表格 | `table`、`thead`、`tbody`、`tfoot`、`tr`、`th`、`td` | 转成 Markdown 管道表格；单元格内部块用 `<br>` 分隔 |
| 行内 | `a`、`b`、`strong`、`i`、`em`、`s`、`del`、`code`、`br`、`img` | 转成固定 Markdown/已允许的行内标签 |
| 语义包一层 | `span`、`small`、`sub`、`sup`、`u` | 去掉标签，保留文本（不保证基线和下划线样式） |
| 原始文本 | `pre` | 转成 fenced code，内容不再当 HTML 解析 |

未列出的标签默认只保留其安全文本内容，不把原始标签输出。`script`、`style`、
`iframe`、`object`、`embed`、`form`、`input`、`button`、`link`、`meta`、`base`、
`template` 和自定义元素连同内容一起丢弃。HTML 注释丢弃。

### 4.3 属性与危险协议

属性必须按用途白名单读取，不能透传原始属性字符串：

- `img`：只读 `src`、`alt`；`width` / `height` 仅作为可忽略的布局提示。
- `a`：只读 `href`，只接受绝对 `http:` / `https:` / `mailto:`；其它地址只保留链接
  文本。
- `td` / `th`：可读 `align` 和正整数 `width`，但 Desktop 表格只做近似，不把它们写入
  任意样式。
- `div` / `p` / 标题：`align` 只接受 `left` / `center` / `right`，Desktop 可以忽略。

`class`、`id`、`style`、`srcset`、`name`、任何 `on*`、任何 `data-*` 和未知属性全部
忽略。属性值先 HTML 解码再按用途验证；生成的 Markdown 链接、图片和文本必须转义，
不能把属性中的 `)`、`]`、换行或标签边界注入 Markdown 结构。

### 4.4 图片解析

HTML `<img src>` 和 Markdown `![alt](destination)` 共用同一个解析器：

1. 以当前 Markdown 文件所在目录解析相对路径；允许工作区根内绝对路径；
2. 规范化 `./`、`../` 后必须仍在任一登记工作区根内；
3. 拒绝 `//`、任何 URL scheme、查询串、fragment 和空路径；
4. 扩展名只接受 Web 图片白名单：
   `png`、`jpg`、`jpeg`、`gif`、`webp`、`svg`、`ico`、`bmp`、`avif`；
5. 不合格图片不发出后端请求，不生成图片节点；有 `alt` 就显示纯文本 alt，否则忽略。

图片加载仍通过现有 `Backend.Image(ctx, absolutePath)`，不新增网络入口。外部 URL
图片（例如 Shields 徽章）保留 alt 文本，不请求远程地址。

### 4.5 表格与居中近似

HTML 表格转换成 Viva 支持的管道表格：首行作为表头，其余行作为数据行；每个单元格的
块内容按阅读顺序展开，并用 `<br>` 保留换行。`colspan` / `rowspan` 大于 1 时不强行
生成错列表格，改成顺序段落，确保内容不丢失。`width` 不保证逐列比例，只使用 Viva
表格的可用宽度；`div align="center"` 去掉容器后保留 Markdown 内容，不承诺居中。

### 4.6 Markdown 代码隔离

预处理必须识别并保护 Markdown 代码围栏与行内代码区间：

- 围栏内（含 ``` 和 ~~~）的 `<img>`、`<table>` 等原样作为代码文本；
- 行内代码 `` `<img src=x>` `` 保持代码内容和边界；
- 只有代码区间之外才做 HTML 标签转换。代码内容不能因为包含尖括号而触发图片请求。

## 5. 图片加载与缓存

1. 在 `markdownFileView()` 的 `markdown.Style.Image` 上接入文件预览专用回调；回调只
   接受已经通过 4.4 校验的绝对工作区路径，并按需从缓存返回 `gfx.Bitmap`。
2. 缓存 miss 时先以 `false` 返回，让图片按 alt 文本占位；后台 goroutine 调用
   `Backend.Image`，完成后在主线程把 bitmap 写入缓存、触发对应 Markdown 状态重新
   layout/重绘。同一路径已有请求时不重复发请求。
3. 解码支持 PNG、JPEG、GIF、WebP 和 SVG。WebP 使用纯 Go 解码；SVG 使用纯 Go
   光栅化器，并在解析前拒绝 `<script>`、`<foreignObject>`、事件属性和外部 `href` /
   图片引用。无效或格式不支持时回退为 alt 文本。
4. 解码前检查尺寸并限制最大边与像素总数，防止畸形图片占满内存；失败结果缓存为
   “不可显示”，不无限重试。关闭/切换当前文件时清理该文件的加载状态和失败状态。
5. bitmap 使用稳定 ID 和可递增 Version；图片加载、主题切换或重排后不能重复上传同一
   张像素数据。

## 6. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/mdfile/convert.go`（新） | 安全 HTML 解析、白名单、代码区间保护、HTML 到 Markdown 规范化、图片 src 回调 |
| `desktop/ui/mdfile/convert_test.go`（新） | README 片段、表格、图片、危险标签、协议、代码隔离单测（先红） |
| `desktop/ui/file_image.go`（新） | Markdown 文件图片路径解析、异步缓存、PNG/JPEG/GIF/WebP/SVG 解码与尺寸限制 |
| `desktop/ui/file_image_test.go`（新） | 路径越界、格式、缓存复用、失败回退和 bitmap ID 测试（先红） |
| `desktop/ui/rightpanel.go` | 在 panel 状态中增加当前 Markdown 文件的图片缓存和请求去重字段 |
| `desktop/ui/rightpanel_view.go` | `markdownFileView()` 先经 `mdfile` 规范化，设置 `Style.Image`，加载完成后重新 layout；源码切换保持原文 |
| `desktop/ui/rightpanel_test.go`（或相邻测试） | 用 headless driver 验证 README 片段显示表格、图片加载后出现 image primitive、聊天入口不受影响 |
| `desktop/go.mod`、`desktop/go.sum` | 增加 HTML 解析、WebP 解码和 SVG 光栅化依赖；不向根模块添加运行时依赖 |

不修改 `public/`、根 Go 模块、服务端接口、`desktop/ui/message.go` 的聊天 Markdown
入口或 diff 渲染。

## 7. 测试计划（TDD：先写失败测试，再实现）

**`desktop/ui/mdfile`**

1. README 样例中的 `<div align="center">…</div>` 去掉容器但保留内部 Markdown；
   `<br>` 变成换行；`<b>/<strong>/<i>/<em>/<s>/<code>` 产生对应 Viva 支持的格式。
2. `<img src="docs/assets/readme/hero-workbench.webp" alt="hero">` 经解析器变成固定
   Markdown 图片，并只把工作区内规范化路径交给图片回调；`width` / `height` 不进入
   Markdown 文本。
3. HTML 表格转成管道表格，保留行、单元格、`<br>` 和单元格内文字；`<sub>` 文本保留；
   `colspan` / `rowspan` 退化为顺序段落且内容完整。
4. `<script>`、`<style>`、`<iframe>`、`<form>`、`<svg>` 元素和注释不产生 Markdown；
   `onerror`、`onclick`、`style`、`class`、`id`、`data-*`、`javascript:` 不进入输出。
5. 围栏代码和行内代码中的 `<img>` / `<table>` 原样保留，不调用图片回调；普通文本中
   的 `<` 不误判成标签；畸形/未闭合标签不泄漏成可执行结构。
6. 外部图片、`data:`、`file:`、`//host/x.png`、查询串、fragment、越界 `../` 和非图片
   扩展名都不调用后端，alt 文本仍显示。

**`desktop/ui` 图片与渲染**

7. 路径解析：相对当前 Markdown 目录、工作区内绝对路径、`./` / `../` 成功；越界失败；
   大小写和扩展名按白名单判断。
8. 图片解码：PNG/JPEG/GIF/WebP/SVG 样本得到非空 bitmap 和原始尺寸；损坏数据、超限
   尺寸和不支持的扩展名失败，不崩溃；同路径缓存命中复用 bitmap，失败不重复请求。
9. 异步集成：fake `Backend.Image` 延迟返回时先显示 alt，返回后重绘并出现图片；同路径
   多行引用只请求一次；切换文件后旧请求结果不覆盖新预览。
10. headless driver 打开含 HTML 图片和表格的 README 片段，快照中出现表格文字和
    image primitive，不出现原始 `<table>` / `<img>` 文本；直接走聊天
    `markdownView()` 的同一段 HTML 仍保持原有转义/剥离行为。

**回归**

- `cd desktop && go vet ./... && go test ./...`（既有无关 `TestFILES01` 除外）；
- 根模块 `go vet ./... && go test ./...`；`node --test public/*.test.mjs`；
- 构建 CLI、Desktop app 与 DMG，安装后手动重启做 README 真窗口验收。

## 8. 验收标准

1. Desktop 打开本仓库 `README.md`：本地 hero 图片、表格内 WebP 图片、SVG 图标和架构图
   显示；HTML 表格成为可读表格；`<br>` 换行、粗体、斜体、删除线、行内代码生效；
   页面不出现原始 `<img>` / `<table>` / `<td>` 标签文本。
2. 顶部 Shields 外链图片不联网，显示 alt 文本或安全占位，不阻塞其余预览。
3. 危险 HTML 样例不产生图片请求、不显示脚本/样式/iframe，不触发事件处理器；图片越界
   不请求后端。Markdown 代码块中的尖括号保持代码文字。
4. 切换源码/预览、切换文件、调整右栏宽度和浅深主题后，表格、图片与文本仍正确；图片
   请求不重复、已解码 bitmap 不反复上传。
5. 聊天与模型答复中的原始 HTML 行为、源码视图和 Web UI 均不回归；测试、构建与安装
   通过。

## 9. 不做的事

- 不把任意 README 当成浏览器网页执行；不保留 `style` / `class` / 任意脚本或表单。
- 不覆盖完整 HTML/CSS 语义，尤其不保证 `align`、列宽、`colspan/rowspan`、`sub/sup`
  的像素级 Web 一致性。
- 不加载外部图片、不修改 Web UI 的 md2x/回退渲染、不改变聊天 Markdown。
