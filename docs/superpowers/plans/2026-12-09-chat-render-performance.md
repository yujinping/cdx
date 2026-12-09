# 会话渲染性能修复实施计划

> **面向 AI 代理的工作者：** 必需子技能：使用 superpowers:executing-plans 逐任务实现此计划。步骤使用复选框（`- [ ]`）语法来跟踪进度。本仓库没有前端测试框架，验证采用 `node --check public/app.js`、`go test ./...` 和 `go build ./cmd/cdx`；不要为了本计划新增测试框架。

**目标：** 消除长会话轮次多、单次回答长时的前端卡顿，避免把整段会话的所有 item 常驻渲染到 DOM。

**架构：** 保留完整 `thread.turns` 作为数据源，但 `#messages` 默认只渲染最近 40 轮，顶部提供“加载更早”按钮；流式回答改为向现有文本节点追加增量；文件 diff 只在 `<details>` 展开时渲染；轮次导航缓存每轮的位置，滚动时不再逐轮测量布局。

**技术栈：** 原生 ES Module、DOM API、Go 静态资源嵌入。

---

## 文件结构

- 修改：`public/app.js` — 会话窗口渲染、流式文本追加、懒渲染 diff、轮次导航缓存、滚动测量收敛。
- 修改：`public/style.css` — 增加“加载更早”按钮容器的样式。
- 不修改：`internal/web/*` — 后端继续返回完整 turns，窗口化只发生在浏览器渲染层。

## 关键约束

- `state.items` / `state.order` 只表示“已渲染窗口”，不能当作完整会话数据源。
- 需要全量数据的能力（轮次总数、本会话文件改动）改从 `state.historyTurns` 读取。
- 不改变 SSE 协议、不改变后端 API、不新增依赖。
- 每个任务完成后运行 `node --check public/app.js`。

---

### 任务 1：建立历史窗口状态

**文件：** 修改 `public/app.js`

- [x] **步骤 1：新增窗口常量与状态字段**

在 `const EMPTY_HTML` 附近新增常量，并在 `state` 对象中新增字段：

```js
const HISTORY_PAGE_TURNS = 40;

const state = {
  // ...existing fields
  historyTurns: [],
  historyLimit: HISTORY_PAGE_TURNS,
  historyStart: 0,
};
```

- [x] **步骤 2：新增窗口同步与取窗口函数**

在 `rebuildFromThread` 之前加入：

```js
function syncHistoryTurns(turns, { reset = false } = {}) {
  const next = Array.isArray(turns) ? turns : [];
  const prevLen = reset ? 0 : (state.historyTurns || []).length;
  const grew = next.length - prevLen;
  state.historyTurns = next;
  if (reset || !state.historyLimit) state.historyLimit = HISTORY_PAGE_TURNS;
  else if (grew > 0) state.historyLimit += grew;
  state.historyStart = Math.max(0, next.length - state.historyLimit);
}

function windowedTurns() {
  const turns = state.historyTurns || [];
  const start = state.historyStart || 0;
  const out = [];
  for (let ti = start; ti < turns.length; ti++) {
    out.push({ turn: turns[ti], prevTurnId: ti > 0 ? turns[ti - 1].id : null });
  }
  return out;
}
```

- [x] **步骤 3：`newThread` 重置窗口状态**

在 `newThread` 清理 `state.order = []` 的位置同时清理：

```js
state.historyTurns = [];
state.historyLimit = HISTORY_PAGE_TURNS;
state.historyStart = 0;
```

- [x] **步骤 4：语法检查**

运行：`node --check public/app.js`

预期：退出码 0，无输出。

---

### 任务 2：只渲染最近 40 轮并支持加载更早

**文件：** 修改 `public/app.js`、`public/style.css`

- [x] **步骤 1：改造 `rebuildFromThread`**

函数签名改为 `function rebuildFromThread(thread, { resetWindow = false, preserveScroll = false } = {})`。函数内先调用 `syncHistoryTurns(thread.turns || [], { reset: resetWindow })`，再遍历 `windowedTurns()`；当 `state.historyStart > 0` 时在消息列表顶部插入：

```js
function loadEarlierHtml() {
  const n = Math.min(HISTORY_PAGE_TURNS, state.historyStart);
  return `<div class="history-more"><button type="button" class="btn" data-load-earlier>加载更早的 ${n} 轮</button></div>`;
}
```

`preserveScroll` 为 true 时，渲染前记录 `scrollHeight` / `scrollTop`，渲染后恢复相对位置，不强制贴底：

```js
const box = $('#messages');
const beforeHeight = box ? box.scrollHeight : 0;
const beforeTop = box ? box.scrollTop : 0;
// ...render...
if (box) box.scrollTop = beforeTop + (box.scrollHeight - beforeHeight);
```

- [x] **步骤 2：改造 `mergeFromThread`**

先调用 `syncHistoryTurns(thread.turns || [])`，再用 `windowedTurns()` 构造 `history` 数组。保留现有的 live-only 合并和 DOM 重排逻辑，但历史来源只取窗口。

- [x] **步骤 3：新增加载更早入口**

在 `#messages` 的 click 委托里、其他 `data-` 分支之前加入：

```js
const earlier = e.target.closest('[data-load-earlier]');
if (earlier) {
  if (state.running) { toast('等当前回合结束再加载更早的消息'); return; }
  state.historyLimit = (state.historyLimit || HISTORY_PAGE_TURNS) + HISTORY_PAGE_TURNS;
  rebuildFromThread({ turns: state.historyTurns }, { preserveScroll: true });
  invalidateRailPositions();
  return;
}
```

- [x] **步骤 4：轮次总数使用完整历史**

`updateTurnCount` 改为：

```js
const n = Math.max((state.historyTurns || []).length, turnGroups().length);
```

- [x] **步骤 5：`resumeThread` 重置窗口**

`resumeThread` 中调用改为 `rebuildFromThread(thread, { resetWindow: true })`；`syncActiveThread` 保持 `rebuildFromThread(thread)`，让窗口起点随新增轮次稳定增长。

- [x] **步骤 6：增加按钮样式**

在 `public/style.css` 的消息样式区域加入：

```css
.history-more {
  max-width: 900px;
  margin: 0 auto 18px;
  text-align: center;
}
```

- [x] **步骤 7：语法检查**

运行：`node --check public/app.js`

预期：退出码 0。

---

### 任务 3：让“本会话文件改动”继续覆盖完整历史

**文件：** 修改 `public/app.js`

- [x] **步骤 1：新增完整会话变更收集器**

在 `renderSessionChanges` 之前加入：

```js
function collectAllSessionChanges() {
  const byId = new Map();
  for (const turn of state.historyTurns || []) {
    for (const it of turn.items || []) {
      if (it?.id) byId.set(it.id, it);
    }
  }
  for (const id of state.order) {
    const it = state.items.get(id);
    if (it) byId.set(id, it);
  }
  return collectChanges([...byId.keys()], byId);
}
```

- [x] **步骤 2：替换两处 `collectChanges(state.order, state.items)`**

`renderSessionChanges` 和 `sessionPathSet` 都改用 `collectAllSessionChanges()`。`sessionPathSet` 的缓存判断增加 `state.historyTurns` 引用、`state.order.length` 和最后一个 item id，避免新增轮次后缓存不失效。

- [x] **步骤 3：语法检查**

运行：`node --check public/app.js`

预期：退出码 0。

---

### 任务 4：流式回答只追加文本尾巴

**文件：** 修改 `public/app.js`

- [x] **步骤 1：新增流式文本辅助函数**

```js
function writeStreamingText(el, text) {
  const prev = el._text || '';
  if (text === prev) return;
  if (prev && text.startsWith(prev) && el._streamNode && el._streamNode.parentNode === el) {
    el._streamNode.appendData(text.slice(prev.length));
  } else {
    el.textContent = text;
    el._streamNode = el.firstChild;
  }
  el._text = text;
}
```

- [x] **步骤 2：替换 `agentMessage` 流式分支**

把 `body.textContent = text` 改为 `writeStreamingText(body, text)`。

- [x] **步骤 3：结束后清理流式节点引用**

最终 Markdown 渲染分支在 `body.innerHTML = renderMarkdown(text)` 后设置 `body._streamNode = null`，并用 `wasStreaming` 变量保留“是否需要从流式切到 Markdown”的判断。

- [x] **步骤 4：语法检查**

运行：`node --check public/app.js`

预期：退出码 0。

---

### 任务 5：文件 diff 懒渲染

**文件：** 修改 `public/app.js`

- [x] **步骤 1：`fileChange` 卡片只输出空容器**

把 `<div class="diff-wrap">${renderDiff(c.diff || '')}</div>` 改为空容器，并在 `<details>` 上补 `data-item="${esc(it.id)}"` 与 `data-ci="${i}"`。

- [x] **步骤 2：新增填充函数**

```js
function fillFileDiff(row) {
  if (!row || row.dataset.diffRendered === '1') return;
  const it = state.items.get(row.dataset.item);
  const c = it?.changes?.[Number(row.dataset.ci)];
  const wrap = row.querySelector('.diff-wrap');
  if (!wrap) return;
  wrap.innerHTML = renderDiff(c?.diff || '');
  row.dataset.diffRendered = '1';
}
```

- [x] **步骤 3：首次渲染时填充已展开的卡片**

 `paintItem` 的 `fileChange` 分支在 `node.innerHTML = ...` 后执行：

```js
for (const row of node.querySelectorAll('details.file-row[open]')) fillFileDiff(row);
```

- [x] **步骤 4：展开时填充**

在 `#messages` 初始化处注册捕获阶段监听：

```js
messages.addEventListener('toggle', (e) => {
  const row = e.target.closest?.('details.file-row');
  if (row && row.open) fillFileDiff(row);
}, true);
```

- [x] **步骤 5：语法检查**

运行：`node --check public/app.js`

预期：退出码 0。

---

### 任务 6：轮次导航缓存位置并减少滚动测量

**文件：** 修改 `public/app.js`

- [x] **步骤 1：新增位置缓存**

```js
let railTops = { sig: '', tops: [] };
function invalidateRailPositions() { railTops = { sig: '', tops: [] }; }
```

- [x] **步骤 2：重写 `updateRailActive` 的测量部分**

缓存内容坐标：

```js
const sig = groups.map((g) => g.itemId).join('|');
if (railTops.sig !== sig) {
  const base = box.getBoundingClientRect().top - box.scrollTop;
  railTops = {
    sig,
    tops: groups.map((g) => {
      const el = railNode(g.itemId);
      return el ? el.getBoundingClientRect().top - base : 0;
    }),
  };
}
const probe = box.scrollTop + 140;
let active = 0;
for (let i = 0; i < railTops.tops.length; i++) {
  if (railTops.tops[i] <= probe) active = i;
  else break;
}
```

- [x] **步骤 3：在会改变高度的交互后失效缓存**

点击原因展开、命令卡片展开、文件 details toggle、加载更早时调用 `invalidateRailPositions()`；`window.resize` 监听里也先失效再 `scheduleRailRender()`。

- [x] **步骤 4：`scrollToBottom` 只读一次布局**

```js
function scrollToBottom(force = false) {
  const box = $('#messages');
  if (!box) return;
  let dist = null;
  if (force || state.nearBottom) {
    box.scrollTop = box.scrollHeight;
    state.nearBottom = true;
    dist = 0;
  }
  updateLatest(dist);
}

function updateLatest(dist = null) {
  const box = $('#messages');
  const btn = $('#btn-latest');
  if (!box || !btn) return;
  if (dist == null) dist = box.scrollHeight - box.scrollTop - box.clientHeight;
  btn.hidden = dist < 160 || state.order.length === 0;
}
```

- [x] **步骤 5：语法检查**

运行：`node --check public/app.js`

预期：退出码 0。

---

### 任务 7：整体验证

**文件：** 无

- [x] **步骤 1：前端语法检查**

运行：`node --check public/app.js && node --check public/changes.js && node --check public/md.js`

预期：退出码 0。

- [x] **步骤 2：Go 测试**

运行：`go test ./...`

预期：所有包 PASS。

- [x] **步骤 3：构建嵌入静态资源的二进制**

运行：`go build -o /tmp/cdx-perf-check ./cmd/cdx`

预期：退出码 0，生成 `/tmp/cdx-perf-check`。

- [x] **步骤 4：静态确认没有残留全量渲染**

运行：

```bash
rg -n "collectChanges\\(state\\.order, state\\.items\\)" public/app.js
rg -n "renderDiff\\(c\\.diff" public/app.js
```

预期：第一条只剩 `collectAllSessionChanges` 内部调用；第二条不再出现在文件卡片构建代码中。

- [x] **步骤 5：人工冒烟（需要可交互会话）**

启动项目后确认：

1. 打开超过 40 轮的会话，顶部出现“加载更早的 40 轮”，消息只渲染尾部。
2. 点击“加载更早”后滚动位置保持在当前阅读位置。
3. 流式回答期间滚动跟底，历史内容较多时不出现整页白屏或长时间掉帧。
4. 折叠的文件 diff 不产生大量行节点，展开后才出现 diff。

---

## 执行记录（2026-12-09）

- `node --check public/app.js && node --check public/changes.js && node --check public/md.js`：通过。
- `go test ./...`：通过（`internal/web` 40.9s）。
- `go build -o /tmp/cdx-perf-check ./cmd/cdx`：通过。
- 临时 Node 冒烟：验证了 40 轮窗口、加载更早的窗口扩张、流式文本只追加 2 次、diff 只填充一次、会话变更合并完整历史。
- 浏览器内人工冒烟（无头 Chrome，窗口常量临时调成 5 轮以便复现）：33 轮会话只渲染 5 轮（334 / 1703 个 item），顶部出现「加载更早的 5 轮」；点击后窗口扩到 10 轮且阅读位置保持（scrollTop 300 → 14927，锚点未跳）；注入 3 个文件改动卡片，折叠时 diff 容器为空、展开后才填充；流式文本追加复用同一文本节点（childNodes 恒为 1）；全过程无 console 异常。
- 冒烟中发现并修复：窗口化后当前会话的「导出 Markdown / 导出 JSON」仍用 `state.order`，会丢掉窗口外的旧消息；新增 `fullSessionItems()` 走完整历史并补上未落库的流式条目（实测导出 1703 条 vs 窗口 334 条）。

