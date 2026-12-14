# 手机端工作区行常驻「⋯」操作按钮

> 状态：**已批准并实现** · 2026-12-14 · 只改前端（`public/`）+ 使用文档
> 批准：2026-12-14 — 用户确认「批准」，按本 spec 实现
> 范围：左栏工作区行的操作入口；桌面鼠标交互不变
> 来源：用户反馈「iPhone Safari 上左栏工作区的右键菜单打不开，长按也不行」，并在两个方案中选择「移动端加常驻 ⋯ 按钮」

**一句话：** 在触屏 / 窄屏下给每个工作区行加一个常驻的「⋯」按钮，点它打开与鼠标右键完全相同的 `dirMenuItems()` 菜单，不再依赖 iOS 不支持的 `contextmenu`。

---

## 1. 问题与现状

- 左栏工作区菜单只绑定了 `contextmenu`：`public/app.js:8597`（`#ws-tree` 监听器），菜单项来自 `dirMenuItems(path, true)`（`public/app.js:2342`）：**置顶 / 取消置顶** + **在 Finder（资源管理器 / 文件管理器）中显示**。
- iOS Safari 长按普通元素**不会派发 `contextmenu`**（iOS 13 起仍如此），且 `.ws-row` 设置了 `user-select: none`（`public/style.css:357`），长按连系统选择菜单也不会出现，所以手机上该菜单没有任何入口。
- 行内「＋ / ✕」只在 `:hover` 时显示（`public/style.css:417-420`），触屏上依赖 Safari 的粘滞 hover，不可靠；工作区级「置顶 / 移除」实际不可达。
- 会话条目已有成熟的移动端做法：`.thread-item .row-menu` 在 `≤820px` 常驻（`public/style.css:2398`），点开 `openThreadMenu()`（`public/app.js:3964`）。
- `openCtxMenu()`（`public/app.js:2230`）用视口坐标定位并夹取，菜单本身在手机上可正常显示；「打开方式」按钮已经用 `rect.left, rect.bottom + 4` 定位（`public/app.js:2710-2718`），可直接复用。

## 2. 目标 / 非目标

**目标**

1. 触屏 / 窄屏下，每个 `.ws-row` 右侧常驻一个「⋯」按钮（与会话条目视觉一致），无需长按。
2. 点「⋯」打开与桌面右键**同一份** `dirMenuItems(path, true)` 菜单，位置贴着按钮、夹在视口内；点菜单项、点外部、按 Esc、窗口失焦都能关闭。
3. 点「⋯」不触发行展开/收起，不切工作区，不收起侧栏抽屉。
4. 桌面鼠标交互零变化：不显示「⋯」，仍是 hover 出「＋ / ✕」+ 右键菜单。

**非目标**

- 不改 `contextmenu` 监听器与 `dirMenuItems()` 的菜单内容。
- 不实现长按手势，不引入 touch 计时器。
- 不改会话条目「⋯」、右栏文件树/变更/产物的右键菜单。
- 不做菜单键盘焦点管理（与现有右键菜单一致）。
- 不改「＋ 在此目录新建会话」「✕ 从列表移除」的语义。

## 3. 方案（已选 B）

| 方案 | 内容 | 权衡 |
| --- | --- | --- |
| A | 给 `.ws-row` 加长按：`pointerdown` + 500ms 计时，移动/抬起取消 | 符合「长按」直觉，但要和抽屉滑动、`draggable` 拖拽抢事件，误触与取消逻辑复杂 |
| **B（采用）** | 触屏 / 窄屏常驻「⋯」按钮，点开同一个菜单 | 与会话条目一致、可发现、无手势冲突；代价是行内多一个按钮 |

用户已明确选择 B。

## 4. 交互细节

### 4.1 显示规则

- 默认（桌面鼠标）：`.ws-menu-btn { display: none; }`，桌面视觉与现在完全一致。
- 触屏 / 窄屏：`@media (max-width: 820px), (pointer: coarse)` 下：
  - `.ws-acts { display: flex; }`（常驻，不再依赖 hover）；
  - `.ws-meta { display: none; }`（给按钮让位，和桌面 hover 时的处理一致）；
  - `.ws-menu-btn { display: inline-flex; }`；
  - 「＋ / ✕」保持可见，不删除现有入口（最保守解释：不因新增按钮而拿走原有功能）。
- 按钮沿用 `.mini` 的 20-22px 点击区，字符为 `⋯`（U+22EF，与会话条目一致）。

### 4.2 行内结构

`paintWorkspaces()`（`public/app.js:1715`）的 `.ws-acts` 末尾追加：

```html
<button class="mini ws-menu-btn" data-act="ws-menu" data-path="${esc(g.path)}"
        title="工作区操作" aria-label="工作区操作" aria-haspopup="menu"
        aria-expanded="false">⋯</button>
```

`data-act` 保证 `pointerdown` 时已有的 `wsPressAct` 会阻止拖拽启动（`public/app.js:8603`）。

### 4.3 点击处理

`#ws-tree` 的 click 处理器（`public/app.js:8691`）在 `new-in` / `hide` 分支旁增加：

```js
if (act.dataset.act === 'ws-menu') {
  e.stopPropagation();                       // 防止 document click 立即关掉刚打开的菜单
  const rect = act.getBoundingClientRect();
  act.setAttribute('aria-expanded', 'true');
  openCtxMenu(rect.left, rect.bottom + 4, dirMenuItems(p, true));
  return;
}
```

- 该分支必须先于末尾「`.ws-row` 整行 toggle」逻辑返回，避免点「⋯」顺带收起工作区。
- `openCtxMenu()` 自带视口夹取；按钮靠近右缘时菜单自动左移，靠近底部时上移。
- 关闭：复用 `hideCtxMenu()`（`public/app.js:2052`）与现有 document click / Esc / resize / blur 监听；`hideCtxMenu()` 追加清理 `.ws-menu-btn[aria-expanded="true"]`，保持 `aria-expanded` 同步。

### 4.4 菜单内容

不变，仍是 `dirMenuItems(path, true)`：

- 未置顶：**置顶**
- 已置顶：**取消置顶**
- **在 Finder / 资源管理器中显示**（按 `boot.platform` 生成文案；在手机上操作的是服务端所在机器，行为与桌面右键一致）

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/app.js` | `paintWorkspaces()` 增加 `ws-menu` 按钮；`#ws-tree` click 增加 `ws-menu` 分支；`hideCtxMenu()` 清理按钮 `aria-expanded` |
| `public/style.css` | 新增 `.ws-menu-btn` 默认隐藏；在 `@media (max-width: 820px), (pointer: coarse)` 中常驻 `.ws-acts`、隐藏 `.ws-meta`、显示 `.ws-menu-btn` |
| `public/wsrow-menu.test.mjs`（新） | 静态断言：按钮标记、click 分支、媒体查询规则（沿用 `phone-landscape.test.mjs` 读源码的测试方式） |
| `docs/usage.md` | 「移除工作区」一条补充：手机上点行尾「⋯」可打开工作区菜单（置顶 / 取消置顶 / 在文件管理器中显示） |
| 本 spec | — |

## 6. Rulings（按最保守解释）

1. 触屏笔记本（`pointer: coarse`）也显示「⋯」，与现有移动端媒体查询口径一致。
2. 移动端保留「＋ / ✕」常驻可见，不把原有入口收进菜单；「⋯」只负责原本只能在右键里找到的置顶 / 取消置顶 / 显示位置。
3. 「在 Finder 中显示」在手机上保留：执行者是服务端机器，不是手机；与桌面右键行为一致，不改文案。
4. 不改 `#ctx-menu` 的 `aria-label="文件操作"`（它同时服务文件与工作区菜单），避免扩大改动面。
5. 不做长按兜底；如果以后要覆盖其他 `contextmenu` 场景，另开 spec。

## 7. 验收标准

1. **先红后绿**：先写 `public/wsrow-menu.test.mjs`，实现前 `node --test public/*.test.mjs` 失败；实现后全绿。
2. `go build ./...`、`go vet ./...`、`go test ./...` 通过（本次后端零改动）。
3. Chrome DevTools 触屏模拟 390×844：
   - 打开 ☰ 抽屉后，每个工作区行常驻显示「＋ ✕ ⋯」，线程数隐藏；
   - 点「⋯」→ 菜单出现在按钮下方且完全在视口内，含「置顶 / 取消置顶」与「在 Finder 中显示」；
   - 点「⋯」后工作区展开状态不变、抽屉不关；点菜单外或按 Esc 菜单关闭；
   - 点「置顶」→ 该工作区移到第一行并出现图钉，菜单关闭。
4. 桌面 1440×900 鼠标：工作区行不显示「⋯」；hover 仍出「＋ / ✕」；右键菜单行为不变。
5. 页面无横向溢出，工作区行高不变（按钮沿用 `.mini` 行高）。
6. 人工：iPhone Safari 真机点「⋯」即可打开菜单，无需长按。

---

## 8. 验收记录（2026-12-14 实现）

- `node --test public/*.test.mjs` → **174/174 PASS**（含新增 `wsrow-menu.test.mjs` 5 例；实现前 4 例红、1 例既有行为绿）。
- `go build ./...`、`go vet ./...`、`go test ./...` → 全绿（后端零改动）。
- CDP 冒烟（临时脚本，真实 Chrome + 触摸模拟）390×844 → **20/20 PASS**：
  - ⋯ 常驻可见、操作区 flex、线程数隐藏、无横向溢出；
  - 抽屉可开；点 ⋯ 打开菜单、菜单完全在视口内、含「置顶」与「在 Finder 中显示」；
  - 点 ⋯ 不展开/收起工作区、不关抽屉，`aria-expanded=true`；
  - 置顶后菜单关闭、第一行出现图钉；
  - 点外部 / 真实触摸点按外部均关闭菜单并复位 `aria-expanded`；
  - 桌面 1440×900：⋯ 与操作区均不显示，右键菜单仍正常弹出。
- 844×390（`phone-landscape` + 触摸）→ ⋯ 可见、操作区 flex、无横向溢出。
- 未执行：iPhone Safari 真机点按（需人工）；发版、推送、安装到 `/usr/local/bin`（按 AGENTS.md 由人工决定）。
