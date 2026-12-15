# 规格：Markdown 文件回退预览支持安全原始 HTML

> 状态：**已批准并实现** · 2026-12-15 · 前端 `public/`
> 交接来源：`markdown-preview-html@codex` revision 1
> 用户选择：采用安全展示子集，不做任意 HTML 的沙箱预览
> 验收记录：`public/mdpreview.test.mjs` 21 例先红后绿；`node --test public/*.test.mjs`（214）通过；`go test ./...`、`go vet ./...`、`go build` 通过。headless Chrome 在 `MD2X_BIN` 指向不存在路径时实测 README 15 张图片、5 个表格、表格内滚动与图片尺寸约束，危险脚本/事件属性/越界图片均未激活；同一危险 HTML 在聊天中仍为转义文字，主题切换后图片保持加载。md2x 升级路径用协议桩验证 iframe bridge、640px 高度与无 `allow-same-origin` 的 sandbox；本机 md2x 1.8.10 缺少当前 `--embed` 协议参数，因此未作为成功路径实测。

**一句话：** 只在右栏的 Markdown 文件回退预览中，把一组无害的展示 HTML 标签保留为结构，并将工作区相对图片解析到 `/api/image`；聊天、思考、最终答复和其他模型 Markdown 继续转义原始 HTML。md2x 成功时仍升级为现有沙箱 iframe，行为不变。

---

## 0. 现状与证据

- 右栏打开 Markdown 文件时，`renderFileViewBody` 先用 `renderMarkdown(text)` 同步显示内容，再异步调用 `upgradeToMd2x`。md2x 成功后会整体替换为现有 sandbox iframe；未安装、预检失败或渲染失败时则停留在基础渲染。
- 基础渲染 `renderMarkdown` 会先转义输入，只输出一组固定 Markdown 标签。实测 README 中的 `<img ...>` 和 `<table>...</table>` 被输出为 `&lt;img ...&gt;` 等文字，所以问题发生在回退层，不是 md2x 的原始 HTML 能力。
- README 使用相对图片路径，例如 `docs/assets/readme/hero-workbench.webp`；还使用 `div align` 给 Markdown 内容居中。单纯放行 `img` 标签仍不能显示图片，因为该相对地址会按当前浏览器 URL 解析，而不是按 Markdown 文件所在目录解析。
- 父页面 CSP 只允许同源、`data:` 和 `blob:` 图片，不允许外部图片；图片接口已有 MIME 白名单与 `CSP: sandbox`。本项不需要改变后端。
- `renderMarkdown` 同时被助手回复、最终答复、协作报告、思考内容和过程文本使用。这些输入可能由模型或远端内容产生，不能因为文件预览需求而放宽其原始 HTML 边界。

本 spec 中的“可信文件预览”只表示用户主动打开本地工作区文件这一展示场景，不表示文件内容获准执行脚本、修改页面或访问宿主应用。安全边界是“可显示无害结构”，不是“允许任意 HTML”。

---

## 1. 目标 / 非目标

**目标**

1. md2x 不可用时的 Markdown 文件回退预览能显示一组安全展示 HTML，至少覆盖 `README.md` 使用的图片、表格、换行、上下标、粗体、行内代码和居中容器。
2. 原始 HTML 中的工作区相对图片按当前 Markdown 文件所在目录解析，经资格检查后改为 `/api/image?path=<工作区绝对路径>`；图片受现有大小、MIME 和 CSP 约束。
3. 安全 HTML 与现有基础 Markdown 子集可以同时使用；允许的容器标签中间仍按现有规则解析 Markdown，不要求实现新的 Markdown 语法。
4. 所有未放行标签、属性和 URL 都不能变成活动 DOM。脚本、事件处理器、内联样式、表单、内嵌页面、SVG 或自定义元素不能执行、加载或影响宿主样式。
5. 非文件预览继续调用现有 `renderMarkdown`，其输出与安全边界不变。
6. md2x 仍是成功路径：回退渲染先出现，md2x 预检成功后由现有逻辑替换为 sandbox iframe；不修改 md2x 的 URL、超时、缓存、CSP 或消息桥。

**非目标**

- 不支持任意 HTML、`style` 属性或标签、`class`、`id`、`data-*`、脚本、事件属性、表单、视频/音频、`iframe`、`object`、`embed`、`svg`、`math` 或自定义元素。
- 不支持外部、`data:`、`blob:` 或 `javascript:` 图片地址；外部图片仍由 md2x 成功路径负责，失败时不请求第三方资源。
- 不把基础渲染提升为完整 CommonMark / GitHub HTML 实现，不新增远程图片、脚注、HTML 实体全集、表格排序等能力。
- 不改聊天、助手回复、思考、最终答复、协作报告或模型产物的 HTML 规则；不给 `renderMarkdown` 增加“允许 HTML”开关。
- 不改 `/api/file`、`/api/image`、`/api/md2x/preview`、后端 CSP 或服务端依赖。
- 不为受阻断的图片显示独立错误卡片；保留替代文字即可，md2x 成功时会替换为完整预览。

---

## 2. 方案取舍

### 采用：按白名单解析并生成固定 HTML

为文件回退预览增加独立渲染入口。它只把明确识别且属性合法的白名单标签输出为 HTML；其他输入按纯文本转义。所有文本和属性值先转义，标签名、允许的属性名和链接行为由渲染器生成，不以“先塞进 DOM 再清理”为安全依据。

优点：继续使用宿主页面现有排版和主题；不增加 iframe 高度同步；浏览器无法接触到未放行标签；易于用纯函数单测覆盖。代价：需要维护一份明确且较小的 HTML 子集，不能承诺任意网页片段都可显示。

### 未采用：为回退预览再加一层 sandbox iframe

可隔离任意样式或脚本，但需要新的 HTML 路由、独立 CSP、高度桥、链接转发和主题同步，并重复 md2x 已经承担的成功路径。用户已选择安全展示子集，不需要为当前图片与表格需求扩大范围。

### 未采用：在现行字符串渲染后做正则替换

只特判 `img` / `table` 无法可靠处理大小写、引号、嵌套、属性编码和错误闭合，也难以证明不会漏过事件属性或危险协议。拒绝把安全依赖建立在正则清洗上。

---

## 3. 信任边界与渲染规则

### 3.1 使用范围

只有 `renderFileViewBody` 中 `isMarkdownFile(tab.path) && !tab.raw` 的同步回退分支使用新渲染入口。输入来自 `/api/file` 读到的文件全文，并携带当前文件路径和工作区根列表。

以下位置必须继续直接使用现有 `renderMarkdown`：聊天中的用户/助手消息、思考块、命令或过程文本、最终答复、协作报告、agent viewer、产物中的 Markdown，以及源码视图。测试必须验证同一段危险 HTML 在这些入口仍是文字。

### 3.2 允许的展示标签

标签按 HTML 的名称规则大小写不敏感，输出时统一为小写：

| 类别 | 标签 |
| --- | --- |
| 容器与排版 | `blockquote`、`div`、`figcaption`、`figure`、`h1`、`h2`、`h3`、`h4`、`h5`、`h6`、`hr`、`p`、`pre` |
| 列表 | `ol`、`ul`、`li` |
| 表格 | `table`、`thead`、`tbody`、`tfoot`、`tr`、`th`、`td` |
| 行内文本 | `a`、`b`、`br`、`code`、`del`、`em`、`i`、`img`、`s`、`small`、`span`、`strong`、`sub`、`sup`、`u` |

允许这些标签的起止形式；`br`、`hr`、`img` 也接受 `/>`。输出固定使用规范化的小写标签。闭合错误、跨越 Markdown 解析边界或不能安全归入上述结构的内容，不生成 HTML 标签，而按原文文字显示。

### 3.3 允许的属性

属性名也按大小写不敏感处理，未列出的属性一律丢弃。属性值统一做 HTML 转义。

| 标签 | 属性与约束 |
| --- | --- |
| `img` | `src`（必须是第 3.4 节认可的工作区本地图片）、`alt`、`title`、`width`、`height`；宽高只能是正整数或正整数加 `%`，不能是 CSS 表达式 |
| `td`、`th` | `align`（仅 `left` / `center` / `right`）、`colspan`、`rowspan`（正整数）、`width`（正整数或正整数加 `%`） |
| `div`、`p`、`h1`–`h6` | `align`（仅 `left` / `center` / `right`） |
| `a` | `href`（仅绝对 `http:`、`https:`、`mailto:`）、`title`；输出固定补 `target="_blank"`、`rel="noopener noreferrer"` |

不把 `class`、`id`、`style`、`name`、`srcset`、`form*`、任何 `on*`、任何 `data-*` 或未知属性输出到 HTML。允许标签上的危险属性只是被丢弃，标签本身仍可按其安全属性显示。

### 3.4 图片解析

`img src` 只接受从当前 Markdown 文件目录解析的相对路径，或已经位于任一登记工作区根内的绝对路径。解析前拒绝协议相对地址（`//`）、任何 URL scheme、查询串和 fragment；路径按目录语义规范化 `./`、`../` 后必须仍在某个工作区根内。扩展名必须在现有图片白名单内：`png`、`jpg`、`jpeg`、`gif`、`webp`、`svg`、`ico`、`bmp`、`avif`。

合格路径不直接用作 `<img src>`，而由调用方生成带应用前缀的 `/api/image?path=<URL 编码的绝对路径>`。不合格、越界、扩展名不支持或缺少 `src` 时，不创建 `<img>`，也不发起图片请求；若存在 `alt`，以纯文本显示替代文字。

### 3.5 未放行内容

- 未放行的标签及其内容按源文件文字显示，不能被浏览器解析成元素。特别是 `script`、`style`、`iframe`、`object`、`embed`、`svg`、`math`、`form`、`input`、`button`、`link`、`meta`、`base` 和自定义标签都不能成为 DOM。
- HTML 注释、文档类型和非标签文本以纯文本显示或丢弃，不能成为标记；不会生成注释节点。
- `javascript:`、`vbscript:`、`data:`、`file:` 和其他未允许协议不能写入 `href` 或 `src`。属性验证发生在转义和 DOM 插入之前。
- 原始 HTML 通过标签解析器处理，不能先赋给 `innerHTML` 后再用 DOM walker 清洗；安全保证必须来自“只生成已批准的节点和属性”。

### 3.6 与 Markdown 的组合

安全 HTML 不替换既有 Markdown 渲染。标签之外的正文继续使用现有标题、段落、列表、代码块、引用、链接和表格规则；允许的容器标签包围的内容仍可包含现有 Markdown 子集。原始 HTML 不新增 Markdown 解析语义，也不要求与 Markdown 共享完整的 CommonMark HTML-block 规则。

顶层原始 `<table>` 使用现有 `.table-wrap` 容器，使窄右栏中可在表格内部横向滚动而不扩大整个预览宽度。图片沿用 `.fp-file-md` 排版，并限制最大宽度为可用宽度；有显式宽高时保持比例，不因主题切换重排到面板外。

---

## 4. 前端结构与文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/mdpreview.js`（新） | 导出无 DOM 依赖的文件预览渲染入口与 URL/路径判定；使用固定标签和属性生成 HTML。可复用 `md.js` 中已有的文本与 Markdown 基础能力，但不能改变其默认转义行为 |
| `public/mdpreview.test.mjs`（新） | 白名单、属性、协议、路径、README 样例和聊天回归的单测 |
| `public/app.js` | 仅 Markdown 文件回退分支改用新入口，传入 `tab.path`、`workspaceRoots()` 和带应用前缀的图片 URL 生成器；md2x 升级和所有其他 `renderMarkdown` 调用不变 |
| `public/style.css` | 为 `.fp-file-md` 中的原始图片与顶层表格补响应式约束；不依赖输入里的 `class` / `style` |

不修改 `public/md.js` 的公开行为，不新增第三方运行时或构建依赖，不修改后端、md2x 或发版文件。

渲染入口必须把文本转义、标签识别、属性校验和图片路径转换放在同一个安全构建流程中。调用方不能拼接未经校验的原始 HTML；图片 URL 生成器只接收已经校验过的绝对工作区路径，并在返回前用现有 `withBase` 处理部署前缀。

---

## 5. 测试与验收

**前端单测（先写失败测试，再实现）**

1. README 样例中的原始 `<img>` 和 `<table>` 成为真实固定节点；相对图片路径被规范化并转换为 `/api/image?path=...`，表格保留行、列和允许的宽度/对齐属性。
2. `div align="center"` 的起止标签被保留，中间已有的 Markdown 标题、段落和列表仍按原规则渲染；不允许的 `align` 值被丢弃。
3. `onerror`、`onclick`、`style`、`class`、`id` 和 `data-*` 不进入输出；含危险值的 `href` / `src` 不生成可点击或可请求属性。
4. `script`、`style`、`iframe`、`form`、`svg` 和自定义标签的起止标记与内容只作为转义文字出现，不能生成对应节点。
5. `../` 越出工作区、绝对路径越界、协议相对地址、`file:` / `data:` / `javascript:`、查询串以及非图片扩展名都不会调用图片 URL 生成器；合法绝对路径与目录内 `./`、`../` 可以解析。
6. 大小写混合的标签和属性、无引号属性、单引号属性、属性值中的引号和尖括号、错误闭合标签都不能逃逸固定的输出结构。
7. `renderMarkdown('<img src=x onerror=...><script>...')` 的既有转义结果不变，确保聊天和模型内容不会走新入口。
8. 顶层表格生成一个 `.table-wrap`，嵌套在安全容器中的表格不被错误地分成多个包装；静态样式只作用于 `.fp-file-md`，不改变聊天区。

**浏览器验收**

通过 `MD2X_BIN` 指向不存在的文件并重启 cdx，强制停在回退预览后进行：

1. 打开本仓库 `README.md`：hero 图片及表格中的本地图片实际加载（元素存在且 `naturalWidth > 0`），至少一个原始表格可见，图片不超出右栏，表格横向溢出只在表格容器内滚动。
2. 打开含 `<img src=x onerror="window.__rawHtmlPwned=1">` 与 `<script>window.__rawHtmlPwned=2</script>` 的工作区 Markdown：页面显示文字或安全替代内容，不创建危险节点，`window.__rawHtmlPwned` 保持未定义，且不会请求 `x`。
3. 在聊天中发送同一段内容：仍显示为转义文字，不创建 `img` 或 `script` 节点，安全标记保持未定义。
4. 切到源码再回预览、切换文件、切换主题和调整右栏宽度后，图片与表格仍按上述规则显示；不存在安全 HTML 的内容继续按原基础 Markdown 渲染。
5. 恢复可用的 md2x 后，Markdown 文件仍能由原逻辑升级为 sandbox iframe；现有 md2x iframe 测试与主题、链接消息桥行为不回归。

**命令**

```bash
node --test public/*.test.mjs
go test ./...
go vet ./...
go build -o /tmp/cdx ./cmd/cdx
```

后端没有改动，但全量 Go 测试仍用于确认静态资源和现有接口未回归。浏览器验收必须强制关闭 md2x 后执行，否则成功路径会直接替换回退 DOM，无法证明本功能。

---

## 6. 已做裁定

1. **只做安全展示子集。** “可信”不授权执行；安全 HTML 只用于本地 Markdown 文件的同步回退层，不改变模型内容的威胁模型。
2. **复用宿主页面，不新增回退 iframe。** md2x iframe 已负责丰富渲染；额外 iframe 会增加高度、链接和主题协议，且偏离用户选择。
3. **白名单构建，不做后置正则清洗。** 所有输出都由已验证标签、已验证属性、转义文本和固定生成属性组成。
4. **图片只从工作区本地文件读取。** 保持现有 CSP 的同源图片边界，避免回退预览触发第三方请求，也避免本机任意文件被 Markdown 引用后显示。
5. **不提高 `renderMarkdown` 的权限。** 新入口只被文件预览调用；聊天、思考、答复和产物继续使用原函数，从结构上避免调用点漏改造成注入。
6. **md2x 不变。** 本项只修它失败时停留的基础视图；不得为了这个修复重写或降级已经通过的 md2x 原始 HTML 能力。

---

## 7. 实现结果

- 已按上述白名单安全边界实现并接入右栏 Markdown 文件回退分支；聊天、模型 Markdown、后端接口与 md2x 请求/缓存/iframe 实现均未修改。
- 本机 md2x 1.8.10 与仓库当前 `--embed` 协议参数不兼容，真实成功路径仍需安装匹配版本的 md2x 后复验；该环境问题不改变本次回退渲染功能和现有协议测试。
