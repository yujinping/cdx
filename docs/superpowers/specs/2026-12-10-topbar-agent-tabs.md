# 规格：顶栏底部的主智能体 / 子智能体 Tab 条

> 状态：**形态部分已被 `2026-12-10-single-tab-agent-switch.md` 取代**（右侧子智能体 tab → 单一「会话」tab + 菜单）· 2026-12-10
> 状态模型（§3）、回放视图、5s 状态刷新沿用已交付实现，不改。

**一句话：** 顶栏底部加一条 tab 行，左边固定「会话」，有子智能体时右边出现一个带状态点的子智能体 tab，点它弹菜单切换；没有子智能体时只剩「会话」。

---

## 0. 为什么换掉胶囊

| 胶囊（0.10.x） | 问题 |
| --- | --- |
| `◧ 2 个任务 · 1 进行中` 挤在标题右侧 | 与标题抢横向空间，长标题被挤得更短 |
| 只有点开才知道有谁 | 收起状态看不到任务标题，也看不到单个任务的状态 |
| 浮层挂在 `#topbar` 内 | `backdrop-filter` 形成层叠上下文，菜单会被消息区 / 右侧栏压住（0.10.1 / 0.10.2 连修两次） |
| 入口是「状态条」 | 语义上是导航（主会话 ↔ 子智能体），应该长得像 tab |

Tab 行的好处：常驻、可预期、状态与导航合一，且天然不受「浮层被压住」影响——行本身是文档流，只有菜单是浮层。

---

## 1. 目标 / 非目标

**目标**

1. 顶栏底部常驻一条 tab 行：左侧「会话」，右侧至多一个子智能体 tab。
2. 子智能体 tab 显示任务标题 + 状态点；多个子智能体时附一个淡色 `+N` 提示。
3. 点「会话」回主会话；点子智能体 tab 弹菜单，菜单里切到任意子智能体。
4. active 态跟随当前视图，键盘可达。
5. 顶栏增高后，右侧文件栏与消息区不重叠。

**非目标**

- 不做每个子智能体一个并排 tab（4 个以上会挤，且与右侧文件栏抢宽度）。
- 不改回放视图内部（面包屑、最终答复、过程）。
- 不改子智能体数据的采集方式（仍是 `collabAgentToolCall` / `subAgentActivity`）。
- 不给主会话 tab 显示会话标题（固定「会话」两个字）。

---

## 2. 位置与形态

`#topbar` 变成两行，tab 行贴在顶栏底部，成为消息区的上边界：

```
┌ ☰  会话标题                                        ⚙ ⧉ ┐
│    ~/repo/cdx · 01a25b50                               │
├────────────────────────────────────────────────────────┤
│ ▏会话▕                     统计 public 下 js 文件数 ● ⌄ +2│
└────────────────────────────────────────────────────────┘
   ↑ 永远在（active 时左侧 2px 竖线 + 文字提亮）
                                ↑ 有子智能体才出现，靠右
```

- 行高 30px，水平内边距与标题行一致（左 20px + 侧栏按钮宽度，右 100px 留给固定图标）。
- 行的 `border-bottom` 就是顶栏下边框；顶栏总高从约 57px 变成约 84px。
- 「会话」tab：固定文案，`aria-selected`，active 时 `color: var(--text)` + 底部 3px `--accent` 横线（Material tab 指示器，左右各内缩 8px、上方 3px 圆角、落在顶栏下边框上），不加底色；切换时 0.14s 淡入。
- 子智能体 tab：`状态点 + 标题（单行省略，最多占 26vw）+ ⌄ + 可选 +N`，样式同「会话」但默认 `--muted`。
- 标题取 `taskTitleOf(member)`：spawn prompt 首行（去 markdown 标记、28 字截断）→ 昵称 → agentPath 末段 humanize → 线程短 id。
- `+N` = 其余子智能体数量，`N > 0` 才显示，淡色不可单独点击（点它等于点 tab）。
- 无子智能体：只有「会话」，行不隐藏、不留空位。

---

## 3. 状态点（沿用五态）

| 状态 | 点 | 颜色 | 判定 |
| --- | --- | --- | --- |
| `pending` | 6px 圆点 | `--muted-2` | 未开始 |
| `running` | 6px 圆点 | `--accent` + 1.4s 脉冲 | 进行中 |
| `waiting` | 6px 圆点 | `--warn` | 子线程 `activeFlags` 含 `waitingOnApproval` / `waitingOnUserInput` |
| `done` | 6px 圆点 | `--ok` | 已结束 |
| `failed` | 6px 圆点 | `--danger` | 已结束 · 失败 |
| `interrupted` | 6px 圆点 | `--muted-2` | 已结束 · 中断 |

- 文字与颜色双编码；`prefers-reduced-motion` 下取消脉冲，点仍可辨。
- 悬停 `title`：`标题 · 状态 · 用时/进行中时长`。
- tab 显示哪个子智能体：回放中 = 正在看的那一个；否则 = 最近活跃的一个（`lastActiveAt` 最大）。

---

## 4. 交互

| 操作 | 行为 |
| --- | --- |
| 点「会话」（主视图） | 无动作 |
| 点「会话」（回放中） | 退出回放，回主会话；active 转回「会话」 |
| 点子智能体 tab | 打开/关闭菜单（`aria-expanded` 同步） |
| 菜单里点一项 | 关闭菜单 + 进入该子智能体回放；tab 换成该项 |
| 点外部 / `Esc` | 关闭菜单（`Esc` 优先关菜单，其次关回放） |
| `↑` / `↓` | 在菜单项间移动焦点，不切换视图 |
| `Enter` / `Space` | 打开当前聚焦的子智能体 |
| `Alt+T` | 打开/关闭菜单（不抢输入框焦点） |
| 窗口 resize | 菜单重新定位（不关闭）；tab 标题按宽度重新省略 |

菜单内容：表头 `子智能体任务  N / M`；每项两行——`状态点 + 标题` / `进行中 · 12.4s`、`用时 6.2s`、`等待确认`、`等待启动`；当前正在看的项 `aria-current="true"`。

---

## 5. 浮层：菜单必须挂到 body

**这是 0.10.1 / 0.10.2 的教训，写死在这里：**

- 菜单是单例 `#task-menu`，挂在 `document.body`，`position: fixed`，`z-index: 70`。
- 每次打开按 tab 的 `getBoundingClientRect()` 定位：默认右对齐 tab、`top = rect.bottom + 6`；右侧越界向左收，底部越界翻到 tab 上方 6px；左右各留 8px。
- 菜单宽度 `min(340px, 100vw - 16px)`；≤820px 时改为贴顶全宽（`left: 8px; right: 8px`），条目高度 ≥44px。
- 事件绑在菜单自身（委托），不依赖 `#topbar`；外部关闭用 `pointerdown` **捕获阶段** + `composedPath()` 判断。
- 关闭菜单时焦点回到子智能体 tab；打开时焦点进第一项。

---

## 6. 顶栏高度联动（必须一起改）

现在有三处硬编码 57px，顶栏增高后都会错位：

| 位置 | 现状 | 改法 |
| --- | --- | --- |
| `.filepanel` | `top: 57px` | `top: var(--topbar-h)` |
| `body.fp-open .filepanel` | `height: calc(100dvh - 57px)` | `calc(100dvh - var(--topbar-h))` |
| 移动端菜单 | `top: 56px` | 由 JS 定位（见 §5），不再写死 |

`--topbar-h` 由 JS 在 `paintHeader()` 与 `resize` 时写入 `document.documentElement.style`（`#topbar.getBoundingClientRect().height`），不靠人工算像素。

---

## 7. 数据与刷新

- 成员来源：`allTeamMembers()`（内存团队块），`taskMembers()` 补 `prompt` / `activeFlags` / `taskTitle`。
- 状态刷新：**仅菜单打开且仍有 running/waiting 时**每 5s 读一次子线程 `thread/read`（不带 turns），关菜单即停。tab 行的状态点由既有事件驱动，不额外轮询。
- 切换会话 / 新会话：清空 `taskFlags`，tab 回「会话」。

---

## 8. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/index.html` | `#topbar` 内新增 tab 行 `#agent-tabs`；删除 `#team-switch` 与页面级 `#task-menu` 占位 |
| `public/team.js` | 新增 `activeTabOf(members, viewedThreadId)`、`restCount(members, threadId)`；其余函数复用 |
| `public/team.test.mjs` | 上述两个纯函数单测（选中项决策、+N 计数、空列表） |
| `public/app.js` | `paintTeamSwitch` → `paintAgentTabs`；菜单渲染与定位、portal 到 body、键盘与外部关闭；`--topbar-h` 同步；删除 `#team-switch` 相关绑定 |
| `public/style.css` | 新增 `.agent-tabs` / `.agent-tab` / `.agent-tab-sub` / `.agent-tab-count`；菜单样式沿用 `.task-menu` 并改为 fixed；删除 `.task-switch` / `.task-trigger` / `.task-dot` 与 0.10.2 的绝对定位 |
| `internal/*` | 不改 |

---

## 9. 验收标准

1. 没有子智能体：tab 行只有「会话」，顶栏增高后右侧文件栏不压住 tab 行、消息区不重叠。
2. 派发 2 个子智能体：右侧出现一个 tab（任务首行 ≤28 字）+ 状态点 + `+2`；标题过长省略不溢出。
3. 点 tab：菜单完整可见（不被顶栏、文件栏、消息区遮挡），列出 2 项，当前项 `aria-current`。
4. 选一项：进入回放，tab 换成该项，「会话」变可点；点「会话」返回主会话。
5. 键盘：Tab 到 tab 行 → Enter 打开菜单 → ↑↓ 移动 → Enter 进入 → Esc 关菜单并回焦点。
6. 375px / 480px：tab 行不横向溢出；菜单贴顶全宽、条目 ≥44px。
7. 深浅色、`prefers-reduced-motion` 下状态可区分。
8. `node --test public/*.test.mjs` 全绿（64 + 新增）；`go build ./...`、`go test ./...` 通过。

---

## 10. 不做的事

- 不做左右分屏同时看主会话与子智能体。
- 不做每个子智能体一个并排 tab。
- 不改回放内部排版与数据请求。
- 不为「会话」tab 做右键菜单（重命名、归档等仍在左侧会话列表）。

---

## 11. 我自己定的小项（不认同可推翻）

1. 「会话」tab 在主视图点击**无动作**（不做「滚到最新」）。
2. `+N` 不可单独点击，点它等同点 tab。
3. tab 行不显示子智能体总数文字，只靠 `+N` 提示。
4. 成员顺序沿用 `sortMembers`（agentPath 序），不把 running 排前——避免状态变化时菜单跳动。
