# 产物页优化：文件卡片流式布局与统一交互

## 1. 现状与原因

- `public/app.js` 的 `paintArtifactView()` 按回合分组后，又按「文档 / 图片 / 其它」拆成 `.ap-sub` 子区，产物行的 `.ap-copy` 还会显示相对路径或绝对路径并承担复制功能。
- 同一文件在文件树和产物页使用两套图标：文件树是 `fileSpec(name)` 的 SVG + 颜色 + badge，产物页是 `artifactGlyph(kind)` 的字符图标。
- 产物行目前只支持单击打开和桌面右键菜单；手机浏览器没有稳定的右键入口。

## 2. 需求

1. 每个回合的产物改用流式卡片布局，按可用宽度自适应换行；不设固定每行数量上限，由卡片最小宽度和容器宽度自然决定每行数量。
2. 卡片只显示文件图标和文件名，不显示相对路径、绝对路径或复制路径按钮。
3. 产物区域禁止文本选择，包括回合标题、文件名和空状态。
4. 产物卡片图标与右栏文件树文件节点使用同一套 `fileSpec(name)` 图标：SVG、颜色、badge 和尺寸保持一致。
5. 单击文件块在右栏打开；右键菜单与文件树文件节点右键一致，复用 `fileMenuItems(path)`。
6. 手机/粗指针设备在文件名后显示 `⋯` 菜单按钮，点击后打开与右键相同的文件菜单。长按不作为主要入口，但现有 `contextmenu` 处理保留。

## 3. 方案选择

- 采用「响应式网格 + 移动端显式 `⋯` 按钮」。沿用文件树已有的菜单按钮模式：窄屏或粗指针下常驻显示，点击按钮在按钮下方打开 `fileMenuItems(path)`，与桌面右键完全同源。
- 不选择「仅长按」：长按在浏览器里容易被文本选择、链接预览或滚动打断，也没有可见提示；显式按钮更容易发现，且与文件树行为一致。
- 不保留路径复制按钮：复制相对/绝对路径仍可从 `fileMenuItems(path)` 的菜单项完成，不需要占用卡片空间。
- 不再插入「文档 / 图片 / 其它」子标题；同回合内继续按 `sortArtifactsForDock` 的顺序展示（Markdown → 图片 → 其它，同权重组内保持原顺序）。

## 4. 实现设计

### 4.1 图标复用

- 抽出一个共享 helper 生成 `fileSpec(name)` 对应的图标内部 HTML（SVG + 可选 badge），文件树的 `fpRow()` 和产物卡片都调用它，避免两套图标再次分叉。
- 产物卡片图标继续使用 `.fp-icon` 的文件图标规则（16px、`fileSpec` 颜色、`stroke-width: 1.3`）和 `.fp-badge`；不为产物单独覆盖图标尺寸或颜色。

### 4.2 产物渲染（`public/app.js`）

- 用 `artifactCardHtml(a)` 替换 `artifactRowHtml(a)`，移除 `artifactGlyph()`、`.ap-copy`、`.ap-row-rel` 和路径文案；如 `previewKindOf` 不再被其他代码使用则一并清理导入。
- 卡片结构：
  - `.ap-card[data-path]`：整块可点击，负责右键菜单。
  - `.ap-open` 按钮：图标 + 文件名，用于单击/键盘打开。
  - `.ap-menu-btn` 按钮：`⋯`，带 `aria-haspopup="menu"`、`aria-expanded` 和可读的 `aria-label`，仅移动端/粗指针显示。
- `paintArtifactView()` 每个回合保留 `.ap-group-head` 标题，产物直接放进 `.ap-grid`，不再输出 `.ap-sub` 和分类桶；回合内仍按 `sortArtifactsForDock` 排序并保持路径去重。
- `bindArtifactView()`：
  - 先处理 `.ap-menu-btn`：阻止冒泡，在按钮位置调用 `openCtxMenu(rect.left, rect.bottom + 4, fileMenuItems(path))`，不触发打开。
  - 再处理 `.ap-card`：调用 `openArtifact(path)`。
  - `contextmenu` 继续对 `.ap-card` 调用 `openCtxMenuAtEvent(e, card, fileMenuItems(path))`，与文件树文件节点一致。
- `hideCtxMenu()` 同步重置 `.ap-menu-btn[aria-expanded="true"]`。

### 4.3 样式（`public/style.css`）

- `.artifact-view` 及其后代禁用文本选择：`-webkit-user-select: none; user-select: none;`。
- `.ap-group` 保持现有 900px 居中最大宽度；`.ap-grid` 使用响应式网格：
  - `grid-template-columns: repeat(auto-fill, minmax(min(100%, 200px), 1fr))`；
  - `gap: 8px`；
  - 不写死最大列数：900px 容器下按 200px 最小宽度自然排列为 4 列，容器变窄时自动降为 3/2/1 列；`auto-fill` 保持文件块宽度稳定，避免产物较少时单个文件块被拉成整行。
- `.ap-card` 使用现有 `--panel` / `--panel-2` / `--border-soft` 的明暗主题变量，保持与文件树一致的悬停和聚焦反馈；文件名超长时在卡片内省略号截断，不撑破网格。
- `.ap-menu-btn` 默认隐藏，在 `@media (max-width: 820px), (pointer: coarse)` 下显示，样式和文件树的 `.fp-menu-btn` 对齐。
- 删除 `.ap-row`、`.ap-open` 旧行布局、`.ap-copy`、`.ap-row-rel`、`.ap-sub` 等不再使用的样式，避免残留路径显示规则。

## 5. 文件级改动

- `public/app.js`：共享文件图标 helper、`artifactCardHtml()`、`paintArtifactView()`、`bindArtifactView()`、`hideCtxMenu()`、清理 `artifactGlyph()` 与路径复制逻辑。
- `public/style.css`：`.artifact-view` 禁选、`.ap-grid` 流式布局、`.ap-card` / `.ap-menu-btn` 样式、移动端按钮媒体查询、删除旧路径行样式。
- `public/artifact-layout.test.mjs`（新增）：覆盖渲染结构、图标复用、点击/右键/移动菜单交互、禁选与响应式 CSS 约束。
- 本 spec。

## 6. 验收标准

1. 产物页每一轮显示一个 `.ap-grid`，卡片随宽度自适应排列；不设固定每行数量上限，容器越宽自然排得越多，窄屏自动减少。
2. 卡片只显示文件图标和文件名，不出现相对路径、绝对路径或复制路径按钮；整个产物页不能选中文本。
3. 产物卡片图标与右栏文件树同一文件的图标一致（同一 `fileSpec` SVG、颜色、badge 和尺寸）。
4. 单击卡片在右栏打开文件；右键弹出文件树文件节点同一套 `fileMenuItems(path)` 菜单。
5. 窄屏/粗指针下文件名右侧出现 `⋯` 按钮，点击打开同一文件菜单且不会同时打开文件；桌面不显示该按钮，现有右键入口不受影响。
6. 同回合产物仍去重并按既有 `sortArtifactsForDock` 顺序排列；不再出现「文档 / 图片 / 其它」子标题。
7. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 7. Ruling

- 「流式布局」采用 CSS Grid 的 `auto-fill` + 最小卡片宽度自然换行，不写死每行数量，也不引入 JS 计算列数；现有 900px 内容上限下按 200px 最小宽度自然得到 4 列，后续如需更宽只需调整容器宽度。
- 移动端选择显式 `⋯` 菜单按钮，不把长按作为唯一入口。
- 路径不再显示，但右键/菜单里的「复制相对路径 / 复制绝对路径 / 绝对路径」能力全部保留。
- 同回合的分类子标题取消，只保留回合标题；排序规则不变。
