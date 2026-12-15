# 视图选项新增「显示方式」：按工作区 / 按工作区树，树模式补中间目录

## 1. 现状与原因

- 0.16.0 的树只在「集合中已有路径互为父子」时嵌套（`buildWorkspaceTree` 不合成中间目录）。例如 `/Users/edy/workspace/yujinping.top/cdx` 与 `/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/...` 的公共父目录 `/Users/edy/workspace` 不是工作区，于是所有工作区仍是顶层兄弟，看起来和扁平列表一样。
- 左栏「视图选项」菜单（`#btn-view` → `#ws-menu`，`sidemenu.js` 的 `menuHtml`）只有排序方式 / 筛选会话 / 刷新会话，没有显示方式。

## 2. 需求

1. 「视图选项」菜单新增「显示方式」单选：**按工作区**（扁平列表） / **按工作区树**（目录树）。
2. 默认按工作区树（延续 0.16.0 行为）；选择存 `localStorage` 的 `ws-view`（`workspace` / `tree`），刷新后保持，跨标签页按现有 view 菜单行为不走 storage 同步（菜单每次打开重新渲染即可）。
3. 树模式要像文件树：按所有路径的**最长公共目录前缀**补齐中间的目录节点（如 `workspace → yujinping.top → cdx`），让「共同父目录不是工作区」的工作区也能被收纳。
4. 两种模式下现有能力（折叠收纳、置顶、`⋯` 菜单、拖拽规则、活跃分支指示、会话数汇总）都可用。

## 3. 树模型（`public/wstree.js`）

- 新增 `commonDir(paths)`：所有路径的**最长公共目录前缀**，按路径分隔符边界逐段比较；空集合返回 `''`；只有一条路径时返回该路径本身。
- `buildWorkspaceTree(groups)`（树模式用）改为合成中间目录：
  - 根：若 `commonDir` 等于集合中某条路径（该工作区是所有路径的祖先），以它作为根节点（真实工作区，不额外合成）；否则合成 `commonDir` 对应的目录节点作为根（显示 `baseName`，`title` 为完整路径；`commonDir === '/'` 时显示 `/`）。
  - 对每条路径，在根与路径之间按目录段逐个补齐节点；路径已被真实工作区占用的直接复用该工作区节点（`synthetic: false`），否则新建合成节点（`synthetic: true`）。
  - 合成节点字段：`{ path, pinned: false, exists: true, threads: [], children, total, synthetic: true }`；`total` 仍为子树会话数之和。
  - 兄弟顺序：按输入顺序（首次出现的父目录先、其下子节点按各自在输入里的顺序）。置顶工作区在输入最前，因此它所在的整条分支自然排到根级最前。
  - 只有一条路径时 `commonDir` 即该路径，不产生任何合成节点。
- `parentPath(roots, path)` 继续返回父路径（含合成节点路径）；`isAncestor` 不变。

## 4. 前端交互（`public/app.js` / `public/sidemenu.js` / `public/style.css`）

- `state.viewMode`：启动时读 `LS.get('ws-view', 'tree')`，只接受 `'workspace'` / `'tree'`，否则 `'tree'`。
- `menuHtml({ sort, archived, view })`：在最前面加一组「显示方式」：
  - `按工作区`：`act: 'view', value: 'workspace'`（`view !== 'tree'` 时选中）
  - `按工作区树`：`act: 'view', value: 'tree'`（`view === 'tree'` 时选中）
  - 组间用既有 `ws-menu-sep` 分隔；图标用既有文件夹/树形 SVG 风格（15×15，`currentColor`，`stroke-width: 1.3`）。
- `initViewMenu()` 的 `open()` 传 `view: state.viewMode`；处理 `act === 'view'`：写入 `state.viewMode`、`LS.set('ws-view', ...)`、关闭菜单、`paintWorkspaces()`。
- `paintWorkspaces()` 分支：
  - `workspace`：按 `threadGroups()` 扁平渲染（每个节点 `children: []`、`total` = 自身会话数），行模板与 0.16.0 相同（`⋯` + `＋`、置顶、折叠）。
  - `tree`：`buildWorkspaceTree(threadGroups())` 递归渲染。
- 合成节点行：与普通行同一模板，但加 `synthetic` 类（名称颜色略弱 `--muted`，`title` 为完整路径），`⋯` 菜单为 `置顶 / 取消置顶`、`复制绝对路径`、`在访达中显示`（**没有**「从列表移除」，它不在 `workspaces.json`）；可 `＋` 新建会话、可折叠；置顶沿用现有 `pin`（会把它加入工作区列表）。
- 拖拽：
  - 树模式：仅「同父兄弟且双方都是已保存工作区」可拖；合成节点不可拖、也不能作为放置目标；跨置顶块仍禁止。
  - 按工作区模式：沿用 0.16.0 之前的规则（同一置顶块内可任意重排）。
- `wsExpanded(path)` 默认展开逻辑不变（`path === cwd || isAncestor(path, cwd)`），合成祖先因此默认展开到当前会话。
- `wsTree` 缓存按当前模式计算，供拖拽父级校验使用。

## 5. 文件级改动

- `public/wstree.js`：`commonDir` + 合成中间目录的 `buildWorkspaceTree`。
- `public/wstree.test.mjs`：`commonDir`（多路径、单路径、根、尾斜杠）、合成中间目录（公共父目录不是工作区时）、真实工作区复用不重复、只有一条路径不合成、兄弟顺序（置顶分支在前）、`total` 汇总、`parentPath` 对合成节点生效。
- `public/sidemenu.js` / `public/sidemenu.test.mjs`：「显示方式」分组、两个选项的 `aria-checked` 状态、默认 view=tree。
- `public/app.js`：`state.viewMode`、`initViewMenu` 的 view 项、`paintWorkspaces` 模式分支、`wsNodeHtml` 合成节点（`synthetic` 类、菜单项不含从列表移除）、拖拽校验。
- `public/style.css`：合成节点名称弱化样式。
- 本 spec。

## 6. 验收标准

1. 「视图选项」菜单最上方有「显示方式」：按工作区 / 按工作区树，可切换；切换立即重绘，刷新后保持选择。
2. 按工作区树模式下，公共父目录不是工作区的多个工作区会显示在合成的目录节点下（如 `workspace → yujinping.top → cdx`），折叠目录节点可收纳其下所有工作区与会话；当前会话所在分支默认展开。
3. 按工作区模式显示扁平的工作区列表，置顶 / 排序 / 拖拽行为与 0.16.0 前一致。
4. 合成节点可置顶、可 `＋` 新建会话、有 `⋯` 菜单（无「从列表移除」），不可拖拽、不可作为拖放目标；真实工作区之间的同父兄弟拖拽仍可用，跨父/跨置顶块禁止。
5. 合成节点不写入 `workspaces.json`；只有置顶等显式操作才会写入。
6. `node --test public/*.test.mjs`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 7. Ruling

- 「按工作区」= 0.15.x 的扁平工作区列表；「按工作区树」= 0.16.0 的路径树 + 本 spec 新增的中间目录合成。
- 合成节点只做组织展示，不参与排序（不可拖、不可作为放置目标），只有真实保存的工作区参与拖拽排序。
- 默认 `tree`（延续 0.16.0 的默认观感，用户可切回扁平）。

## 8. 验收记录（2026-12-15）

- `node --test public/*.test.mjs`：293 pass，0 fail（含新增 `wstree` 合成中间目录、视图菜单显示方式、合成节点菜单无「从列表移除」断言）。
- `go vet ./...`、`go test ./...`：通过。
- `go build -o cdx ./cmd/cdx`：通过；`git diff --check` 无告警。
- 已安装 `/usr/local/bin/cdx`，`cdx --version` 输出 `cdx 0.16.0 (codex web)`。
- 待人工：**手动重启 cdx** 后确认「视图选项 → 显示方式」切换与树模式中间目录展示。

## 9. 追加裁定（2026-12-15，用户反馈）

- 取消祖先分支的左侧高亮边：删除 `.ws-row.branch-active` 的 `inset 2px` 强调色阴影与 `wsNodeHtml` 中对应的 `branch-active` 类；树节点只保留当前工作区一行的既有高亮。
