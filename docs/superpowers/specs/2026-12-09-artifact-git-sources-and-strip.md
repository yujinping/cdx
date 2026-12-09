# 规格：产物来源扩展（Git 差分）+ 输入框上方产物坞

> 状态：**代码已交付，待人工验收**（v3）· 2026-12-09（实现 2026-12-10） · 扩展 `2026-12-09-reply-artifact-links.md`（0.9.8 已交付）
> 只补「候选来源」与「产物入口」；行内链接、右栏预览、右键「打开方式」全部复用。
>
> 注（2026-12-10）：§3 的产物坞与「全部产物」弹窗已由 `2026-12-10-artifacts-as-tab.md` 取代为一级 tab；候选来源、排序、持久化不变。

---

## 0. 问题证据

本次会话 611 个 item 里 `fileChange = 0`：

```
commandExecution 330 · reasoning 234 · agentMessage 17 · userMessage 13
imageView 8 · webSearch 4 · subAgentActivity 4 · collabAgentToolCall 1
fileChange 0
```

`collectArtifacts()` 只认 `fileChange`（kind=add）与 `imageGeneration`，候选集为空 → 正文里的 `docs/…md`、`public/team.js` 全部匹配不到 → 没有链接，也没有产物列表。

根因：本轮所有文件都是 shell 写出来的（`cat >`、`python3 - <<EOF`、`install`、`go build`），Codex 只在 `apply_patch` 时产出 `fileChange`；`commandActions` 也只有 `read / listFiles / search / unknown`，拿不到写目标。

---

## 1. 目标 / 非目标

**目标**

1. 回合内**任何方式**产生的文件都算产物：编辑器改动（已有）+ shell 写入 + 图片生成。
2. 输入框上方常驻一条**产物坞**：一眼看到本轮产物，点击直达右栏预览。
3. 「全部产物」弹窗：按回合分组、可滚动，能翻更早的产物。
4. **Markdown 文档优先**：坞与弹窗里 `.md` 永远排在最前，代码/图片次之。
5. 刷新页面后仍能看到产物（持久化）。
6. 不增加模型调用（0 token）。

**非目标**

- 不做全仓库文件索引 / 「引用任意文件都能点」。
- 不解析 shell 命令里的重定向目标（不可靠，见 §2.4）。
- 不改 `/api/git/status` 后端实现。

---

## 2. A：Git 工作区差分作为候选来源

### 2.1 数据

复用现有 `GET /api/git/status?cwd=<state.cwd>`：

```json
{ "ok": true, "repo": true, "cwd": "/repo",
  "files": [{ "path": "docs/spec.md", "index": ".", "worktree": "M", "untracked": false, ... }] }
```

`files[].path` 相对 `state.cwd`，与右栏「变更」面板同一份数据、同一套路径语义。

### 2.2 快照点

| 时机 | 动作 |
| --- | --- |
| `turn/started`（当前会话） | 记录 `S0 = Map(path → 状态指纹)` |
| `turn/completed` / `turn/failed`（当前会话） | 取 `S1`，差分得到本轮产物，写产物坞并持久化 |

- 状态指纹：`untracked ? '?' : index + worktree`，避免把上一轮的遗留改动重复算进本轮。
- 连续两轮之间没有提交也能正确工作：第二轮 `S0` 就是第一轮的 `S1`。

### 2.3 差分规则

```
产出 = path ∈ S1 且 (path ∉ S0 或 指纹变化)
删除 = path ∈ S0 且 path ∉ S1   → 从结果移除
```

- 按用户确认：**不增加任何复杂度**。用户在同一轮手动改的文件也会被算进来——git 分不清来源，但这就是「本轮工作区变化」，符合预期。
- 非 git 仓库、git 报错：跳过 A，退回只用 `fileChange`（当前行为），不阻塞回合收尾。

### 2.4 为什么不用「解析命令」

`commandActions` 只有 `read / listFiles / search / unknown`，没有 write；靠正则解析 `> file`、`tee`、`install` 会漏掉 heredoc、脚本内部写文件、`go build -o`。Git 差分是**结果导向**的，不依赖模型怎么写命令。

### 2.5 合并

本轮候选 = `fileChange(add)` ∪ git 差分 ∪ `imageGeneration`，按归一化绝对路径去重，`D` 优先移除。

---

## 3. B：输入框上方的产物坞

### 3.1 位置

`#composer-wrap` 内、`#queue` 之前，与输入框同宽（`max-width: 900px` 居中）：

```
┌ 产物 3   第 4 轮 · 21:42 ──────────────────────────  全部 12 ⌄ ┐
│  ⧉ 子智能体任务切换器.md   ⧉ 产物来源规格.md   ⧉ agent-view.png  +2 │
└─────────────────────────────────────────────────────────────────┘
┌ 给 Codex 派个活… ──────────────────────────────────────────────┐
```

- 坞显示**最近一次产出产物的回合**（已确认）：下一轮没有产物时，坞不会凭空消失；运行中的回合仍显示上一轮的产物。
- 没有产物 → 整个坞不渲染（不占位）。
- 坞左侧标签：`产物 N`；右侧按钮：`全部 M`（M = 会话内全部产物数，M > N 时才出现）。

### 3.2 坞内排序与截断（Markdown 优先）

排序权重：

1. `md / markdown / mdx`（文档）——最前，且图标用文档样式
2. 图片（`png/jpg/svg/…`）
3. 其它（代码、文本、未知）

- 坞内展示**全部产物**（已确认），按上面的权重排序，md 永远排最前。
- 默认最多 5 个 chip，超出显示 `+N`；点 `+N` 展开为两行（仍不横向滚动）。
- chip：`类型图标 + 文件名`（basename），`title` 给完整路径。
- 灰底的 `+N` 也是按钮，展开后变成「收起」。

### 3.3 「全部产物」弹窗

点 `全部 M` 打开（复用现有 `.dialog` 样式；宽 560px，最大高 60vh，内部滚动）：

```
┌ 全部产物                                             ✕ ┐
│ 第 4 轮 · 21:42                                        │
│   文档                                                 │
│     ⧉ 子智能体任务切换器.md        docs/superpowers/… │
│     ⧉ 产物来源规格.md              docs/superpowers/… │
│   图片                                                 │
│     ◧ agent-view.png               /tmp/cdx-drill/…   │
│ 第 3 轮 · 20:58                                        │
│   文档                                                 │
│     ⧉ team-agents-and-thinking-ui.md …                 │
└────────────────────────────────────────────────────────┘
```

- 按回合倒序；每个回合内先「文档」，再「图片」，最后「其它」。
- **同一路径只出现一次**：归到它最近一次产出的回合，避免 60 轮里同一文件反复刷屏（见 §5）。
- 行点击：**关闭弹窗 + 右栏预览**（已确认），焦点回到 `全部` 按钮。
- 行右键：现有「打开方式」菜单（弹窗内定位）。
- 空状态：`还没有产物`；只读提示：`产物来自本机工作区，不调用模型`。

### 3.4 交互与无障碍

| 操作 | 行为 |
| --- | --- |
| 单击 chip / 弹窗行 | 右栏预览 |
| 右键 chip / 弹窗行 | 「打开方式」菜单 |
| `Esc` | 关闭弹窗（不关闭右栏） |
| 键盘 | chip、`+N`、`全部` 都是 `<button>`，Tab 可达，Enter/Space 触发 |
| 焦点 | 弹窗打开后焦点进入第一个可点行；关闭后回到 `全部` 按钮 |

- 坞与弹窗都不进入「复制消息」的文本，不参与 Markdown 渲染。

### 3.5 与行内链接的关系

同源：行内链接是「正文提到的产物」，坞与弹窗是「本轮/历次产物的全集」。两者共用同一份候选集合与预览入口。

---

## 4. 持久化

Git 差分是「当时」的快照，重放会话时无法重算，所以回合结束时持久化：

```js
localStorage['art:<threadId>'] = [
  { turnId, at: 1796822394000, paths: ['/abs/a.md', '/abs/b.js'] },  // 新的在前
  …
]
```

- 每个会话保留最近 **60 个回合**，超出丢最旧。
- 载入历史：先用持久化数据渲染坞与弹窗，再与历史 `fileChange` 产物合并去重；没有记录的旧回合只显示 `fileChange` 产物（等同 0.9.8）。
- 删除会话时一并清除 `art:<threadId>`。
- 路径可能已被删除：点击走右栏已有「文件不存在」错误态，不额外校验（避免每个 chip 一次 IO）。

---

## 5. 边界

| 场景 | 行为 |
| --- | --- |
| 用户本轮手动改文件 | 计入（无额外实现成本） |
| 本轮新建后又删除 | 不在 `S1`，不显示 |
| 重命名 | 显示新路径；旧路径的 `D` 按规则移除 |
| 多个子智能体同时写文件 | 都发生在父回合内，计入父回合 |
| 非 git 仓库 / 未装 git | 只用 `fileChange` + `imageGeneration` |
| `.gitignore` 忽略的（`dist/`、`node_modules/`） | **不列入**（用户已确认） |
| 产物超过 200 个 | 坞只渲染 5 + `+N`；弹窗可滚动；数据层不截断（`git/status` 自带上限） |
| 仓库极大、`git status` 慢 | 每回合仅 2 次调用，接口已有 `gitMaxFiles` 截断 |
| 产物在工作区外（`/tmp`、`/usr/local/bin`、`~/.codex`） | **不列入**：既不进 git 差分，右栏也预览不了（`/api/file` 只允许工作区内） |
| 生成图片落在工作区外 | 仍按 0.9.8 的规则进入候选，但点击会得到右栏「文件不存在」错误态 |

---

## 6. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/artifacts.js` | 新增 `snapshotGitFiles(payload)`、`diffGitArtifacts(before, after, cwd)`、`mergeArtifacts(...)`、`sortArtifactsForDock(list)`（md 优先）、`serializeArtifactTurns/parseArtifactTurns`（含 60 回合裁剪）；纯函数 |
| `public/app.js` | `turn/started` 存快照；`turn/completed` 差分 → 写坞 + 持久化；`#composer-wrap` 渲染产物坞；「全部产物」弹窗；行内链接候选合并 git 产物；`openFileRef` 复用 |
| `public/index.html` | `#composer-wrap` 内新增 `#artifact-dock`；页面级 `#artifact-dialog` |
| `public/style.css` | `.artifact-dock` / `.artifact-chip` / `.artifact-dialog`（含浅色主题、375px） |
| `public/artifacts.test.mjs` | 差分、合并、md 排序、持久化裁剪单测 |
| `internal/*` | 不改 |

---

## 7. 验收标准

1. 一轮里用 shell 创建 2 个 `.md`、`apply_patch` 改 1 个 `.js` → 输入框上方出现产物坞，**两个 md 排在最前**，`.js` 在后。
2. 正文提到这些文件名 → 行内链接同时出现（同一份合并结果）。
3. 点 `全部 N` → 弹窗按回合分组、可滚动；组内文档在前；点行 → 弹窗关闭 + 右栏预览。
4. 刷新页面 → 坞与弹窗内容仍在（持久化）；没有持久化记录的旧回合只显示 `fileChange` 产物。
5. 删除产物文件再点 chip → 右栏显示「文件不存在」，不白屏。
6. 非 git 仓库 → 坞只含 `fileChange` 产物，不报错；`.gitignore` 忽略的文件不出现。
7. `dist/` 下的构建产物不出现。
8. 375px：坞与弹窗不横向溢出；弹窗可滚动；键盘可达。
9. `node --test public/*.test.mjs`、`go test ./...` 通过；全程无模型调用。

---

## 8. 决策记录

已确认（2026-12-09）：

1. 坞内展示全部产物，md 永久优先排序。
2. 坞的范围 = 最近一次有产物的回合。
3. 弹窗点一行 → 关闭弹窗 + 打开右栏预览。

以下两点我先按默认值定了，若不认同可推翻（不影响其余设计）：

4. **同一路径在弹窗里只出现一次**，归到最近一次产出的回合；理由是 60 轮里同一文件反复出现会把清单刷成变更日志。若更想看「每轮产出历史」，改成按回合重复列出即可。
5. **只统计工作区内、git 可见的文件**；`/tmp`、`/usr/local/bin`、`~/.codex` 下的产物不进列表——它们既不在 git 差分里，右栏也预览不了。
