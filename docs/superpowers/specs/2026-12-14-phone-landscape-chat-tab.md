# 规格：手机横屏把输入区移进右栏「对话」Tab

> 状态：**已批准并实现** · 2026-12-14 · 只改前端（`public/`），不动后端
> 范围：手机横屏（触屏、高度 ≤ 500px）时的右栏与输入区布局
> 来源：用户提出「右栏增加常驻『对话』Tab，默认打开，把底部输入区移进去」
> 批准：2026-12-14 — 要求同时补齐横竖屏切换适配，批准后实现

**一句话：** 手机横屏时右栏常驻，第一个 Tab 固定为不可关闭的「对话」，输入区整体搬进该 Tab 并纵向撑满；文件 / 变更 / 预览 Tab 与它并列，切回「对话」即可继续输入，退出横屏后输入区自动回到底部。

---

## 0. 现状与证据

- 手机横屏宽度通常 640–932px，超过 `820px` 断点，走的是桌面布局：左栏固定 288px，输入区仍在底部。
- 本机 headless Chrome 实测（触屏模拟、真实会话）：

| 视口 | 顶栏 | 输入区 | 消息区 |
| --- | --- | --- | --- |
| 844×390（iPhone 14 横屏） | 90px | 181px | **119px** |
| 932×430（Pro Max 横屏） | 90px | 181px | 159px |
| 667×375（SE 横屏） | 83px | 155px | 137px |

- 开右栏文件后，844×390 下主区只剩 256px 宽、消息区 93px 高，模型名被截成 `d…`。
- 根因：横屏宽度过断点，但高度只有 360–430px；底部输入区仍按桌面高度占 ~180px，消息几乎没有可读空间。
- 右栏已有完整的多 Tab 机制：`FP_BASE_TABS`（`app.js:2840`）、`fpSeedTabs`（2846）、`showFpPane`（2953）、`activateFpTab`（2984）；`fptabs.js:5` 的 `tabClosable` 已支持「常驻 Tab 无关闭按钮」。
- 右栏宽度 `--fp-w` 默认 300px（`style.css:2914`），Tab 栏高 40px（`style.css:2924`）。

---

## 1. 目标 / 非目标

**目标**

1. 手机横屏时右栏常驻，Tab 顺序为「对话 / 文件 / 变更 / 预览…」，「对话」默认选中且不可关闭。
2. 底部输入区（`#composer-wrap`，含分支行、附件、队列、模型 / 强度 / 权限、发送、toast）整体移动到「对话」Tab 内，输入框纵向撑满可用高度。
3. 选「文件 / 变更 / 预览」时输入区随「对话」Tab 一起隐藏，草稿不丢；切回「对话」继续输入。
4. 横屏下顶栏压成一行（标题 + 会话 / 产物 Tab），左栏改为 ☰ 抽屉；右栏宽 `clamp(300px, 38vw, 340px)`。
5. 退出横屏（转回竖屏 / 拉高窗口 / 接入鼠标）时输入区回底部，删除「对话」Tab，恢复进入前的右栏开合与选中 Tab；不改动用户原有的侧栏收起偏好。
6. 横屏期间右栏不能关闭：隐藏「右侧栏」开关与右栏 ✕，Esc 不关闭；避免输入区一起消失。

**非目标**

- 不改桌面宽度或竖屏手机的现有布局。
- 不改消息渲染、SSE、审批协议、工作区 / 会话数据。
- 不做横屏右栏宽度拖拽（触屏不提供 resizer）。
- 不做审批 / 新消息的自动跳 Tab 或未读徽标（本期只保证审批在左栏可见，见 4.3）。
- 不新增第三方依赖。

---

## 2. 方案比较

| 方案 | 内容 | 权衡 |
| --- | --- | --- |
| A | 横屏底部输入区压缩成单行 | 改动最小，但横向宽度没用上；键盘弹出后仍只有 ~70px 消息区 |
| B | 横屏新建独立右栏输入 dock，与文件栏并列 | 输入区高，但右栏变成两套（dock + 文件栏），文件与输入不能共存，三栏会挤爆 |
| **C（采用）** | 复用右栏多 Tab：新增常驻「对话」Tab，输入区搬进去 | 一套右栏同时承载对话与文件；Tab 切换保留草稿；复用现有 Tab / 面板机制，改动集中在 `app.js` + 一段横屏 CSS |

方案 C 的关键收益：844×390 下消息区从 119px 提升到约 347px，输入框约 217px 高；932×430 下消息区约 387px；667×375 下消息区约 292px。输入与文件共用右缘，不再出现「输入区 + 文件栏 + 侧栏」三方抢宽。

---

## 3. 横屏模式判定与进入 / 退出

### 3.1 判定

```js
const PHONE_LANDSCAPE_MQ =
  '(orientation: landscape) and (any-pointer: coarse) and (max-height: 500px)';
```

- 用 `any-pointer: coarse`：手机接鼠标 / 触控笔时仍能命中。
- `max-height: 500px` 排除平板横屏（768/820 高）和桌面窗口。
- 监听 `matchMedia(...).addEventListener('change')`，并补 `orientationchange`（Safari 旧版延迟 120ms 再读一次）。
- 进入时设置 `document.documentElement.dataset.layout = 'phone-landscape'`，CSS 全部挂在 `html[data-layout="phone-landscape"]` 下。

### 3.2 进入（`enterPhoneLandscape`）

1. 记录 `mode = { wasOpen: fp.open, prevTab: fpActiveTab()?.id }`；若 `prevTab` 是 `chat` 则记 `files`。
2. 设 dataset；`setFpFull(false)`（全屏文件页先退出）。
3. `ensureChatTab()`：`fp.tabs` 最前面插入 `{ id:'chat', kind:'chat', title:'对话' }`；若已存在则不重复。
4. 把 `#composer-wrap` `appendChild` 到 `#fp-pane-chat`（DOM 搬家，事件监听与 textarea 内容原样保留）。
5. `openFilePanel({ persist: false })`；允许「无工作区」时仅因 `chat` Tab 打开面板（见 5.3）。
6. `activateFpTab('chat', { persist: false })`。
7. `showSidebar(false)`；移除 `body.side-collapsed`（不改 localStorage），隐藏 capsule。
8. `syncTopbarHeight()`，下一帧再同步一次（Tab 行 / 顶栏换行变化后需要实测）。

### 3.3 退出（`exitPhoneLandscape`）

1. `#main.appendChild($('#composer-wrap'))`，回到 `#approvals` 之后。
2. 从 `fp.tabs` 删除 `chat`；若当前是 `chat`，优先激活 `mode.prevTab`（若仍存在），否则 `files`，`persist:false`。
3. 删除 dataset；`document.body.classList.remove('fp-chat')`。
4. 若 `!mode.wasOpen`，`setFilePanel(false, { persist:false })`；否则保持打开。进入时未写 `fp-open`，退出时也不会把「横屏强制打开」带到下次竖屏。
5. 按 `LS.get('side-collapsed') && innerWidth > 820` 恢复侧栏收起；`syncTopbarHeight()`。
6. 关闭抽屉与 backdrop。

### 3.4 状态机边界

| 场景 | 行为 |
| --- | --- |
| 竖屏加载 → 转横屏 | 右栏打开、对话 Tab 选中、输入区在右栏 |
| 横屏刷新页面 | `restoreUiShell()` 后立即进入横屏模式；`fp-open` 不因横屏被改写 |
| 横屏 → 竖屏 | 输入区回底部；若进入前右栏关着则关闭；选中回到进入前 Tab |
| 横屏下来回转屏 | 不重复插入 chat Tab；草稿保留 |
| 横屏时打开全屏文件 | 允许；切回对话 Tab 时自动退出全屏 |
| 横屏时无工作区 | 对话 Tab 可用；文件树为空，不阻塞输入 |
| 键盘弹出 | `--kb-inset` 缩小 `#app`；网格第二行变矮，输入框随栏高收缩，消息区不被输入区覆盖 |

### 3.5 横竖屏切换适配

转屏是这条流程里最容易出问题的地方：iOS 的 `orientationchange` 往往先于新尺寸生效，Safari 的 `visualViewport` 还会在键盘、地址栏伸缩时连续触发。进入 / 退出必须做成**幂等**的，并且只在媒体查询真正翻转时搬家：

1. `applyPhoneLandscape()` 每次先读 `PHONE_LANDSCAPE_MQ.matches`，与 `phoneLandscapeMode.active` 相同就直接返回；重复调用不会重复插入 chat Tab、不会重复搬 DOM、不会反复开关面板。
2. 事件源：`matchMedia(...).addEventListener('change')` 为主；`orientationchange` 后 `rAF`、250ms、600ms 各再读一次；`window.resize` 与 `visualViewport.resize` 用 120ms 防抖补读。这样 iOS 15/16 上「事件到了但尺寸还没变」的时序也能落到正确状态。
3. 搬家前后保留状态：记录 `#messages` 的 `state.nearBottom`；切换完成后若原本贴底则 `scrollToBottom(true)`，否则保持 `scrollTop`。输入框原本有焦点时，搬完在 `rAF` 里恢复焦点（不主动聚焦，避免无操作时弹键盘）。
4. 搬 DOM 前关闭所有浮层：`hideCtxMenu()`、`closeTaskMenu({ focus:false })`、`state.ddModel/ddEffort/ddPerm/ddBranch/ddWorkspace/ddUsage?.close()`，避免菜单锚点跟着节点移动后错位。
5. 进入 / 退出后各调用两次 `syncTopbarHeight()`（同步一次 + `rAF` 一次），让 `--topbar-h` 反映单行 / 双行顶栏；随后按第 3 点恢复滚动。
6. 转屏过程中不刷新页面、不重新拉会话、不清空草稿；`#composer-wrap` 只做 `appendChild` 搬家，事件监听与 textarea 值原样保留。
7. `orientationchange` 期间 `fp.full` 若为真先退出全屏；转屏后右栏仍常驻，选中状态以第 3.2/3.3 节为准。

---

## 4. 右栏 Tab 与输入区

### 4.1 Tab 规则

- `fptabs.js`：`tabClosable(kind)` → `kind !== 'files' && kind !== 'chat'`。`tabHtml` 自动给 chat 加 `no-x`、无 `✕`。
- `chat` 只由横屏模式动态插入，不写进 `FP_BASE_TABS`，不持久化到 `localStorage['codex-web:fp-tab']`。
- `activateFpTab`：`persist` 条件扩展为 `kind !== 'diff' && kind !== 'chat'`；`chat` 不触发任何取数。
- `showFpPane(kind)`：增加 `#fp-pane-chat` 的显隐，并 `document.body.classList.toggle('fp-chat', kind === 'chat')`。
- `fpRefreshTitle`：chat → 「对话」。
- `refreshActiveFpTab`：chat 直接返回。
- 关闭流程：`closeFpTab` 已用 `tabClosable` 拦住；中键 / 其他入口同样无效。

### 4.2 面板结构与 CSS

`index.html` 在 `#fp-pane-files` 前插入：

```html
<div id="fp-pane-chat" class="fp-pane fp-pane-chat" role="tabpanel" aria-label="对话" hidden></div>
```

横屏时：

- `#app` 两列：`minmax(0,1fr) var(--lp-dock-w)`；两行：`var(--topbar-h) minmax(0,1fr)`。
- `#main` 占第 1 列、跨两行；`#filepanel` 占第 2 列、第 2 行（顶栏下方），`position:relative`，宽度由网格决定。
- `--lp-dock-w: clamp(300px, 38vw, 340px)`；`--topbar-h` 初始 43px、`--topbar-row1-center: 25px`，JS 实测后覆盖。
- 顶栏右侧（面板列第 1 行）用 `body.fp-open::after` 补一块 topbar 底色，避免设置 / 右栏按钮区露出页面底色；横屏下覆盖为 `width: var(--lp-dock-w); height: var(--topbar-h)`。
- 隐藏 `#btn-files`、`#fp-close`、`.resizer`、`#btn-collapse`；显示 `.menu-btn`、`.only-mobile`。
- 顶栏 `flex-wrap: nowrap`，隐藏 `#thread-sub`；`.title-wrap` 最大 46%；`.agent-tabs` 同行右侧、允许横向滚动。

### 4.3 输入区在 Tab 内

```css
#fp-pane-chat { padding: 0; }
#fp-pane-chat #composer-wrap {
  flex: 1; min-height: 0; display: flex; flex-direction: column;
  padding: 8px 10px max(10px, env(safe-area-inset-bottom));
}
#fp-pane-chat #composer { flex: 1; min-height: 0; max-width: none; margin: 0; display: flex; flex-direction: column; }
#fp-pane-chat #input { flex: 1 1 0; min-height: 0; max-height: none; }
#fp-pane-chat .composer-foot { flex: none; }
#fp-pane-chat .branch-bar { margin: 0 0 6px; }
#fp-pane-chat .hint { display: none; }
#fp-pane-chat #toast { top: 8px; bottom: auto; right: 8px; max-width: calc(100% - 16px); }
```

- 文件 / 技能补全、模型下拉仍按原定位向上弹；`.filepanel` / `.fp-pane` 均无 `overflow:hidden`，不会被裁切。
- 输入框在 Safari 不支持 `field-sizing` 时靠 `flex:1 1 0` 撑满；Chrome 下 flex 主尺寸同样优先。
- 草稿：只隐藏 pane，不移除 DOM，切 Tab 后 textarea 值不丢；不自动聚焦，避免弹键盘。

### 4.4 审批与提示

- `#approvals` **留在 `#main`（左栏对话列）**，不搬进 Tab。这样即使正在看「文件」Tab，审批卡片仍在消息列下方可见。
- 横屏下 `#approvals` 补 `padding-bottom: max(10px, env(safe-area-inset-bottom))`；`#btn-latest` 改为 `right:16px; bottom:16px`。
- 不自动切到「对话」Tab，不在 Tab 上加未读点（列为后续可选增强）。

### 4.5 右栏永久打开的保护

- `setFilePanel(false)`：若 `fpTabById('chat')` 存在，直接 no-op（Esc、外部调用都走这里）。
- `toggleFilePanel` 同理；`#btn-files` 在横屏 CSS 中隐藏，避免误触。
- 退出横屏时先删除 chat Tab，再调用 `setFilePanel(false)`，保护自然解除。
- 横屏下 `#fp-actions` 整组隐藏（对话 Tab 不需要刷新 / 全屏 / 关闭）；切到文件 Tab 自动恢复。

### 4.6 左栏与顶栏

- `isMobile()` 增加 `|| isPhoneLandscape()`，让 ☰ / backdrop 生效。
- 横屏 CSS 复刻竖屏抽屉：`#sidebar` 固定左侧、`translateX(-100%)`，`.open` 滑入；背景遮罩沿用 `#backdrop`。
- `initSidebarCollapse` 的 resize 分支在横屏时跳过，避免把用户的 `side-collapsed` 偏好写成 `false`。

---

## 5. 实现要点

### 5.1 `public/fptabs.js`

```js
export function tabClosable(kind) {
  return kind !== 'files' && kind !== 'chat';
}
```

### 5.2 `public/index.html`

- 新增 `#fp-pane-chat`（4.2）。
- 右栏 `aria-label` 从「右侧面板」改为「对话与文件」。

### 5.3 `public/app.js`

1. 常量与状态：`PHONE_LANDSCAPE_MQ`、`phoneLandscapeMq`、`phoneLandscapeMode = { active, wasOpen, prevTab }`。
2. `isPhoneLandscape()`、`ensureChatTab()`、`removeChatTab()`、`enterPhoneLandscape()`、`exitPhoneLandscape()`、`applyPhoneLandscape()`。
3. `openFilePanel(opts)` / `setFilePanel(show, opts)` 增加 `persist` 选项；默认 `persist = !isPhoneLandscape()`。`openFilePanel` 的 cwd 检查改为 `if (!state.cwd && !fpTabById('chat')) return false;`。
4. `showFpPane` 增加 chat 与 `body.fp-chat`。
5. `activateFpTab`：chat 不持久化、不取数；切到 chat 时若 `fp.full` 则 `setFpFull(false)`。
6. `refreshActiveFpTab` / `fpRefreshTitle` 处理 chat。
7. `isMobile()` 增加横屏；`initSidebarCollapse` 横屏跳过。
8. 初始化：`restoreUiShell()` 之后调用 `applyPhoneLandscape()`；`matchMedia` change 与 `orientationchange` 绑定。
9. 进入 / 退出时关闭已打开的菜单浮层（`hideCtxMenu`、下拉 `close`），避免浮层挂在搬家的节点上。

### 5.4 `public/style.css`

- 新增 `html[data-layout="phone-landscape"]` 段：网格、面板定位、顶栏单行、抽屉、隐藏按钮、面板顶部补色。
- 新增 `#fp-pane-chat` 内输入区样式（4.3）与 `body.fp-chat .fp-actions { display:none; }`。
- 横屏下 `--topbar-h: 43px`、`--topbar-row1-center: 25px`（JS 实测覆盖）。
- 确保 `#app` 的 `100dvh - --kb-inset` 高度仍生效，网格第二行 `minmax(0,1fr)` 随键盘收缩。

---

## 6. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/fptabs.js` | `tabClosable` 支持 chat 常驻 |
| `public/fptabs.test.mjs` | chat 无关闭按钮、`no-x`、不可关闭 |
| `public/phone-landscape.test.mjs`（新） | 静态断言：`#fp-pane-chat` 占位、横屏 CSS、隐藏按钮、输入区 flex 规则 |
| `public/index.html` | 新增 `#fp-pane-chat`；右栏 aria-label |
| `public/app.js` | 横屏模式进入/退出、chat Tab、面板持久化选项、输入区搬家、顶部/侧栏适配 |
| `public/style.css` | 横屏网格与抽屉、面板定位、输入区 Tab 样式、toast / latest / approvals 微调 |
| `docs/superpowers/smoke/landscape-chat-tab-smoke.mjs`（新） | 真实 Chrome 三档横屏尺寸 + 转屏回归 |
| `README.md` | 功能列表补一句「手机横屏：输入区在右栏对话 Tab」 |

---

## 7. 验收标准

1. **先红后绿**：先写 `public/fptabs.test.mjs` 的 chat 用例与 `public/phone-landscape.test.mjs`，实现前 `node --test public/*.test.mjs` 失败；实现后全绿。
2. `go test ./...`、`go vet ./...`、`go build ./...` 通过（本次不改后端）。
3. CDP 冒烟 `landscape-chat-tab-smoke.mjs` 在 844×390 / 932×430 / 667×375 三档全部 PASS：
   - `html[data-layout="phone-landscape"]` 存在；右栏可见；首个 Tab 文本「对话」、选中、无 `.fp-tab-x`。
   - `#composer-wrap` 的父节点是 `#fp-pane-chat`；消息区高度 ≥ 240 / 300 / 230px（对应三档）；页面无横向溢出。
   - 输入草稿后切「文件」再切回「对话」，textarea 值不变。
   - `#btn-files`、`#fp-close` 不可见；对话 Tab 下 `.fp-actions` 不可见，文件 Tab 下刷新 / 全屏恢复。
   - 转竖屏：dataset 删除、chat Tab 消失、`#composer-wrap` 父节点回到 `#main`、进入前关闭的右栏重新关闭；再转横屏只出现一个「对话」Tab。
   - 连续快速横→竖→横：不出现重复 chat Tab、不重复搬家、草稿不丢；贴底时转屏后仍贴底，上翻阅读时 `scrollTop` 不跳。
4. 人工检查：横屏看文件时审批卡片仍在左栏底部可见；键盘弹出后输入框与消息区都不被遮挡；转屏后输入草稿仍在。

---

## 8. Rulings（按最保守解释）

1. 「对话」Tab 只在手机横屏存在；桌面 / 竖屏不出现。
2. 横屏右栏永久打开，关闭入口全部隐藏；这是「对话 Tab 不可关闭」的必然结果。
3. 审批卡片留在左栏，不随输入区进 Tab；不自动跳 Tab、不加未读点。
4. 顶栏横屏压成一行；左栏改抽屉，不改用户收起偏好。
5. 右栏宽 `clamp(300px, 38vw, 340px)`，触屏不提供拖拽。
6. 横屏强制打开右栏不写入 `fp-open`，避免污染下次竖屏启动状态。
7. 进入横屏默认选中「对话」；即使转屏前停在文件 Tab，也按用户要求默认回到对话。

---

## 9. 验收记录（2026-12-14 实现）

- `node --test public/*.test.mjs` → **169/169 PASS**（含新增 `phone-landscape.test.mjs` 6 例、`fptabs.test.mjs` chat 用例）。
- `go build ./...`、`go vet ./...`、`go test ./...` → 全绿（后端零改动）。
- CDP 冒烟 `docs/superpowers/smoke/landscape-chat-tab-smoke.mjs` → **21/21 PASS**：

| 场景 | 结果 |
| --- | --- |
| 844×390 横屏 | 消息区 349px、输入框 195px、无横向溢出 |
| 932×430 横屏 | 消息区 389px |
| 667×375 横屏 | 消息区 334px、无横向溢出 |
| 切文件 / 切回对话 | 草稿保留，刷新 / 全屏按钮恢复 |
| 横→竖 | chat Tab 删除、输入区回 `#main`、进入前关闭的面板重新关闭、草稿保留、消息区 606px |
| 横屏看文件→竖屏 | 面板保留在「文件」Tab |
| 快速横↔竖 | 只有一份 chat Tab、无重复搬家 |
| 焦点 | 转屏后焦点回到 `#input` |
| 脚本错误 | 无 |

- 人工截图核对：844×390 / 932×430 / 667×375 横屏、横屏文件 Tab、横屏 ☰ 抽屉。
- 未执行：发版、推送、安装到 `/usr/local/bin`（按 AGENTS.md 由人工决定）。
