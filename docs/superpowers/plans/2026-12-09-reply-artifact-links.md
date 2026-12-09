# 实现计划：回复正文中的新增产物文件名 → 右栏预览链接

> 规格：[`docs/superpowers/specs/2026-12-09-reply-artifact-links.md`](../specs/2026-12-09-reply-artifact-links.md)
>
> 执行方式：subagent-driven；T1 / T2 并行，T3 依赖 T1，T4 审查。

## 全局约束

- 只改前端：`public/artifacts.js`（新增）、`public/artifacts.test.mjs`（新增）、`public/app.js`、`public/style.css`。
- **不改** `internal/**`、`public/team.js`、`public/team.test.mjs`、`public/index.html`。
- 不提交 git，不清理工作区里已有的团队功能未提交改动。
- 保持现有行为：`path:line` → 外部编辑器、`fileChange` 卡片右键、右栏 diff、Markdown 代码块。
- 所有路径展示用 `textContent` / `setAttribute`，禁止把路径拼进 `innerHTML`。
- 验证命令：`node --test public/team.test.mjs public/artifacts.test.mjs`；前端无构建步骤。

## 文件所有权（避免并行冲突）

| Task | 文件 | 可并行 |
| --- | --- | --- |
| T1 | `public/artifacts.js`、`public/artifacts.test.mjs` | 与 T2 |
| T2 | `public/style.css` | 与 T1 |
| T3 | `public/app.js` | 依赖 T1，串行 |
| T4 | 只读审查 | 依赖 T1–T3 |

## 接口契约（T1 产出，T3 消费）

`public/artifacts.js` 导出以下纯函数（不碰 DOM）：

```js
// 归一化 app-server 的 fileChange / imageGeneration 路径。
// 非法输入返回 null。
export function normalizeArtifactPath(raw, cwd)
// -> { abs, rel, base, outside } | null

// 汇总某个 turn 的新增产物；只认 add，delete 移除，update 不算。
// items: 带 _turnId 的 item 数组。
export function collectArtifacts(items, turnId)
// -> [{ abs, rel, base, outside, kind: 'add' }]

// 右栏预览分类，供「打开方式」是否提前出现使用。
export function previewKindOf(abs)
// -> 'image' | 'markdown' | 'code' | 'text' | 'unknown'

// 生成候选词：绝对路径、rel、./rel、唯一 basename；按长度降序。
export function artifactCandidates(artifacts)
// -> [{ token, artifact, kind: 'abs'|'rel'|'dotrel'|'base' }]

// 在一段纯文本里找产物提及；返回按 start 升序、互不重叠的 span。
// 边界：前后不能是 [A-Za-z0-9_./@-]；支持 :line。
export function findArtifactSpans(text, candidates)
// -> [{ start, end, artifact, line: number|null, token }]
```

## Task 1：产物识别纯函数 + 单测

文件：`public/artifacts.js`、`public/artifacts.test.mjs`

要点：

1. `normalizeArtifactPath`：去 `file://`、decodeURIComponent、相对拼 cwd、折叠 `.`/`..`、`outside` 判定、拒绝空/`\0`/超长。
2. `collectArtifacts`：`fileChange.changes[]` 用 `kind === 'add'|'added'`；`imageGeneration.savedPath`（兼容 `saved_path` / `path`，不把 imageView 算产物）；按 abs 去重；同 turn 后出现的 `delete` 移除；`update` 不加入但不清除已加入项。
3. `previewKindOf`：图片、Markdown、`codeSpecFor()`（复用 `./filecm.js`）、纯文本集合、其余 unknown。
4. `artifactCandidates`：绝对/rel/`./rel`/唯一 basename；basename 重名不生成；token 去重；长度降序。
5. `findArtifactSpans`：最长优先、非重叠、边界检查、`:line` 捕获、多次出现全部返回。
6. 测试覆盖规格 §11.1 的 8 类用例，`node --test public/artifacts.test.mjs` 全绿。

验收：模块无 DOM/network 依赖；单测通过；导出签名与上面的契约完全一致。

## Task 2：样式

文件：`public/style.css`

要点：

1. `.artifact-ref`：沿用 `a.fileref` 的链接色与 1px 虚线下边；hover 提亮；`cursor: pointer`。
2. `a.artifact-ref > code`：保留行内 code 背景/字号，不出现双下划线。
3. `.artifact-openwith`：11px 等宽小胶囊，`margin-left: 4px`，`vertical-align: baseline`，默认 `opacity: .72`，hover/focus 到 1；`aria-haspopup` 由 JS 加。
4. `:root[data-theme="light"]` 下对比度可读；`focus-visible` 用现有 token。
5. 不改其它选择器，不引入变量重命名。

验收：`git diff public/style.css` 只增加上述规则；无重复/覆盖现有 `.fileref`。

## Task 3：app.js 集成（依赖 T1）

文件：`public/app.js`

按顺序完成：

1. 导入 `artifacts.js` 的 5 个函数；保留 `isCommentary` 现有导入。
2. `upsertItem()`：在 merge 之后、首次 paint 之前写入 `merged._turnId = turnId`；`fileChange` / `imageGeneration` 更新时递增 `artifactVersion` 并清对应 turn 缓存，调度 `relinkTurnArtifacts(turnId)`。
3. 产物缓存：`artifactsForTurn(turnId)` 返回 `{ list, candidates }`；items 来自 `state.order`。
4. `paintItem()` 的 `agentMessage` 最终回复分支：`renderMarkdown` 后先 `linkifyArtifacts(body, turnId)`，再 `linkifyFileRefs(body)`，最后高亮；`commentary` 不挂。
5. `linkifyArtifacts()`：TreeWalker 跳过 `pre/a/button/.code-block-inner/.diff/.cmd-card`；行内 `code` 仅整段匹配时替换；用 `createElement`/`textContent` 建 `a.artifact-ref`；`previewKindOf` 为 unknown 或 `outside` 时，紧跟插入 `.artifact-openwith` 按钮（`data-copy-skip`）。
6. `openArtifact(path)`：无 cwd 时 toast；否则 `openFileViewTab(path)`。
7. `markUnpreviewable(path)` + `unpreviewable` Set：右栏 400/404/413/415 或加载失败时记录，并给正文里同路径所有链接补「打开方式」；右栏错误态 `fp-empty` 里也放同款按钮。
8. 事件委托：点击 `a.artifact-ref` → `openArtifact`；点击 `.artifact-openwith` → `openCtxMenu(rect.left, rect.bottom + 4, fileMenuItems(path))`；右键 `a.artifact-ref` → 同一个 `fileMenuItems(path)`。
9. 复制消息：克隆 `.msg-body`，移除 `[data-copy-skip]` 后再 `innerText`，避免剪贴板出现「打开方式」。
10. `relToRoot()`：`fp.root` 为空时回退 `state.cwd`，保证 `fileMenuItems` 的「添加到会话」写相对路径。
11. `relinkTurnArtifacts(turnId)`：对该 turn 已完成的非 commentary `agentMessage` 重渲染并重新挂链。

验收：

- 新建 md / 图片 / 代码文件，最终回复里的文件名可点，右栏打开。
- pdf / zip / bin 等未知类型链接后出现「打开方式」，菜单与文件树右键一致。
- 点击二进制文件右栏报错后，正文链接后补出「打开方式」。
- `src/app.js:42` 仍走外部编辑器；代码块不挂链；复制消息不含按钮文案。
- 刷新/历史回放一致，无重复按钮、无嵌套链接。

## Task 4：独立审查

只读审查 T1–T3 的 diff 与规格，重点：

1. 是否只在最终回复挂链；commentary/流式/代码块是否被误改。
2. 路径归一化与边界匹配是否会链错文件；重名 basename 是否被排除。
3. 「打开方式」是否真的复用 `fileMenuItems()`，位置/键盘/aria 是否可用。
4. 历史回放 `_turnId` 是否在首次 paint 前就位；fileChange 晚到是否重链。
5. XSS/路径注入/工作区外访问。
6. 运行 `node --test public/team.test.mjs public/artifacts.test.mjs`，报告结果。

输出：按 Critical / Important / Minor 分级的问题清单；没有问题的项明确写「通过」。不要直接改代码。

## Task 5：控制器最终验证

- 跑单测；`go build ./cmd/cdx`（不改 Go，但确认前端资源嵌入仍编译）。
- `git diff --check`。
- 手工核对至少 3 条降级路径（若无法启动服务，记录未验证项）。
