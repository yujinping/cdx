# 主输入框右键菜单粘贴支持剪贴板图片

> 状态：已批准并实现 · 仅前端 · 键盘粘贴与拖拽行为不变（仅新增按路径判重）

## 1. 问题与现状

在输入框右键选择「粘贴」时，剪贴板里只有截图（`image/png`，无文本表示）会提示「剪贴板里没有可粘贴的文字」，图片贴不进来。

- `public/app.js` 的粘贴分支只调用 `navigator.clipboard.readText()`；按规范它只返回 `text/plain`，图片剪贴板返回空串，于是走到空内容提示。
- 键盘 `⌘V` 走输入框原生 `paste` 事件，从 `e.clipboardData.files` 取图片交给 `addFiles()` 上传 `/api/upload`，因此快捷键粘贴截图可用。
- 上一份 spec（`2026-12-15-custom-context-menu.md` §2 非目标、§6 Ruling 4）明确限定自定义粘贴只处理纯文本；本次是经用户要求扩大该范围，改的是这一条，其余菜单行为不变。
- 菜单可用状态只检查 `readText` 是否存在，剪贴板只有图片时「粘贴」仍显示可用，点击后才报错，体验上像缺陷。

## 2. 目标 / 非目标

**目标**

1. 输入框右键「粘贴」在剪贴板含图片时，把图片按现有附件链路（`addFiles()` → `/api/upload` → 图片 chip → 发送时 `localImage`）加入待发附件，与键盘粘贴结果一致。
2. 剪贴板含文本时仍按现有语义替换选区或插入光标处；文本与图片同时存在时两者都处理，不丢内容。
3. 纯图片粘贴不修改输入框文字、选区和光标，不产生 `input` 事件，不影响草稿与自动增高。
4. 读取失败、被拒绝、剪贴板为空或只有不支持的格式时，内容不变并给出可理解的提示；提示文案不再声称「没有文字」。
5. 「粘贴」的可用状态与实际能力一致：浏览器支持读取剪贴板（`read()` 或 `readText()`）即可用。
6. 同一份草稿里已存在的图片不再重复添加：上传结果按路径判重，命中时以 toast 提示「相同图片已在附件中」。

**非目标**

- 不改键盘 `⌘/Ctrl+V`、拖拽上传、粘贴事件路径和附件上限规则。
- 不支持 `/api/upload` 之外的图片格式；不为附件新增后端接口或字段。
- 不处理 HTML、富文本、文件路径项（复制文件得到的 `text/uri-list`）作为正文；只认 `text/plain` 与四种图片类型。
- 不为图片附件实现撤销（`⌘Z` 只回退文本编辑）。
- 不做客户端图片内容哈希或转码；判重只用上传接口返回的内容寻址路径。
- 不改变菜单顺序、不可用项样式、触屏入口。

## 3. 方案

| 方案 | 内容 | 权衡 |
| --- | --- | --- |
| A | 保持 `readText()`，仅改提示文案告诉用户用快捷键 | 零风险，但不解决问题 |
| **B（采用）** | 用 `navigator.clipboard.read()` 读 `ClipboardItem`：支持类型的图片转 `File` 交给 `addFiles()`，`text/plain` 仍走现有插入逻辑；`read()` 不可用时回退到 `readText()` | 与键盘粘贴复用同一条上传链路，改动集中在一个分支；`read()` 需要剪贴板读权限，浏览器会弹允许提示 |
| C | 菜单里派发 `execCommand('paste')` 或伪造键盘事件 | 浏览器禁止脚本合成粘贴，拿不到文件 |

采用 B。权限拒绝、空剪贴板、仅不支持格式分别给不同提示，任何失败都不改输入框内容。

## 4. 详细设计

### 4.1 剪贴板解析（纯函数，可测）

`public/contextmenu.js` 新增：

- `PASTE_IMAGE_TYPES = ['image/png', 'image/jpeg', 'image/gif', 'image/webp']`，与 `/api/upload` 白名单及 `addFiles()` 过滤规则一致。
- `clipboardPastePlan(items)`：入参为 `[{ types: [...] }]`（`ClipboardItem` 的可枚举形态），返回 `{ images: [{ item, type }], text: boolean, unsupported: number }`；每个 item 只取第一个受支持的图片类型，`text/plain` 只标记是否存在，`unsupported` 统计只有不受支持图片类型的 item 数。空输入返回 `{ images: [], text: false, unsupported: 0 }`。

### 4.2 粘贴动作

`public/app.js` 的 `composerEditAction(..., 'paste')`：

1. 若 `navigator.clipboard.read` 可用：调用 `read()` 得到 items，按 4.1 生成计划。
2. 图片：逐个 `await item.getType(type)` 取 `Blob`，包成 `File`，交给现有 `addFiles()`；文件名与去重规则见 4.5。数量上限、10MB 上限和超限提示沿用 `addFiles()`。
3. 文本：存在 `text/plain` 时取其内容，按现有 `composerSnapshotChanged` 检查、`execCommand('insertText')` 与 `replaceTextRange` 回退路径插入；这一步在图片上传之后执行，仍然只触发一次输入更新。
4. 若 `read` 不可用：回退到现有 `readText()` 纯文本路径，行为与今天一致。
5. 若计划为空：`read()` 返回空或无受支持项时提示「剪贴板里没有可粘贴的内容」。

### 4.3 失败与边界

| 情形 | 行为 |
| --- | --- |
| `read()` / `readText()` 抛出（多为权限拒绝） | 提示「无法读取剪贴板，请允许访问后重试或使用 ⌘V / Ctrl+V」，输入框不变 |
| 剪贴板只有不支持的图片（如 `image/tiff`） | 提示「剪贴板里的图片格式不支持」，不做任何插入 |
| 达到 6 张上限或单张超 10MB | 沿用 `addFiles()` 现有提示与截断规则 |
| 读取期间输入框内容被改动 | 文本部分放弃插入并提示重新打开菜单；已上传的图片保留为附件（与键盘粘贴一致） |
| 纯图片粘贴 | 恢复打开菜单时的选区与焦点，文字、光标、`input` 事件、撤销栈均不变 |
| 图片内容与已有附件相同 | 不新增 chip，toast「相同图片已在附件中」；同一次操作内多次重复只提示一次 |

### 4.4 菜单可用状态

`composerMenuItems()` 的 `canPaste` 改为 `typeof navigator.clipboard?.read === 'function' || typeof navigator.clipboard?.readText === 'function'`；`editMenuState()` 的签名与判定逻辑不变。

### 4.5 附件命名与去重

- **命名**：`/api/upload` 按内容 sha256 落盘（`internal/web/store.go` 的 `SaveUpload`），客户端 `File.name` 只作 chip 显示文案，不参与路径，因此不会重名覆盖。一次粘贴多张图片时按顺序命名为 `clipboard-1.png`、`clipboard-2.png`…，按类型给后缀（`jpg|gif|webp`）；只粘贴一张时仍为 `clipboard.png`。不同粘贴操作各自从 1 开始编号。
- **去重**：`addFiles()` 在上传成功、准备 `state.images.push()` 之前，若返回的 `j.path` 已存在于 `state.images`，跳过该张并 toast「相同图片已在附件中」。同一次 `addFiles()` 调用内该类提示最多一次，避免连贴多张重复图时刷屏。
- **范围**：判重放在 `addFiles()` 内，因此右键「粘贴」、键盘 `⌘V`、拖拽三条入口行为一致；键盘与拖拽此前会重复添加同内容图片，本次一并收敛。
- 判重只针对当前草稿的 `state.images`；发送后附件清空，不影响下一条消息再次贴同一张图。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/contextmenu.js` | 新增 `PASTE_IMAGE_TYPES` 与 `clipboardPastePlan()` 纯函数 |
| `public/app.js` | 粘贴分支改用 `clipboard.read()` 并复用 `addFiles()`；多图按序命名；`addFiles()` 按上传路径判重并 toast 提示（键盘、拖拽同步生效）；`read()` 不可用时回退 `readText()`；更新空剪贴板、权限失败、格式不支持三类提示；`canPaste` 判定纳入 `read` |
| `public/composer-paste-image.test.mjs`（新） | 先写失败测试：`clipboardPastePlan()` 的图片/文本/混合/空输入/未知类型用例；`addFiles()` 判重与多图命名的接线断言；`app.js` 的接线断言（使用 `clipboard.read`、`getType`、`addFiles`、回退 `readText`、新提示文案、`canPaste` 含 `read`） |
| `docs/usage.md` | 输入框粘贴说明补充「右键粘贴支持图片，与 ⌘V 一致；相同图片不会重复添加」 |
| 本 spec | — |

后端、接口和权限模型均不修改。

## 6. Rulings（按最保守解释）

1. 只认 `/api/upload` 支持的四类图片；其他格式跳过并提示，不做客户端转码。
2. 文本与图片同时存在时两者都处理：文本插入原选区，图片作为附件；宁可多带一张，不静默丢内容。
3. 图片附件的文件名只影响 chip 文案：单张为 `clipboard.<ext>`，同次多张按 `clipboard-1.<ext>` 起编号；不追求与源截图同名，也不做重命名冲突处理，因为落盘名来自内容哈希。
4. 图片粘贴不进入撤销栈，不触发 `input` 事件；撤销语义只覆盖文本。
5. `read()` 不可用的环境退化为纯文本粘贴，不提示「不可用」，避免把能力缺失变成每次粘贴的噪音。
6. 不声称支持复制文件（`text/uri-list`）或 HTML 富文本。
7. 判重以 `state.images` 中已有的上传路径为准（等价于图片内容相同），不做相似度或像素级比较；相同内容只保留第一张，属用户已确认的取舍。
8. 判重在上传之后执行：即使内容重复也仍走一次 `/api/upload`，由服务端哈希去重，避免客户端提前算哈希或拦截合法上传。

## 7. 验收标准

1. **先红后绿**：先加 `public/composer-paste-image.test.mjs`，实现前失败；实现后 `node --test public/*.test.mjs` 全绿。
2. 真实浏览器（`127.0.0.1`）：截图后用右键「粘贴」，出现图片 chip、无文字插入，光标与选区不变，发送后消息带 `localImage`。
3. 复制纯文本后右键「粘贴」，替换选区/插入光标处、自动增高、发送按钮状态与改动前一致；`⌘Z` 可撤销。
4. 从网页或文档同时复制文本和图片时，文本插入且图片进入附件，两者都不丢。
5. 拒绝或撤销剪贴板读取权限后右键「粘贴」，只出现失败提示，输入框不变；再次允许后可成功。
6. 剪贴板为空时提示「剪贴板里没有可粘贴的内容」；只有 `image/tiff` 等不支持格式时提示格式不支持，不插入任何东西。
7. `⌘V`、拖拽图片、6 张与 10MB 上限提示与改动前一致；同一张图连贴两次只保留一个 chip，并出现一次「相同图片已在附件中」。
8. 一次粘贴两张不同截图时 chip 文案分别为 `clipboard-1.png`、`clipboard-2.png`，发送后消息带两条内容不同的 `localImage`；只贴一张时文案为 `clipboard.png`。
9. `read()` 不可用的浏览器（或强制 `delete navigator.clipboard.read`）下仍能粘贴纯文本，且「粘贴」项可用。
10. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过（后端零改动）。
