# 规格：侧栏「工作区」头部改成 DSH 式一行图标 + 视图选项菜单

> 状态：**已批准并实现** · 2026-12-10 · 只改前端（`public/`）+ README
> 验收记录：列表起点 179px → 141px（省 38px）；菜单 216px 宽，右缘 273 < 侧栏右 280；240px 窄侧栏时菜单自缩到 203；键盘/外部点击/刷新保持均验证；390×844 抽屉正常。

**一句话：** 搜索、归档、刷新、添加工作区从三行挤成「工作区」标题右侧的三个图标 + 一个「视图选项」菜单；搜索框只在点开后占一行，列表因此上移约 40px。

---

## 0. 现状（4 行才到列表）

```
☰ Codex Web       0.14.8  ☾ «
＋ 新对话                        ← 整行按钮
🔍  🗄                            ← search-row：搜索图标 + 归档图标
工作区                ↻  ＋ 添加   ← ws-head：标题 + 两个文字按钮
▸ cdx                    10
▸ blog                    2
```

- `#btn-search` 点开后在 `.search-row` 里展开 `#search-box`，同时把搜索/归档图标 `hidden`。
- `#btn-archived` 是两态开关（`aria-pressed`）：普通列表 ↔ 仅归档列表。
- `#btn-refresh`（↻）与 `#btn-add-ws`（`＋ 添加`）是文字按钮，占掉标题右侧宽度。
- 列表起点约在侧栏顶部 150px 处；侧栏最窄 240px，其中「＋ 添加」就占 50px+。

---

## 1. 目标 / 非目标

**目标**

1. 「工作区」这一行同时承载标题与三个图标：`搜索`、`视图选项`、`添加工作目录`（folder+）。
2. 「视图选项」菜单（DSH 式，分组 + 分隔线 + 右侧 ✓）：

   ```
   排序方式
     最近更新            ✓
     按名称
   ─────────────────────
   筛选会话
     隐藏已归档          ✓
     仅显示已归档
   ─────────────────────
   添加工作目录…
   刷新会话
   ```

3. 搜索框从 `.search-row` 移到「工作区」标题下方，默认隐藏；点搜索图标展开并聚焦，`Esc` 关闭（清空关键词并重新拉列表），搜索图标在展开时高亮。
4. 归档改为菜单里的单选：`隐藏已归档` / `仅显示已归档`；处于「仅显示已归档」时视图选项图标高亮。沿用 `/api/threads?archived=1`。
5. 排序：`最近更新`（默认，服务端 `updated_at desc`）/ `按名称`（**已加载**的会话按 `threadLabel` 做 `zh` 本地化比较，工作区分组本身顺序不变）。选择存 `localStorage.sort`。
6. 刷新、添加工作目录作为菜单底部动作，点击后关菜单并执行原逻辑。
7. 键盘与读屏：触发器 `aria-haspopup="menu"` / `aria-expanded`；菜单 `role="menu"`，选项 `menuitemradio` + `aria-checked`；`↑`/`↓` 移动焦点、`Enter` 选中、`Esc` 关闭并把焦点还给触发器、点外部关闭。
8. 列表起点上移：默认状态下从侧栏顶到第一条工作区的距离减少一行（≥30px）。`＋ 新对话` 按钮保留（主操作，不收起）。
9. 空态文案改为「点右上角 📁 添加目录」，不再提「＋ 添加」。

**非目标**

- 不做 DSH 的「按工作区树 / 单列表」分组切换：左侧栏本体就是工作区树，扁平列表会丢掉每个工作区的「在此新建 / 移除」。
- 不做「全部对话（显示已归档）」：`thread/list` 的 `archived` 是布尔值，服务端只支持「仅归档」；要三态得改 `/api/threads` 与 app-server 参数（另立 spec）。
- 不做「手动排序」（拖拽重排）。
- 不改工作区行、会话行、会话 ⋯ 菜单。
- 不把「新对话」收成图标（见 §8）。

---

## 2. 形态

```
☰ Codex Web        0.14.8  ☾ «
＋ 新对话
工作区                 🔍  ⚙  📁+      ← 一行：标题 + 三个 26px 图标
[🔍 搜索会话 …            ✕]          ← 只在搜索时出现，高 30px
▸ cdx                     10
▸ blog                     2
…
```

菜单（在 ⚙ 下方右对齐，宽 216px，覆盖在列表上，不挤压布局）：

```
┌──────────────────────────┐
│ 排序方式                  │
│   最近更新            ✓   │
│   按名称                  │
│ ──────────────────────── │
│ 筛选会话                  │
│   隐藏已归档          ✓   │
│   仅显示已归档            │
│ ──────────────────────── │
│   📁+ 添加工作目录…       │
│   ↻  刷新会话             │
└──────────────────────────┘
```

- 图标沿用现有线性 SVG 风格：搜索（放大镜）、视图选项（三条滑杆，DSH 同款语义）、添加目录（文件夹 + 加号）。
- 归档不再有独立图标；`aria-pressed` 语义换成菜单里的 `aria-checked`。
- 深色/浅色都走现有 `--panel / --border` 变量；菜单阴影用 `--shadow`。

---

## 3. 交互细节

| 场景 | 行为 |
| --- | --- |
| 点搜索图标 | 展开搜索框并聚焦；图标保持可见并高亮（`aria-expanded=true`）；再点一次或按 `✕`/`Esc` 关闭 |
| 搜索关闭 | 清空关键词并 `loadThreads({reset:true})`，焦点回搜索图标 |
| 搜索 + 仅显示已归档 | 两者同时生效（现状行为不变，`search` 与 `archived` 一起发给服务端） |
| 点视图选项 | 每次打开都用当前 `state.sort` / `state.archivedView` 重画菜单（✓ 永远是最新） |
| 选排序 | 写 `localStorage.sort`、关菜单、`paintWorkspaces()`；不重新拉服务端数据 |
| 选归档 | 更新 `state.archivedView`、关菜单、`loadThreads({reset:true})`；`#btn-view` 高亮跟随 |
| 点刷新 / 添加目录 | 关菜单后执行原动作（`loadThreads({reset:true})` / `openPicker(state.cwd)`） |
| 外部点击 / `Esc` | 关菜单；`Esc` 焦点回触发器 |
| 触发器读屏名 | 「视图选项」；`aria-expanded` 同步 |

排序语义：`按名称` 只影响每个工作区里的会话行（`threadLabel` 用 `localeCompare(..., 'zh', {numeric:true})`），工作区顺序、展开状态、会话总数、未读/运行中标记都不变；`加载更多` 仍由服务端 `updated_at` 分页，翻页后新到的条目重新参与本地排序。

---

## 4. 实现要点

1. 新增 `public/sidemenu.js`（纯函数，可单测）：
   - `menuHtml({ sort, archived })` → 菜单 HTML（分组标题、`role="menu"`、`menuitemradio` + `aria-checked`、动作项 `data-act`）；
   - `sortThreads(list, mode)` → `updated` 原样返回（服务端已排）/ `name` 按标题本地化排序，返回新数组。
2. `public/app.js`：
   - `state.sort`（`LS 'sort'`，默认 `updated`）；`threadGroups()` 里对每个分组 `sortThreads(...)`。
   - 新增 `initViewMenu()`：打开/关闭/键盘/外部点击/动作分发；`openSearch` 不再隐藏搜索图标与归档（归档按钮删除）。
   - 删除 `#btn-archived` 相关监听；`#btn-refresh` 改为菜单动作（保留原函数）。
   - `paintEmpty` 文案更新。
3. `public/index.html`：
   - 删 `.search-row` 外层与 `#btn-archived`；`#btn-search` 移进 `.ws-head-acts`；`#search-box` 移到 `.ws-head` 之后；`#btn-add-ws` 改成图标按钮；新增 `#btn-view` 与 `#ws-menu`（空容器，由 JS 填）。
4. `public/style.css`：
   - `.ws-head` 允许 `gap`，`.ws-head-acts` 图标 26×26、间距 2px；
   - `.ws-menu` 绝对定位（`right: 0; top: calc(100% + 6px); width: 216px`），分组标题 10.5px、条目 30px、分隔线、选中 ✓ 右对齐；`z-index` 高于 `.ws-tree`；`#sidebar` 不裁剪（`.ws-head { position: relative }`）；
   - 删除 `.search-row` 的按钮样式，保留 `.search-box`；`.search-slot { padding: 0 2px 8px }`。
   - `#btn-view.active { color: var(--accent) }`。
5. 侧栏最窄 240px：菜单 216 + 左右 12 padding 正好放下；`max-width: calc(100% - 16px)` 兜底。

---

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/sidemenu.js`（新） | `menuHtml`、`sortThreads`、`SORT_LABELS` |
| `public/sidemenu.test.mjs`（新） | 菜单结构与勾选、动作项、排序（中英文混排、稳定性） |
| `public/index.html` | 头部三图标 + 搜索框移位 + `#ws-menu` 容器；删 `.search-row` / `#btn-archived` / 文字「＋ 添加」 |
| `public/app.js` | `state.sort`、`threadGroups` 排序、菜单开合与动作、搜索开关调整、空态文案、删除归档按钮逻辑 |
| `public/style.css` | `.ws-head*`、`.ws-menu*`、`.search-slot`、视图选项高亮；删 `.search-row` 专用样式 |
| `README.md` | 「会话管理」里搜索/归档/排序/刷新的入口描述 |

---

## 6. 验收标准

1. 先写 `public/sidemenu.test.mjs`（改动前跑红）：两个 `menuitemradio` 组、每组只有一个 `aria-checked="true"`、动作项 `data-act="add-ws"` / `"refresh"`；`sortThreads` 名称序（`「测试」`/`Alpha` 混排）与 `updated` 不改变原数组。
2. 1093×800：侧栏顶部到第一个 `.ws` 的距离比改动前少 ≥30px（搜索行消失）；工作区行右侧是 3 个图标，无「＋ 添加」文字。
3. 点 ⚙：菜单在图标下方右对齐、完全落在侧栏内（`right <= sidebar.right - 8`），列表不被顶开（菜单 `position:absolute`，`#ws-tree` 的 `scrollHeight` 不变）。
4. 选「按名称」：组内会话顺序按标题变；刷新页面后仍按名称（`localStorage.sort="name"`）。
5. 选「仅显示已归档」：请求带 `archived=1`，列表只剩归档；⚙ 图标高亮；再选「隐藏已归档」恢复。
6. 搜索：点 🔍 展开并聚焦；输入关键词后列表过滤；`Esc` 关闭、清空、恢复原列表，焦点回 🔍；搜索时 ⚙ 仍可打开菜单。
7. 菜单键盘：`Enter` 打开 → `↓` 到「按名称」→ `Enter` 选中并关菜单；`Esc` 关闭且焦点回 ⚙；点菜单外关闭。
8. 390×844（手机抽屉）：头部一行放得下三个图标，菜单宽度不超视口，`#btn-new` 正常换行不重叠。
9. `node --test public/*.test.mjs` 全绿；`go vet ./...`、`go test ./...` 通过；`go build` 后 `install -m 755 cdx /usr/local/bin/cdx`、`cdx --version`（人工）。

---

## 7. 不做的事

- 不做三态归档（需要改服务端 `archived` 语义）。
- 不做分组方式切换（单列表 / 工作区树）。
- 不做拖拽手动排序、不做排序方向切换。
- 不改会话行上的 ⋯ 菜单与工作区右键菜单。

---

## 8. 四个我自己定的点（不认同可推翻）

1. **保留「＋ 新对话」整行按钮**：它是主操作，收成图标后不好找；这次只压缩「工作区 / 搜索 / 归档」这一块。
2. **排序加一个「按名称」**：DSH 的菜单里排序是一整组，只有一项会显得空；名称排序是纯前端、可回退的小功能。不要的话菜单只留「筛选会话 + 两个动作」。
3. **归档保持两态**：`thread/list` 只认布尔 `archived`，多出来的「全部对话」态会变成假按钮。
4. **刷新收进菜单**：四个图标会把 240px 侧栏挤满；刷新不在主路径上。
