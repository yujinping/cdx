# 规格：回复正文中的新增产物文件名 → 右栏预览链接

> 状态：已实现（0.9.8，commit 95926c7）· 2026-12-09 · 目标版本 cdx（右栏文件预览已合入）；本期只改前端
>
> 说明：需求原文里的「右栏文件数右键」按「右栏文件树右键」理解。

**一句话：** 本轮新建出来的文件，只要在 Codex 的回复正文里被提到，文件名就渲染成链接；点链接默认在 cdx 右栏预览，右栏不认识的类型则在链接后就地给出「打开方式」，弹层与右栏文件树右键完全同款。

---

## 1. 背景与现状（有据可查）

### 1.1 现在点一个文件名会发生什么

| 位置 | 现状 |
| --- | --- |
| `paintItem()` 的 `case 'agentMessage'` | `renderMarkdown()` 之后调用 `linkifyFileRefs(body)`，再做代码高亮 |
| `linkifyFileRefs()` | 只匹配 **`path:line`**（且扩展名在白名单里），生成 `a.fileref`，点击走 `openFileRef()` → `POST /api/open` → **外部编辑器** |
| 普通文件名（`report.html`、`docs/spec.md`，没有 `:line`） | **纯文本**，不可点；用户只能去右栏文件树里找 |
| `fileChange` 卡片 | 每行是 `details.file-row[data-path]`，右键调用 `fileMenuItems()`：添加到会话 / 打开文件 ▸（Zed / VS Code / Cursor / Finder / 系统默认）/ 在 Finder 中显示 |
| 右栏文件预览 | `openFileViewTab(absPath)` → `view:<abs>` 标签页；Markdown 渲染、图片直出、代码 CodeMirror、其余文本带行号兜底 |
| 右栏预览的限制 | `/api/file` 只允许工作区内、普通文件、≤2MB、非二进制；否则 400/404/413/415 |
| 路径来源 | app-server `fileChange` 的 `changes[].path`，可能是绝对路径也可能是相对 cwd；`imageGeneration` 另有 `savedPath`（历史 `saved_path`），图片查看是 `imageView` 但不属于本轮新增产物 |

### 1.2 问题

Codex 写完文件后，回答里最常见的写法就是「已生成 `docs/spec.md`、`report.html`」。
现在这些名字既不是链接，也不会打开右栏；用户要打开右栏、展开目录、找到文件、再单击，四步才能看到刚生成的东西。

### 1.3 已有可复用件

- 右栏打开：`openFileViewTab()` / `activateFpTab()` / `loadFileViewTab()`
- 右键菜单与打开方式：`fileMenuItems()`、`openerCatalog()`、`openCtxMenu()`、`openWith()`
- 文件类型判定：`IMAGE_EXTS`、`isMarkdownFile()`、`codeSpecFor()`、`fileSpec()`
- 文本挂链：`linkifyFileRefs()` 的 TreeWalker 模式可以照搬

**因此本期不需要改 Go 后端、不需要新增依赖。**

---

## 2. 目标 / 非目标

### 目标

1. 一轮对话里**新增**的产物文件，如果文件名出现在该轮 Codex 的最终回复正文里，渲染为链接。
2. 点链接**默认在 cdx 右栏打开**：右栏没开就打开，已有同路径标签就复用并激活。
3. 右栏**不认识的类型**（二进制、未知扩展名、工作区外、超大、已删除），链接后面有一个「打开方式」小按钮；点开是与右栏文件树右键**同一个菜单**（`fileMenuItems()`，含打开文件子菜单与 Finder）。
4. 右键产物链接，也弹同一个菜单。
5. live 推送与 `thread/read` 历史回放结果一致；反复渲染不产生嵌套链接、不重复插入按钮。
6. 不破坏现有 `path:line` 外链、代码块、Markdown 链接、复制/导出。

### 非目标（本期不做）

- 不在回复末尾自动追加「本轮产物」列表；只处理正文里已经出现的文件名。
- 不改 `path:line` 打开外部编辑器的既有语义（产物链接优先级更高，见 §5.4）。
- 不做右栏行号跳转（`path:line` 打开后停在文件顶部；行号定位列 P1）。
- 不新增 PDF / Office / 压缩包预览，不新增后端接口。
- 不把「修改已有文件」算作「新增产物」（默认只看 `add`，见 §13 待确认）。
- 不处理用户消息里的文件名，也不处理命令输出、diff、代码块里的文件名。

---

## 3. 定义与数据契约

### 3.1 什么是「本轮新增产物」

以 **turn** 为单位构建产物集合：

```
artifacts(turnId) = dedupeBy(absPath, [
  for item in items where item._turnId == turnId:
    if item.type == 'fileChange':
      for change in item.changes:
        if changeKind(change.kind).letter == 'A':   // 新增
          change.path
    if item.type == 'imageGeneration':
      item.savedPath || item.saved_path || item.path
])
```

规则：

- `changeKind()` 复用 `public/changes.js`：`add` / `added` → `A`；`delete` → 丢弃；`update` → 默认丢弃。
- `imageView` 是「查看已有图片」，不算新增产物；生成图片只认 `imageGeneration.savedPath`（兼容历史 `saved_path`）。
- 同一 turn 里先 `add` 后 `delete` 的路径**不进入**集合；先 `delete` 后 `add` 的进入。
- `fileChange` 还在 `inProgress` 时就可以收；最终回复通常在其后，页面刷新回放时按历史全量重建。
- 路径为空、含 `\0`、长度 > 4096 的条目直接跳过。
- 去重键是归一化后的绝对路径。

### 3.2 路径归一化

新增纯函数 `normalizeArtifactPath(raw, cwd)`：

1. 去掉 `file://` 前缀（兼容 `imageGeneration` 的 URL 形态），必要时 `decodeURIComponent`，失败保留原文。
2. Windows 盘符形态 `file:///C:/x` → `C:/x`。
3. 相对路径拼 `cwd`；`cwd` 为空则保留相对形态并标记 `outside: true`。
4. 词法折叠 `.` / `..`；不跟随符号链接（跟随由后端做）。
5. 产出：

```js
{ abs, rel, base, outside }
// abs:    '/Users/me/proj/docs/spec.md'
// rel:    'docs/spec.md'
// base:   'spec.md'
// outside: rel 以 '../' 开头或 abs 不在 cwd 下
```

`rel` 用 `/` 分隔，前端展示与 `「添加到会话」` 都用它。

### 3.3 右栏可预览判定

```js
previewKind(abs, ext):
  'image'     IMAGE_EXTS 命中（png/jpg/jpeg/gif/webp/svg/ico/bmp/avif）
  'markdown'  md/markdown/mdx
  'code'      codeSpecFor(abs) 命中
  'text'      txt/log/csv/tsv/ini/conf/env/properties/lock 等纯文本
  'unknown'   其余（pdf/zip/docx/xlsx/wasm/二进制/无扩展名且不在 NAME_SPECS）
```

- `previewable = previewKind !== 'unknown' && !outside`。
- `unknown` **不代表一定打不开**：未知扩展名的纯文本仍会走 `srcFallbackHtml` 纯文本兜底。这里把 `unknown` 视为「右栏不认识」，目的是提前给出「打开方式」，而不是阻止右栏尝试。
- 已知二进制扩展名（pdf、zip、7z、png 以外的图片容器、docx、xlsx、pptx、dmg、exe、wasm、so、dylib、class、jar、bin…）一律 `unknown`。
- 尺寸/二进制内容只有后端知道；这类误判由 §4.2 的点击失败兜底修正。

---

## 4. 交互设计

### 4.1 默认形态（可预览）

```text
Codex
已生成新的规格文档：
- `docs/spec.md`        ← 链接色 + 虚线（沿用 a.fileref 的视觉语言）
- `report.html`
```

- 元素：`<a class="artifact-ref" href="#" data-path="<abs>" data-rel="docs/spec.md" title="在右栏打开">docs/spec.md</a>`
- 视觉：链接色、无下划线、1px 虚线底边；hover 提亮；`cursor: pointer`；`focus-visible` 用现有焦点环 token。
- 不额外加图标：正文里的文件名首先应该像文件名，而不是按钮。
- 行内代码里的文件名：保留 `<code>` 外观，外层套链接（`a.artifact-ref > code`），点击行为一致。

### 4.2 点击链接

```
click a.artifact-ref
  ├─ state.cwd 为空            → toast「先在左侧选一个工作区」
  ├─ previewable                → openFileViewTab(abs)
  │     ├─ 右栏未开              → openFilePanel() 一起打开
  │     ├─ 已有 view:<abs> 标签  → 激活，不新建重复标签
  │     └─ 加载失败 413/415/404  → 右栏显示错误（带「打开方式」按钮）
  │                                + 链接后补出「打开方式」按钮 + toast 原因
  └─ unknown / outside          → 仍然 openFileViewTab(abs)（可能纯文本兜底）
                                  失败同上；链接后的「打开方式」已提前显示
```

- 一律 `preventDefault()`，不改变地址栏。
- 不弹 toast 表示成功：右栏标签本身就是反馈。
- 同一文件重复点击只聚焦已有标签。

### 4.3 未识别：链接后面的「打开方式」

```text
- `assets/demo.pdf` [打开方式]
- `/tmp/out/chart.png` [打开方式]
```

- 触发条件（任一）：
  1. `previewKind === 'unknown'`
  2. `outside === true`
  3. 该路径进入会话级 `unpreviewable` 集合（曾经 413/415/404）
- 元素：

```html
<button type="button" class="artifact-openwith" data-copy-skip
        data-path="<abs>" aria-haspopup="menu" aria-expanded="false"
        title="用其他应用打开">打开方式</button>
```

- 位置：紧跟在链接后同一个行内流里，`margin-left: 4px`，`vertical-align: baseline`。
- 视觉：11px 等宽小胶囊，边框 `var(--border)`，默认 `opacity: .72`，hover/focus 到 1；文字始终可见，不靠颜色传达含义。
- 点击：

```js
openCtxMenu(rect.left, rect.bottom + 4, fileMenuItems(abs))
```

  **必须复用 `fileMenuItems(abs)`**，与右栏文件树右键同一份数据、同一个 `openCtxMenu` 弹层：
  添加到会话 / 打开文件 ▸（当前默认应用 + 全部可用 opener 打勾）/ 在 Finder 中显示。
- 键盘：原生 `<button>`，Enter / Space 打开；菜单项本身是 `<button>`，Tab 可达；Esc 关闭（复用全局）。
- 打开后把 `aria-expanded` 置 `true`，`hideCtxMenu()` 时复位（或每次渲染重建，天然复位）。

### 4.4 右键链接

- `contextmenu` 落在 `a.artifact-ref` 上：`preventDefault()`，弹 `fileMenuItems(abs)`。
- 与文件树、`fileChange` 卡片行为对齐；`fileMenuItems` 里的「添加到会话」继续写 `@rel`。

### 4.5 右栏错误页

`renderFileViewBody()` / `loadFileViewTab()` 的错误态从纯文本升级为：

```html
<div class="fp-empty">
  二进制文件无法预览
  <button type="button" class="artifact-openwith" data-copy-skip data-path="<abs>">打开方式</button>
</div>
```

- 错误码映射：415「二进制文件无法预览」、413「文件超过 2MB，请用编辑器打开」、404「文件不存在」、400「只能查看工作区内的文件」。
- 该按钮与正文里的「打开方式」走同一个处理函数，菜单同款。
- 右栏错误页只对 `kind === 'view'` 的标签生效；diff 标签不改。

### 4.6 状态图

```
artifact link
  ├─ previewable ──click──▶ right pane view tab
  │                  └─ 413/415/404 ──▶ unpreviewable.add(path)
  │                                      + inline「打开方式」+ 错误页按钮
  ├─ unknown / outside ──click──▶ right pane（尝试）
  │                        └─ 失败 ──▶ 同上
  └─ any ──right-click──▶ fileMenuItems(abs)
                「打开方式」chip ──click──▶ fileMenuItems(abs)
```

---

## 5. 文本识别规则

### 5.1 候选词（每轮产物集合）

对每个产物生成候选，长的优先：

1. 绝对路径：`/Users/me/proj/docs/spec.md`
2. 相对路径：`docs/spec.md`
3. `./` 前缀：`./docs/spec.md`
4. 唯一 basename：`spec.md`（仅当本轮产物里该 basename 只出现一次）
5. 无扩展名文件（`Makefile`、`Dockerfile`）用文件名本身，规则同 basename

- 若两个产物 basename 相同（`a/index.ts`、`b/index.ts`），**不生成 basename 候选**，只认路径级候选，避免链错文件。
- 候选按普通字符串处理（`indexOf` 扫描），不拼进正则；若实现改用正则，必须先转义元字符。大小写按原样匹配（macOS 大小写不敏感带来的歧义由「不匹配就不链」兜底）。

### 5.2 遍历范围

对 `msg-body` 做一次 `TreeWalker(SHOW_TEXT)`，跳过：

- `pre`（围栏代码块、命令输出）
- `a`（已有 Markdown 链接、已有 `fileref`）
- `button`、`.artifact-openwith`
- `.code-block-inner`（渲染后的代码块）
- `.diff` / `.cmd-card`

**不跳过行内 `code`**：Agent 最常见的写法就是 `` `spec.md` ``。但行内 `code` 只有在 **整个 code 文本（trim 后）等于候选词 + 可选 `:line`** 时才替换；代码片段里顺带提到的文件名不动。

### 5.3 匹配与替换

- 边界：候选前后不能是 `[\w./@-]`。中文标点、空白、括号、引号都算边界，因此「已生成`spec.md`文件」也能命中。
- 最长优先、互不重叠：同一位置先试绝对路径，再相对路径，最后 basename。
- `:line`：若候选后紧跟 `:\d{1,6}`，把整段（含 `:line`）作为链接文本；`data-line` 记下行号（本期右栏不跳行，P1 用）。
- 一个文件在正文里出现多次，每处都挂链。
- 纯文本节点用 `DocumentFragment` 重建，不拼 `innerHTML`；行内 code 用 `document.createElement('a')` 包住原 `<code>`。
- 已渲染过则跳过（`closest('a.artifact-ref')` 或 `dataset.artifact`），保证重复调用幂等。

### 5.4 与现有 `path:line` 的关系

执行顺序：**先 `linkifyArtifacts()`，再 `linkifyFileRefs()`**。

- 产物命中后已经包在 `<a>` 里，`linkifyFileRefs` 的 walker 会跳过 `a`，不会出现嵌套链接。
- 非产物的 `path:line` 继续走外部编辑器，行为不变。
- 若希望「产物 + 行号」也默认右栏：已满足（产物优先），只是不跳行。

### 5.5 只作用于最终回复

- `agentMessage.phase === 'commentary'` 的中间播报不挂产物链（避免刷屏和半成品链接）。
- `phase === null` / `final_answer` 正常挂链。
- 流式过程中不挂链（`body.textContent` 快路径），消息完成后的 `renderMarkdown` 阶段统一挂。

---

## 6. 降级矩阵

| 场景 | 链接 | 默认点击 | 「打开方式」 |
| --- | --- | --- | --- |
| 本轮新增 md / 图片 / 已知代码 / 纯文本，工作区内 | 有 | 右栏预览 | 无 |
| 未知扩展名（pdf/docx/zip/bin…） | 有 | 右栏尝试（多半 415） | **提前显示** |
| 工作区外路径 | 有 | 右栏 400 | **提前显示** |
| 已知文本但 >2MB / 含二进制内容 | 有 | 右栏 413/415 | 点击失败后补出 |
| 文件在 turn 内被删除 | 无（不进产物集合） | — | — |
| 文件生成后又被删除，消息先渲染 | 有 | 右栏 404 | 点击失败后补出 |
| basename 重名 | 只认路径级提及 | 同左 | 同左 |
| 历史会话回放（旧 thread） | 与 live 一致 | 右栏预览 | 同上 |
| 无 `state.cwd`（欢迎页） | 有（历史消息） | toast 提示选工作区 | 有 |
| `.md` 里的文件名写在围栏代码块 | 不挂链 | — | — |
| 行内代码整段就是文件名 | 挂链，保留 code 外观 | 右栏预览 | 按类型 |

---

## 7. 数据流与实现落点

```
fileChange / imageGeneration item
  └─ upsertItem(raw, {turnId})
       ├─ merged._turnId = turnId        // 新增：live 也要存
       └─ scheduleArtifacts(turnId)      // 失效该 turn 的产物缓存

agentMessage 完成
  └─ paintItem()
       └─ renderMarkdown(text)
            ├─ linkifyArtifacts(body, it)   // 新增，先跑
            ├─ linkifyFileRefs(body)        // 原有
            └─ highlightRenderedCode(body)
```

| 文件 / 函数 | 改动 |
| --- | --- |
| `public/artifacts.js`（新增，纯函数） | `normalizeArtifactPath`、`collectArtifacts`、`previewKindOf`、`artifactCandidates`、`findArtifactSpans` |
| `public/artifacts.test.mjs`（新增） | `node --test` 单测，覆盖 §11.1 |
| `app.js: upsertItem()` | 稳定保存 `_turnId`（live 与回放一致，且在首次 paint 前生效） |
| `app.js: paintItem() case 'agentMessage'` | 最终回复渲染时调用 `linkifyArtifacts()` |
| `app.js: linkifyArtifacts()`（新增） | TreeWalker + 行内 code 特判 + 创建 `a.artifact-ref` |
| `app.js: openArtifact()/openArtifactMenu()`（新增） | 右栏打开、失败标记、弹 `fileMenuItems()` |
| `app.js: loadFileViewTab()/renderFileViewBody()` | 错误态带「打开方式」；失败回调 `markUnpreviewable(path)` |
| `app.js: 事件委托` | `click a.artifact-ref`、`click .artifact-openwith`、`contextmenu a.artifact-ref` |
| `app.js: copy-msg` | 复制前克隆并移除 `[data-copy-skip]`（「打开方式」按钮），避免复制文本里混入按钮字 |
| `app.js: relToRoot()/fileMenuItems()` | `fp.root` 为空时回退 `state.cwd`，保证「添加到会话」写相对路径 |
| `style.css` | `.artifact-ref`、`a.artifact-ref > code`、`.artifact-openwith`、light 主题、focus-visible |
| `index.html` | 不改（链接和按钮动态生成） |
| `internal/**` | **不改** |

产物缓存：

```js
const artifactCache = new Map();     // turnId -> { version, list, byBase, byPath }
state.artifactVersion = 0;           // fileChange/imageGeneration 更新时 ++
```

- `collectArtifacts()` 入参是纯数据（items 数组 + turnId），便于单测。
- 渲染时按 `it._turnId` 取；缺失时退回 `state.turnId`（仅 live 当前轮）。

---

## 8. 历史回放、流式与幂等

- **回放**：`rebuildFromThread()` 已按 turn 调 `upsertItem(item, { turnId: turn.id })`；本期把 `turnId` 真正写进 item（`_turnId`），保证 `paintItem` 首次执行时就能拿到产物集合。
- **live**：`fileChange` 可能晚于最终回答完成；`upsertItem` 收到 fileChange 时递增版本，并调用 `relinkTurnArtifacts(turnId)`：对该 turn 已完成的 `agentMessage` 重新 `renderMarkdown + linkify`（复用已有 `_text` 缓存判断，避免无谓重排）。
- **删除/改名**：同 turn 后续 change 覆盖前面的 add 时，重新计算集合；已挂的链接随 `relinkTurnArtifacts` 重建而消失。
- **幂等**：所有重渲染走 `body.innerHTML = renderMarkdown(text)`，天然清掉旧链接；`linkifyArtifacts` 自身也跳过已链接节点，重复调用不会嵌套。
- **刷新页面**：历史 items 的路径形态与会话状态无关，只依赖 `state.cwd`；工作区被移动导致路径失效时按 §6 降级。

---

## 9. 性能与无障碍

- 每轮产物通常 < 30 个；候选 < 100 条；一次 TreeWalker 遍历正文文本节点即可，复杂度与消息长度线性相关。
- 候选按长度降序，匹配用 `indexOf` 扫描而非一个巨型正则，避免回溯。
- 产物集合按 turn 缓存，`fileChange` 更新才失效。
- `linkifyArtifacts` 只在消息完成时跑一次；流式阶段不跑。
- 无障碍：
  - 链接是原生 `<a href="#">`，Enter 可触发；`title` 与 `aria-label` 说明「在右栏打开」。
  - 「打开方式」是原生 `<button aria-haspopup="menu">`，不靠颜色传达状态。
  - 菜单弹层复用现有 `openCtxMenu`，至少保证 Tab / Esc；方向键导航若现有菜单没有，本期不扩（记录在 P2）。
  - 焦点环沿用现有 token，light/dark 都可辨。

---

## 10. 安全

- 路径来自 app-server，但仍按不可信输入处理：
  - 展示文本一律 `textContent`，属性一律 `setAttribute`，绝不把路径拼进 `innerHTML`。
  - 拒绝含 `\0`、超长、空路径。
  - `href="#"`，不使用 `file://` 或 `javascript:`。
- 右栏读取仍由 `/api/file` 的工作区边界与 2MB/二进制限制兜底。
- 外部打开仍由 `/api/open` 的 opener 白名单兜底，前端不能传任意命令。
- 不新增网络请求、不读取工作区外内容。

---

## 11. 测试与验收

### 11.1 单元测试（`public/artifacts.test.mjs`）

1. `collectArtifacts`：只收 `add`，丢弃 `update` / `delete`；同 turn 先 add 后 delete 丢弃。
2. 路径：相对路径拼 cwd；绝对路径保留；`file://` 与 URL 编码解码；`..` 折叠与 `outside` 标记。
3. basename：唯一时生成候选；重名时不生成。
4. 边界：`spec.md` 不匹配 `myspec.md`、`spec.md.bak`、`old/spec.md`（basename 候选）。
5. `:line`：捕获行号，链接文本为 `spec.md:12`。
6. `previewKindOf`：md / png / ts / pdf / 无扩展名 / Makefile 分类正确。
7. 候选最长优先：`docs/spec.md` 优先于 `spec.md`，互不重叠。
8. 中文边界：「已生成`spec.md`文件」命中。

### 11.2 手工验收

1. 让 Codex 新建 `docs/demo.md` 并在回复里写 `` `docs/demo.md` `` → 链接出现，点击右栏渲染 Markdown。
2. 同一回复只写 `demo.md`（本轮唯一） → 也能链到正确文件。
3. 新建 `out/demo.pdf` → 链接后有「打开方式」；点开菜单与文件树右键逐项一致，选 VS Code 能打开。
4. 新建 `data.bin`（二进制）→ 点击后右栏报「二进制文件无法预览」，链接后补出「打开方式」。
5. 回复里把文件名写进围栏代码块 → 不挂链；改成行内 code → 挂链。
6. 刷新页面 / 切走再切回 → 链接、按钮、右栏 Tab 行为一致，无重复按钮。
7. 右键链接 → 菜单出现；「添加到会话」插入 `@docs/demo.md`。
8. 复制这条消息 → 剪贴板不含「打开方式」字样。
9. 移动端窄屏：点链接右栏以覆盖层打开；「打开方式」菜单不超出视口。

### 11.3 回归

- 非产物 `src/app.js:42` 仍是外部编辑器链接。
- `fileChange` 卡片右键菜单不变。
- 代码块、diff、命令输出渲染不变。
- `node --test public/team.test.mjs public/artifacts.test.mjs` 全绿（若仓库约定如此执行）。

---

## 12. 任务拆分

**P0（本期必须）**

1. `artifacts.js` 纯函数 + 单测。
2. `upsertItem` 保存 `_turnId`；`paintItem` 最终回答挂产物链。
3. 右栏打开与失败标记；`unpreviewable` 集合。
4. 未识别时「打开方式」按钮 + 复用 `fileMenuItems()` 的菜单；右键链接同菜单。
5. 右栏错误页「打开方式」。
6. 样式（`.artifact-ref` / `.artifact-openwith` / light 主题 / focus）。
7. 复制消息剔除按钮文案。

**P1（紧随其后）**

8. `path:line` 在右栏定位到行（CodeMirror `scrollIntoView`）。
9. Markdown 链接 `[x](docs/demo.md)` 的 href 若命中产物，改为右栏打开。
10. 设置项：是否把 `update` 也视为产物。
11. 菜单键盘方向键导航。

**P2（探索）**

12. 回复末尾自动汇总「本轮产物」卡片（文件名 + 状态 + 打开方式）。
13. 产物在生成过程中就出现「生成中」占位链接。

---

## 13. 待确认（默认值已写进正文）

1. **「新增」是否只算 `add`？** 默认只算 `add`；修改已有文件不挂链。若希望「本轮写过的都算」，把 `collectArtifacts` 的 kind 过滤放宽即可。
2. **「打开方式」按钮是常显还是 hover 才显？** 默认常显但弱化（`opacity: .72`），保证触屏与键盘可用。
3. **「打开方式」弹层是否只保留 opener 列表？** 默认整个 `fileMenuItems()`（与文件树右键同框）；若只要编辑器列表，传 `fileMenuItems(abs)` 的子集即可。
4. **行号是否要在右栏跳转？** 默认不跳，列 P1。
5. **同一 basename 多个产物时？** 默认不链 basename，只链带目录的路径，避免猜错。
