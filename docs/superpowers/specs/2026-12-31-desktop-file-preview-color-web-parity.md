# Desktop 文件预览颜色对齐 Web UI

> 状态：**已批准 · 已实现** · 2026-12-31 · 分支 `refactor/kernel-viva`
> 验收记录：`cd desktop && go vet ./...` 通过，`go test ./...` 除既有无关失败
> `TestFILES01` 外全绿；根 `go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`
> （499 项）通过；已安装 `/usr/local/bin/cdx`（0.16.19）和
> `/Applications/cdx-desktop.app`（0.16.19），并生成 `desktop/dist/cdx-desktop.dmg`。
> 等待手动重启后做真窗口截图复核。
>
> 一句话：上一轮只对齐了语法 token 的色值，文件预览本身仍在使用 Desktop 的
> `Background` / `Foreground` / `Primary`，因此背景、行号、默认正文和选区在真窗口里
> 仍与 Web UI 不同；本轮补齐这些颜色，不改变已批准的 JSON token 语义。

## 1. 现状与证据

用同一份 `package.json`、同一守护进程，对 Chrome Web UI 与
`/Applications/cdx-desktop.app` 做浅色 / 深色真窗口截图对比，并对照
`public/style.css` 的文件预览与 CodeMirror 规则：

| 区域 | Desktop 当前 | Web 浅色 | Web 深色 |
| --- | --- | --- | --- |
| 预览面板、头部、Markdown / 图片区 | `Background` `#f7f7f8` / `#2d2d34` | `--panel` `#ffffff` | `--panel` `#33333b` |
| 普通源码区背景 | `Background` `#f7f7f8` / `#2d2d34` | `.CodeMirror` `#fbfcfd` | `--code-bg` `#35353d` |
| 行号 | `MutedForeground` `#71717a` / `#9b9ba4` | `--muted-2` `#a1a1aa` | `--muted-2` `#6b6b75` |
| 未命中的代码正文 | `Foreground` `#18181b` / `#ededef` | `--text-dim` `#3f3f46` | `--text-dim` `#c9c9cf` |
| 文本选区 | `Primary` `#2f6fed` / `#4f8cff` | `--select` `rgba(107,63,242,.18)` | `--select` `rgba(164,139,255,.28)` |

对应证据：

- `public/style.css`：
  - `.fp-pane-view { background: var(--panel); }`；
  - `.cm-host .CodeMirror { background: var(--code-bg); color: var(--text-dim); }`，
    浅色再覆盖为 `#fbfcfd`；
  - `.CodeMirror-linenumber { color: var(--muted-2); }`；
  - `.CodeMirror-selected { background: var(--select); }`。
- Desktop `desktop/ui/rightpanel_view.go` 的 `filePreviewView()` 把整个面板刷成
  `t.Background`；`sourceFileView()` 把行号拼进文本并用 `t.MutedForeground`，
  正文用 `t.Foreground`，选区用 `t.Primary`。
- 真窗口像素取样：Desktop 浅色源码区约 `#f7f7f8`、行号约 `#707179`；Web 浅色源码区
  约 `#fbfcfd`、行号约 `#a1a1aa`。深色同样分别落在 `#2d2d34` / `#9b9ba4` 与
  `#35353d` / `#6b6b75`。

这些区域正是上一份 spec
`2026-12-31-desktop-json-syntax-highlight-web-parity.md` 的 Ruling 5 明确排除的
“背景、行号、正文默认色、选区”。语法 token 色值已经对齐，本轮只补这部分。

## 2. 决策（Ruling）

- **Ruling 1：文件预览的内容面板使用 Web 的 `--panel`。** 头部、Markdown 预览、
  Markdown 加载 / 错误态、图片预览都使用 `#ffffff`（浅）/ `#33333b`（深），不再是
  App 的背景色。
- **Ruling 2：普通源码查看区单独使用 Web CodeMirror 的底色。** 浅色 `#fbfcfd`，
  深色 `#35353d`。行号列与正文处于同一个源码底色；不改 Web 的 `--code-bg` 规则。
  超大文件退化的纯文本兜底仍属于文件面板，使用 Ruling 1 的面板底色。
- **Ruling 3：行号使用 Web 的 `--muted-2`。** 浅色 `#a1a1aa`，深色 `#6b6b75`。
  不沿用 `MutedForeground`，也不引入新的独立调色板。
- **Ruling 4：源码未命中的正文使用 Web 的 `--text-dim`。** 浅色 `#3f3f46`，深色
  `#c9c9cf`；语法 token 命中后仍使用上一轮已批准的 `syntax.PaletteFor` 色值。
- **Ruling 5：源码文本选区使用现有 `Model.theme` 的 `Selection` token。**
  它已经等于 Web 的 `--select`；不再误用 `Primary`。
- **Ruling 6：保留上一轮 JSON 语义色。** key 仍是 `Property` 灰，字符串 value 是绿，
  结构标点仍是 `Punctuation` 灰。本轮不推翻上一份 spec 的 Ruling 2 / 3，也不把
  Web 因 CSS 顺序导致“key 实际显示成绿色”的结果复制到 Desktop。若之后决定按 Web
  的意外渲染结果逐像素复制，需要另改那份已批准契约。
- **Ruling 7：不改 Web UI / Web CSS、服务端、diff 配色或文件预览头部排版。**
  头部只修背景色；其 padding、字号等属于布局对齐，不在本轮颜色问题内。

## 3. 对齐后的行为

1. 浅色文件预览：头部 / Markdown / 图片面板为白色 `#ffffff`，普通源码区为
   `#fbfcfd`，行号 `#a1a1aa`，未命中正文 `#3f3f46`。
2. 深色文件预览：头部 / Markdown / 图片面板为 `#33333b`，普通源码区为 `#35353d`，
   行号 `#6b6b75`，未命中正文 `#c9c9cf`。
3. 源码文本选中后显示紫灰半透明选区，与 Web 的 `--select` 一致。
4. 切换浅 / 深主题后，上述区域立即使用对应色值；语法 token 色不变。
5. Markdown 源码模式与普通源码查看共用源码底色；Markdown 预览模式仍用面板底色。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/widgets.go` | 增加文件预览用的 Web token helper：`panelBg()`、`codeBg()`，分别返回浅 / 深两套 `--panel`、CodeMirror 底色 |
| `desktop/ui/rightpanel_view.go` | `filePreviewView()` 根背景改 `panelBg()`；普通源码滚动区改 `codeBg()`；行号改用 `muted2()`；正文改用 `textDim()`；选区改用 `theme.Selection` |
| `desktop/ui/rightpanel_test.go`（或新增相邻测试） | 先补失败测试，锁定浅 / 深 token 值及源码行号 / 正文 / 选区配置 |

## 5. 测试计划（TDD：先写失败测试，再实现）

1. 浅 / 深两套预览 helper 的 hex 值分别等于 Ruling 1–4 的表值；旧实现会返回
   `Background` / `MutedForeground` / `Foreground`，测试先红。
2. 普通 `.go` / `.json` 源码预览的渲染配置：行号颜色为 `muted2()`、默认正文为
   `textDim()`、选区为 `Selection`，并与源码底色分开断言。
3. 回归验证文件预览根仍使用面板色，源码滚动容器覆盖为源码底色；Markdown 预览和
   图片预览不误用源码底色。
4. 既有语法高亮、JSON token、文件标签、滚动条测试全部保持通过。

## 6. 验收标准

1. 真窗口打开同一份 `package.json`，在浅色与深色下逐项对照 Chrome Web UI：
   面板底色、源码底色、行号色、默认正文色、选区色一致。
2. 打开 `.go` / `.rs` 文件，确认未命中的正文和行号不再是 Desktop 的
   `Foreground` / `MutedForeground`。
3. Markdown 预览、Markdown 源码模式、图片预览各自使用正确底色。
4. `cd desktop && go vet ./... && go test ./...`、根
   `go vet ./... && go test ./...`、`node --test public/*.test.mjs` 通过（只允许既有
   无关失败 `TestFILES01`）。
5. 构建并安装 CLI、Desktop app 与 DMG；安装后提示手动重启，再以真实窗口截图复核。

## 7. 不做的事

- 不改上一份 spec 已批准的 JSON key / 标点语义色（Ruling 6）。
- 不改 Web UI / Web CSS / 服务端 / diff 配色（Ruling 7）。
- 不对齐文件预览头部的 padding、字号、gutter 分隔线或编辑器行高；这些是布局问题，
  若截图复核后仍有肉眼差异，另开 spec。
