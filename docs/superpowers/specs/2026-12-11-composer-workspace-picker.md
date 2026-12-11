# 规格：新会话在分支行左侧选工作区

> 状态：**已批准并实现** · 2026-12-11 · 只改前端（`public/`）+ README
> 范围：输入框上方分支行的最左侧，新增「工作区」下拉 / 只读项

**一句话：** 新会话未开始时，分支行最左侧出现工作区下拉（默认上次使用的工作区），选择后整个界面切到该目录；首条消息发出、会话开始后变成只读，和 Git 分支一样。

---

## 0. 现状

- 分支行 `#branch-bar` 只在 `state.cwd` 是 Git 仓库时显示（`paintBranch()`，`app.js:3102`）。
- 新会话（`!state.threadId`）显示分支下拉 `#dd-branch`；会话开始后改为只读 `#branch-ro`（同一函数里的 `canPick`）。
- 新会话的目录来自全局 `state.cwd`：`startTurn()` 把它作为 `thread/start` 的 `cwd`（`app.js:6916`），之后会话与目录绑定。
- 切目录统一走 `setCwd()`（`app.js:1716`）：更新顶栏路径、Git 分支、右栏文件树/变更；左栏点击工作区时另外展开并重画左栏。
- 「上次使用的工作区」= `state.cwd`，启动时从 `localStorage.cwd` 恢复（`app.js:332`）。

---

## 1. 目标 / 非目标

**目标**

1. 新会话未开始时，分支行最左侧（分支控件左边）出现「工作区」下拉，默认当前 `state.cwd`。
2. 菜单列出已保存工作区：目录名作标题、完整路径作副标题；隐藏的、目录不存在的跳过；当前目录永远在列表里（即使被隐藏/不存在）。
3. 选择后调用 `setCwd()`：左栏高亮与展开、顶栏路径、Git 分支、右栏文件树/变更都跟着更新；输入框里已输入的文字不丢。
4. 会话开始（`state.threadId` 非空）或首条消息发送中（`state.running`）时不可再切：下拉换成只读项（文件夹图标 + 目录名，`title` 显示完整路径），样式与 `#branch-ro` 一致。
5. 非 Git 工作区的新会话也显示这一行（只有工作区控件），否则选不了目录；非 Git 的**历史会话**维持原样，不新增一行。

**非目标**

- 不新增/移除工作区（用左栏的 ＋ 与 ✕）。
- 不改 `thread/start` 协议与历史会话的 `cwd`。
- 不做工作区排序、拖拽、搜索。
- 不改分支下拉本身的选项与行为。

---

## 2. 方案

### 2.1 新增 `public/workspaces.js`（纯函数，可单测）

```js
// workspaces: [{path, exists}] ；current: 当前 cwd；hidden: 隐藏路径数组
// → [{ value: path, label: 目录名, desc: 完整路径 }]
export function workspaceChoices(workspaces, current, hidden = []);
```

规则：按传入顺序；跳过 `exists === false` 与 `hidden` 里的项，但 `current` 例外（永远保留）；`current` 不在列表时追加到末尾；去重；目录名取末段（`/` 兜底为 `/`）。

### 2.2 `public/index.html`

`#branch-bar` 内、`#dd-branch` 之前插入：

```html
<div class="dd branch-dd ws-dd" id="dd-workspace" data-placeholder="工作区"></div>
<span id="ws-ro" class="branch-ro" hidden>
  <svg class="branch-ico" viewBox="0 0 16 16" aria-hidden="true">…文件夹…</svg>
  <span id="ws-ro-name" class="branch-ro-name"></span>
</span>
```

### 2.3 `public/app.js`

1. `state.ddWorkspace = createDropdown($('#dd-workspace'), { title: '工作区（新会话开始前可切换）', icon: FOLDER_SVG, onSelect: selectComposerWorkspace })`，放在 `ddBranch` 旁边。
2. `selectComposerWorkspace(p)`：`p === state.cwd` 或 `state.threadId` 时直接返回；否则 `setCwd(p)` → 展开该工作区并 `paintWorkspaces()` → `paintBranch()`。
3. `paintBranch()` 拆出 `paintWorkspacePick()`：
   - `canPick = !state.threadId && !state.running`；`show = !!state.cwd && (canPick || branchState.repo)`。
   - `canPick` 且 `show`：显示 `#dd-workspace`，`setOptions(workspaceChoices(state.workspaces, state.cwd, state.hidden), state.cwd)`；隐藏 `#ws-ro`。
   - 否则 `show` 时显示 `#ws-ro`（`baseName(state.cwd)`，`title = '当前工作区：' + state.cwd`），隐藏 `#dd-workspace`。
   - `!show` 时两者都隐藏。
   - 先算工作区控件，再走原来的分支控件逻辑。
4. `updateMetaRow()` 的 `bar.hidden` 条件加上「工作区控件可见」（和 `hasStats` 同样查 DOM 的 `hidden`）。
5. 发送开始即调一次 `paintBranch()`（隐藏下拉）；`startTurn` 的失败分支补 `paintBranch()`（恢复可切换）；`addWorkspace` / `removeWorkspace` 末尾补 `paintBranch()`（刷新选项）。

### 2.4 `public/style.css`

- `.ws-dd .dd-label { max-width: 160px; }`（目录名省略号；`.dd-label` 已有 ellipsis）。
- `@media (max-width: 620px)`：`.ws-dd .dd-label { max-width: 96px; }`、`.branch-dd:not(.ws-dd) .dd-label { max-width: 150px; }`，保证两个控件在 390px 宽同排不溢出。
- `#ws-ro` 沿用 `.branch-ro`，不需要新样式。

### 2.5 `README.md`

「Git 分支」一节补一条：新会话分支行最左侧可选工作区、默认上次使用的目录、会话开始后只读。

---

## 3. 时序 / 竞态

| 场景 | 行为 |
| --- | --- |
| 点左栏「新对话」 | `state.cwd` 不变 → 下拉默认停在该工作区 |
| 选另一个工作区 | 当帧切顶栏/左栏/分支行；文件树后台刷新；输入框文字保留 |
| 点发送 | `state.running = true` → 下拉立刻变只读项；`thread/start` 用发送前的 `state.cwd` |
| 发送失败、会话未建立 | 失败分支恢复下拉，可重新选目录再发 |
| 打开历史会话 | `applyResumeSettings` 先 `setCwd(thread.cwd)`，随后只读显示该目录 |
| 非 Git 仓库的新会话 | 分支行只显示工作区控件；历史会话仍整行隐藏 |
| 发送过程中用户点菜单 | 菜单已随下拉隐藏，无法切换 |

---

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/workspaces.js`（新） | `workspaceChoices` |
| `public/workspaces.test.mjs`（新） | 顺序/隐藏/不存在/补当前/去重/根目录 |
| `public/index.html` | `#dd-workspace` + `#ws-ro` |
| `public/app.js` | `ddWorkspace` 初始化、`selectComposerWorkspace`、`paintWorkspacePick`、`updateMetaRow`、发送前后重画、增删工作区重画 |
| `public/style.css` | `.ws-dd` 标签宽度与窄屏规则 |
| `README.md` | 工作区下拉说明 |

---

## 5. 验收标准

1. 先写 `public/workspaces.test.mjs`（实现前跑红）；`node --test public/*.test.mjs` 全绿。
2. Git 仓库新会话：分支行最左侧是「工作区」下拉，默认当前目录；菜单显示所有已保存工作区（目录名 + 完整路径），隐藏/不存在的不出现。
3. 选另一个工作区：左栏该项高亮并展开、顶栏副标题、分支下拉、右栏文件树与变更都切过去；输入框里已输入的文字还在。
4. 发送首条消息后：下拉变只读（文件夹图标 + 目录名，悬停完整路径）；发送失败则恢复下拉。
5. 非 Git 工作区新会话也能选工作区；非 Git 历史会话不出现新行。
6. 打开历史会话：只读显示该会话自己的工作区。
7. 240px 侧栏 + 390px 视口：分支行两控件不溢出，长目录名省略号。
8. `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过（后端未改）。

---

## 6. 我自己定的点（不认同可推翻）

1. **「最后一个工作区」按上次使用理解**（`state.cwd`，启动时从 `localStorage.cwd` 恢复），不是「列表里最后添加的那个」。
2. **非 Git 的新会话也显示这一行**：否则非 Git 目录没法在发消息前切换；历史会话保持原样，避免给所有旧会话都加一行。
3. **只读项只显示目录名**，完整路径放 `title`，和分支只读项的信息密度一致。
4. **切工作区不重载草稿**：输入框内容原样保留，换目录后继续输入会存到新目录的草稿键下。

---

## 7. 验收记录（2026-12-11）

- `node --check public/app.js` 通过；`node --test public/*.test.mjs`：113/113 通过（含新增 `workspaces.test.mjs` 6 例，先红后绿）。
- `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过；已 `install -m 755 cdx /usr/local/bin/cdx`，`cdx --version` → `cdx 0.15.3 (codex web)`。
- 根目录兜底：`baseName('/') === '/'`，只读项与下拉 label 一致。
- 浏览器侧像素验收（240px + 390px 同排不溢出、菜单样式、发送后只读）留待人工在真实窗口中确认。
