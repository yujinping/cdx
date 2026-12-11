# 规格：右栏文件树切页与渲染优化（缓存优先 + 异步刷新）

> 状态：**已批准并实现** · 2026-12-11 · 只改前端（`public/`），不动后端
> 范围：右栏「文件」页的取数时机与 DOM 渲染
> 验收记录：`public/filetree.test.mjs` 7 例先红后绿；`node --test public/*.test.mjs` 107/107；`go vet ./...`、`go test ./...`、`go build` 通过。浏览器侧验收（切页 0 请求、展开只增子行、聚焦刷新）待人工，本环境无 GUI 会话。

**一句话：** 点「文件」tab 当帧显示缓存树，刷新改成后台异步（脏标记 / 根变化 / 距上次 >10s / 窗口重新聚焦触发）；展开/收起只增删该目录的行，整树重绘一次 `replaceChildren`，内容没变就不动 DOM。

---

## 0. 现状与证据

切页链路（`app.js:2389`）：

```js
activateFpTab(label.dataset.activate, { refresh: tab?.kind === 'files', focus: true });
```

只要点的是「文件」tab，就 `refreshFileTree(cwd, { force: true })`：

1. `fp.cache.clear()` 清空所有目录缓存（`app.js:2292`）；
2. `await fpLoad(root)` + `await Promise.all(已展开目录)`（`app.js:2296`）；
3. 完成后 `fpRenderAll()` 从上到下重建整棵树（`app.js:2299`）。

服务端每次列目录都会 spawn 一次 `git check-ignore --stdin`（`internal/web/gitignore.go:49`）。本机实测：

```
$ for i in {1..8}; do git check-ignore --stdin; done   # 242ms
$ git check-ignore --stdin                              #  32ms
```

即每个已展开目录约 30ms 的进程开销。展开 8 个目录时切回「文件」页 ≈ 9 个进程（~150–250ms）才完成重绘；重绘完成时整树被替换，正好打断用户接下来的点击/滚动。

另外两处放大开销：

- **任意展开/收起都 `fpRenderAll()`**（`app.js:2347`）——点一个目录也重建全部行。
- **`fpRenderInto` 逐行 `appendChild` 到已挂载的 `#fp-tree`**（`app.js:2264`），没有 DocumentFragment。

代码里本来有「不在文件页时记脏、切回再拉」的设计（`app.js:3003-3010`），但 tab 点击的 `refresh: true` 绕过了它：不论脏不脏都重取。

---

## 1. 目标 / 非目标

**目标**

1. 点「文件」tab 当帧显示缓存树，取数全部异步：不 await、不阻塞切页。
2. 刷新触发改成 stale-while-revalidate：`fpTreeDirty`、工作区根变化、距上次成功刷新 >10s、窗口重新聚焦（与「变更」页现有行为对齐）任一成立，就在后台重取。
3. 展开/收起只增删该目录子树的行，不重建其它行。
4. 整树重绘构建在 DocumentFragment 上，一次 `replaceChildren`。
5. 重取后可见行没有变化（只改了文件内容）时跳过 DOM 重绘，异步刷新不可见。
6. 行为不变：排序、图标、右键菜单、单击预览、Shift+点击、展开状态、滚动位置。

**非目标**

- 不做虚拟列表（服务端已把单目录截到 800 项；若仍卡另开 spec）。
- 不改 `/api/fs` 的 gitignore 过滤策略（每次 spawn 约 30ms）；服务端缓存另开 spec。
- 不改「变更 / 改动 / 预览」三个页的数据加载与渲染。
- 不引入轮询 / 文件监听；新鲜度由脏标记、聚焦和 10s 阈值共同保证。

---

## 2. 方案（选 A）

| 方案 | 内容 | 权衡 |
| --- | --- | --- |
| **A（推荐）** | 缓存先出 + 异步刷新（单飞 + 过期结果丢弃）+ 增量渲染 + Fragment + 同内容跳过 | 切页零等待、自动刷新保留；改动集中在 `app.js`，新增一个可单测的纯函数模块 |
| B | 只删掉 tab 点击的 `refresh: true` | 切页快，但外部改动不再自动出现，展开仍整树重建 |
| C | 虚拟列表 | 收益最大但改动面大，当前 800 项上限下过度 |

---

## 3. 实现要点

### 3.1 新增 `public/filetree.js`（纯函数，可单测）

```js
// 按 cache + expanded 展开成扁平行列表；不展开的目录只出现自己
export function treeRows(cache, root, expanded, depth = 0)
// → [{ entry, depth }]，顺序与 cache 数组一致（服务端已排好）

// 可见行签名：path|type@depth 逐行拼接，用于「内容没变就不重绘」
export function treeKey(rows)
```

`treeRows` 对缺失缓存返回 `[]`（懒加载未完成的目录不出行）。

### 3.2 `public/app.js` —— 取数：异步 + 单飞

新增三个状态：`fpLastLoadAt`（上次成功刷新时间）、`fpRefreshing`（在途 Promise）、`fpRefreshSeq`（结果序号）。

```js
const FP_REVALIDATE_MS = 10000;

function revalidateFileTree({ force = false } = {}) {
  if (!state.cwd) return Promise.resolve();
  const rootChanged = fp.root !== state.cwd;
  const stale = Date.now() - fpLastLoadAt > FP_REVALIDATE_MS;
  if (!force && !rootChanged && !fpTreeDirty && !stale) return Promise.resolve();
  return refreshFileTree(state.cwd, { force: true });   // 后台执行，调用方不 await
}
```

- `refreshFileTree` 改成单飞：`fpRefreshing` 存在就直接返回同一个 Promise；结束后清空。
- 每次刷新取 `seq = ++fpRefreshSeq`，在 `fpRenderAll` 之前比对，过期结果直接丢（用户快速切页时不会用旧数据覆盖新数据）。
- 成功后写 `fpLastLoadAt = Date.now()`，并把 `fpTreeDirty` 清成 `false`；失败保持脏，下次触发重试。
- 触发点：
  - `activateFpTab` 的 files 分支：`work = revalidateFileTree()`（不 await，pane 与 tab 高亮先画）；
  - `window focus`：面板开着且当前是「文件」页时同样调 `revalidateFileTree()`（现在只刷新变更/改动，`app.js:2452`）；
  - SSE `scheduleFilesRefresh` 原有逻辑不变（看文件页就刷，否则记脏）；
  - 手动 ↻：`refreshActiveFpTab()` 里 `force: true` 不变。

### 3.3 `public/app.js` —— 渲染

1. `fpRow(entry, depth)` 增加 `row.dataset.depth = String(depth)`。
2. `fpRenderAll()` 重写：
   - `const rows = treeRows(fp.cache, fp.root, fp.expanded);`
   - `const key = treeKey(rows); if (key === fp.treeKey) return;`（签名未变不动 DOM）
   - 用 DocumentFragment 装好所有行，`tree.replaceChildren(frag)`，写回 `fp.treeKey`。
3. 删除 `fpRenderInto` 与 `.fp-kids` 容器（全站没有 `.fp-kids` 样式）。
4. 目录点击（`initFileTree`）：
   - 收起：`fp.expanded.delete(p)`，循环删掉 `row` 之后 `dataset.depth > depth` 的兄弟节点；更新 caret / aria / `fp.treeKey`，不重绘整树。
   - 展开：先转 caret、`fp.expanded.add(p)`，`await fpLoad(p)` 后用 `treeRows(cache, p, fp.expanded, depth + 1)` 生成行，`row.after(frag)`；两个竞态守卫：`fp.expanded.has(p)` 仍成立、`row.isConnected`（等待期间又收起或整树已换掉就放弃插入）。
5. 增量操作后重新计算并写回 `fp.treeKey`（O(可见行数)，很便宜），避免下一次刷新误判。

### 3.4 `public/style.css`

无改动（`.fp-kids` 没有对应样式）。`.fp-loading` 样式保留（`.fp-empty` 共用一行规则）。

---

## 4. 时序（与现状对比）

| 场景 | 现在 | 改后 |
| --- | --- | --- |
| 变更 → 文件 | 切页后 ~250ms 才重取+重建整树 | 切页当帧显示缓存树，后台刷新 |
| 10s 内来回切文件页 | 每次都重取整树 | 0 请求，0 重绘 |
| 外部编辑后回到窗口 | 要手动点 tab 才刷新 | 窗口聚焦触发后台刷新，内容变了才换 DOM |
| 展开一个目录 | 1 请求（~30ms）+ 整树重建 | 1 请求 + 只插入子行 |
| 收起目录 | 整树重建 | 只移除子行 |
| SSE 文件改动（文件名没变） | 9 请求 + 整树重建 | 9 请求（后台）+ 签名相同，DOM 不动 |
| 手动 ↻ | 整树重建 | 请求照旧，一次 `replaceChildren` |

---

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/filetree.js`（新） | `treeRows`、`treeKey` |
| `public/filetree.test.mjs`（新） | 嵌套展开/未展开、深度、缺失缓存、签名稳定与变化 |
| `public/app.js` | 新增 `revalidateFileTree`/单飞/序号/`fpLastLoadAt`；`fpRow` 记 depth；`fpRenderAll` 改 Fragment + 签名跳过；`refreshFileTree` 写回签名与时间；目录点击改增量 + 竞态守卫；删 `fpRenderInto`；`activateFpTab` 去 `refresh` 改异步；tab 点击去掉强制刷新；focus 监听加文件页 |
| `public/style.css` | 无 |

---

## 6. 验收标准

1. 先写 `public/filetree.test.mjs` 并跑红，再实现；`node --test public/*.test.mjs` 全绿。
2. 展开 ≥5 个目录后：从「变更」切回「文件」，树在切页当帧可见；10s 内再次来回切换，DevTools Network **没有新的 `/api/fs`**。
3. 距上次刷新 >10s 或 `fpTreeDirty` 时切回「文件」：请求在后台发出，切换本身不等待；若目录项没变，`#fp-tree` 的 childList 变化为 0。
4. 展开一个目录：只新增该目录子行，其它 `.fp-row` 节点未被替换（MutationObserver `removedNodes` 为 0）；请求只多 1 个。
5. 收起父目录：整棵子树行一次移除；再次展开恢复之前的展开状态（`fp.expanded` 语义不变）。
6. 快速连续切换 tab / 目录：同一时间最多一个在途刷新（单飞生效），不会出现旧结果覆盖新树。
7. 窗口失焦 → 外部改文件 → 回到窗口：文件页自动出现新条目（无需点 ↻）。
8. 手动 ↻：重取根 + 所有已展开目录，一次替换，`scrollTop` 保持。
9. 单击预览、Shift+点击插入 @、右键菜单、目录 caret 动画行为不变。
10. `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过（后端未改）。

---

## 7. 我自己定的点（不认同可推翻）

1. **切页不阻塞、刷新异步**：pane 与 tab 高亮先画，取数在后台；10s 阈值是新鲜度与开销的折中（可调）。
2. **用扁平行 + `data-depth` 取代 `.fp-kids` 容器**：展开/收起的增删逻辑变成「一段连续兄弟节点」，比容器嵌套更容易写对和测试。
3. **同内容跳过重绘**：签名只含 `path|type@depth`，不含文件大小/mtime（界面不显示），因此文件内容变化不会触发重绘。
4. **不虚拟化**：单目录已截断 800 项，先做增量渲染看实际手感，不够再上虚拟列表。
