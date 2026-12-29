# 性能优化第一批：消息节点索引、轮次条缓存、输出上限、补全索引与静态资源缓存

> 状态：**已实现 · 已发布（v0.16.17）** · 2026-12-19 · 改 `public/`、`internal/web`、`docs/usage.md`、本 spec
>
> 目标：把长会话里最频繁的「绘制 / 滚动 / 打字 / 刷新」四条路径的重复工作去掉，并给浏览器里唯一无上限的字段（命令输出）设硬上限。不改交互与视觉；除第 3 节列出的两处可感知取舍（超长输出带省略标记、静态资源走 304 校验）外，行为不变。

## 1. 现状与证据

1. **每个流式增量都在按属性全树找节点。** `paintItem` 用 `#messages .item[data-id="..."]` 取节点（`public/app.js:7442`）；`layoutActivity` 对每个分组、每个 item 各查一次（`app.js:7845`、`7877`）；`railNode`、`applyDelta` 的尾部滚动、`reconcileMessageNodes`、`dropTurns` 同样如此（`app.js:8497`、`7327`、`7372`、`2086`）。120 轮约 2000–3000 个 `.item` 节点时，一次流式绘制就是成百上千次属性选择器扫描。
2. **轮次条每滚动一帧都重算全部消息文本。** `scheduleRailActive`（`app.js:8571`）→ `updateRailActive` → `railModel()` → `turnGroups()`（`app.js:8480`），对每条 `agentMessage` 的**全文**做 `.replace(/\s+/g, ' ').trim()`；`sessionTurnCount()` 与 `scheduleRailRender` 也走 `turnGroups()`。
3. **命令输出在浏览器里无上限保留。** `applyDelta` 直接 `it[field] = prev + delta`（`app.js:7305`、`1376`）；`mergeItem` 取较长的一份（`app.js:6605`）；只有渲染时截到 150k 字符（`app.js:7495`）。`state.items` 能通过 120 轮窗口同时持有大量命令输出，复制也读这份全文（`app.js:10588`）。
4. **`@` 文件补全每次按键都跑 `git ls-files`。** 前端 120ms 防抖（`app.js:9186`）但旧请求不取消；服务端 `Store.ListFiles`（`internal/web/store.go:576`）每次都重新执行 `git ls-files`（上限 4000 项）或受限目录遍历（600 项），不缓存，也不接收请求 `ctx`。
5. **静态资源每次都现取且不压缩。** `serveStatic`（`internal/web/server.go:386`）对所有文件写 `Cache-Control: no-store`（`:414`），无 `ETag`/`If-None-Match`、无压缩。`public/app.js` 424KB、`style.css` 148KB，`app.js` 另有 37 行静态 `import`（26 个模块）；Service Worker 是显式 pass-through（`public/sw.js`），所以每次打开/刷新都重新下载全文。

## 2. 决策与 Ruling

- **Ruling 1（本批不做虚拟化）**：只做 `id → Element` 索引与热路径替换；折叠的 activity 节点仍留在 DOM（离屏虚拟化列入后续批次）。
- **Ruling 2（输出上限的数值与语义）**：内存上限 `1 MiB`（按 JS 字符串 code unit 计）；超过 `1.5 MiB` 才裁剪一次到 `1 MiB`，避免线性增长的反复拷贝。裁剪保留**头部 64 KiB + 尾部剩余**，中间插入 `\n… 已省略 N 个字符 …\n`。折叠时长数 `N` 在 item 的 `_outputOmitted` 上累计。复制得到的就是带省略标记的文本并提示已省略；导出继续从服务器取全量，不受影响。
- **Ruling 3（静态资源用校验式缓存，不用 immutable URL）**：不改 `index.html` 与 37 个模块的导入路径；用内容哈希 `ETag` + `Cache-Control: no-cache`（每次条件校验、命中 304 无正文）+ gzip。`manifest.webmanifest` 保持 `no-store`（含 token 的 start_url）。API 全部保持 `no-store`。
- **Ruling 4（文件索引缓存范围）**：按规范化后的 cwd 缓存；TTL 10s；最多 32 个 cwd（超出淘汰最旧）；索引内容与现有限额一致（git 路径 4000 项 / walk 路径 600 项），响应形状 `{cwd, files, total}` 不变。`query` 的过滤、排序、前 50 条规则保持不变。新文件最多延迟一个 TTL 才出现在补全里。
- **Ruling 5（依赖）**：不新增第三方依赖；gzip 用 Go 标准库 `compress/gzip`。
- **Ruling 6（兼容兜底）**：节点索引未命中时允许一次属性查询并写回索引（例如别的代码路径新建了节点），保证正确性不受遗漏的创建点影响。
- **Ruling 7（行为不变）**：轮次条缓存的返回值与现在逐字段一致，不对 preview 文本做截断；`aggregatedOutput` 在未超上限时逐字节一致。

## 3. 方案

### 3.1 消息区 `id → Element` 索引（`public/app.js`）

- 新增模块内状态 `const messageNodes = new Map()` 与四个小函数：
  - `registerMessageNode(id, node)`：写入 `messageNodes`（同时保持 `node.dataset.id = id` 由调用方设置）。
  - `messageNode(id)`：取索引；若节点已 `!isConnected` 则删除；**未命中时兜底**做一次 `#messages .item[data-id="…"]` 查询，查到则写回索引（Ruling 6）。
  - `removeMessageNode(id)`：从 DOM 移除并删索引。
  - `clearMessageNodes()`：清空索引（`#messages` 整体重建时调用）。
- 接入全部现有节点创建点（当前仅 4 处）：`teamBlockFor`（`app.js:6638`）、`upsertItem`（`7283`）、`applyDelta`（`7317`）、`reconcileMessageNodes`（`7376`）。
- 热路径全部改走索引：`paintItem`、`layoutActivity` 的两处、`railNode`、`applyDelta` 的 `pre out`、`dropTurns` 的节点移除、`reconcileMessageNodes`。
- `#messages` 整体重建（`showEmpty`、`rebuildFromThread`）时调用 `clearMessageNodes()`；`dropTurns` 同步删掉被裁条目的索引项。
- 验收口径：`paintItem` / `layoutActivity` / `railNode` 内不再出现 `#messages` 属性查询；`messageNodes` 在裁剪、清空、重建后不残留。

### 3.2 轮次条模型缓存（`public/app.js`）

- 新增 `railGroupsCache`（或 `railModelCache`）与 `invalidateRailModel()`。
- `turnGroups()` 改为：缓存有效则直接返回；否则按现有规则计算后缓存。计算结果与现在完全一致（不截断、不改字段）。
- 失效点：`upsertItem`（新增/更新）、`applyDelta`、`dropTurns`、`prependTurns`、`rebuildFromThread` 开始处、`mergeFromThread` 的写入路径（经 `upsertItem` 覆盖）；这是所有会改 `state.order` / `state.items` 文本的函数。
- `railModel()`、`updateRailActive()`、`renderTurnRail()`、`sessionTurnCount()` 继续调 `turnGroups()`，自动吃到缓存；滚动帧内只做 O(组数) 的轻量比较与字符串拼接（现有 `sig` 拼接保留），不再做全文正则。
- `updateRailActive()` 在 `railTops.sig` 未变时继续走缓存位置，不新增布局读取。

### 3.3 命令输出内存上限（`public/cmdcap.js` 新建纯函数 + `public/app.js` 接入）

- 新模块导出：
  - `COMMAND_OUTPUT_LIMIT = 1 << 20`、`COMMAND_OUTPUT_HEAD = 64 << 10`、`COMMAND_OUTPUT_TRIM_AT = 1.5 * LIMIT`（取整）。
  - `trimCommandOutput(text, { omitted = 0, limit, head } = {}) → { text, omitted }`：文本 ≤ limit 时原样返回；超过则保留头 `head` 与尾部直到总长 ≤ limit（头/尾之间插入省略标记），`omitted +=` 被丢弃字符数。切点优先落在换行处，其次不在代理对中间（不拆 emoji）。
  - `appendCommandOutput(prev, omitted, delta, opts) → { text, omitted }`：`prev + delta` 未超过 `TRIM_AT` 时直接拼接（这是流式常态，零额外拷贝）；超过才调用 `trimCommandOutput` 压回 `LIMIT`。由于每丢 0.5M 字符才裁剪一次，长期摊还为 O(1)，内存硬上限 `TRIM_AT + 单次 delta`。
  - 省略标记格式固定：`\n… 已省略 N 个字符 …\n`（N 为累计 `omitted`）。
- `app.js` 接入：
  - `applyDelta` 的 `field === 'aggregatedOutput'` 分支改用 `appendCommandOutput(it.aggregatedOutput || '', it._outputOmitted || 0, delta)`，写回 `it.aggregatedOutput` 与 `it._outputOmitted`；其它字段保持原逻辑。
  - `mergeItem` 对 `commandExecution` 的 `aggregatedOutput` 取较长者后走 `trimCommandOutput`，并写回 `_outputOmitted`。
  - `paintItem` 的 command 卡片：`_outputOmitted > 0` 时在现有「已省略」提示行显示累计省略字符数；显示截断（150k）逻辑不变。
  - 复制命令卡片（`app.js:10588`）：继续读 `it.aggregatedOutput`；若 `_outputOmitted > 0`，`toast` 改为「输出过长，已省略中间部分」。
- 导出（`fullSessionItems` / `exportThread`）仍以服务端全量为准；只有尚未落库的 live 条目才会带省略标记。

### 3.4 `@` 文件补全索引缓存与取消（`internal/web/store.go`、`server.go`、`public/app.js`）

- 服务端 `Store` 新增专用字段：`filesMu sync.Mutex`、`filesCache map[string]fileIndexEntry`、`filesTTL time.Duration`（默认 10s）。`NewStore` 初始化。条目只存 `{ at, files []string }`。
- `ListFiles(ctx context.Context, rawCwd, query string)`：
  - 规范化 cwd 后，在 `filesMu` 下查缓存（TTL 内直接复用）；未命中则用现有 git `ls-files`（`context.WithTimeout(ctx, 1500ms)`，被取消就不再缓存、直接返回错误）或 `walkFiles` 构建，写回缓存并保持 len≤32（淘汰 `at` 最旧）。
  - 过滤 / 排序 / 前 50 / `total` 在内存索引上完成，与现规则完全一致；`total` 仍是索引条数（≤4000，walk 路径 ≤600）。
  - 签名改为接收 `ctx`；`handleFiles` 传入 `r.Context()`，这样前端 abort 能真正终止在跑的 `git ls-files`。
- 前端 `filePop` 增加 `ac: null`：`updateFilePop` 的防抖回调里先 `filePop.ac?.abort()` 再建新 `AbortController`，以 `signal` 发起 fetch；`catch` 里 `AbortError` 直接返回；`closeFilePop()` 同时 abort 并清空 `ac`。现有 `seq` 仍保留防旧响应覆盖。
- 验收：同一 cwd 在 TTL 内多次 `ListFiles` 只构建一次（新增文件在 TTL 后出现）；取消的请求不写缓存；快速连续输入只留最后一次请求在执行。

### 3.5 静态资源 ETag/304 与 gzip（`internal/web/server.go`）

- `Server` 新增 `staticMu sync.Mutex`、`staticAssets map[string]*staticAsset`；`staticAsset` 存 `{ data []byte, etag string, contentType string, gzip []byte }`，按资源名缓存（进程内嵌入资源只读，不会变）。
- `serveStatic` 首次访问时读取并算 `etag = W/"<sha256(data) 前 16 位 hex>"`、`contentType`（沿用现有 `mimeTypes`）；之后复用。
- 响应顺序与规则：
  - 所有静态文件保留 `securityHeaders`；`index.html` 仍加 `pageCSP`。静态文件保持无需登录（现有 `server_test.go` 的约束：半认证页面仍要能加载 `app.js`）。
  - `Cache-Control: no-cache`（可缓存但每次校验）；`ETag`；`Vary: Accept-Encoding`。
  - 请求带 `If-None-Match` 且包含该 ETag（支持列表与 `*`）→ `304`，无正文，仍带 `ETag`/`Cache-Control`。
  - 可压缩类型（`text/*`、`application/javascript`、`application/json`、`image/svg+xml` 等，按 content type 判断）且体积 ≥ 1 KiB 且 `Accept-Encoding` 含 `gzip` → 惰性生成并缓存 gzip 字节，设 `Content-Encoding: gzip` 后写出；否则写原文。
  - `manifest.webmanifest` 仍走 `serveManifest` 的 `no-store`；`/api/*` 的 `sendJSON`/`sendText`/`fail` 全部保持 `no-store`。
- 这样升级二进制后内容哈希变化 → `ETag` 变化 → 自动拿到新资源；未变时刷新只回 304。

## 4. 非目标（本批不做）

- 消息列表 / 侧栏 / 文件树的虚拟化与离屏节点释放。
- Git 状态子进程合并与缓存（`gitStatus` / `detectGitRepo` 的 9 次调用）。
- SSE 按会话过滤、delta 合并、hub 字节上限、`/api/thread-changes` 缓存上限、`thread-search` 取消。
- Markdown 缓存按字节预算与键改 hash；`activityGroups` 每秒重算；回合完成后的 `loadThreads` 去抖。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/app.js` | `messageNodes` 索引与四个辅助函数、4 个创建点接入、热路径替换、`clearMessageNodes`；`turnGroups` 缓存与失效点；`aggregatedOutput` 走 `cmdcap`、`_outputOmitted`、复制提示；`filePop.ac` 取消 |
| `public/cmdcap.js`（新建）/ `public/cmdcap.test.mjs`（新建） | 输出上限纯函数与单元测试 |
| `public/msg-node-index.test.mjs`（新建） | 静态断言：热路径无 `#messages` 属性查询、创建点均注册、清空/裁剪清索引 |
| `public/turn-rail-cache.test.mjs`（新建） | 静态断言：`turnGroups` 有缓存与失效点，滚动路径不再直接全文正则 |
| `public/file-pop-abort.test.mjs`（新建） | 静态断言：`AbortController` 接入、`closeFilePop` 取消、`AbortError` 静默 |
| `internal/web/store.go` | `Store` 文件索引缓存字段；`ListFiles(ctx, …)` 重写为缓存 + 内存过滤 |
| `internal/web/server.go` | `handleFiles` 传 `r.Context()`；`Server` 静态资源缓存字段；`serveStatic` 的 ETag/304/gzip/no-cache |
| `internal/web/store_files_test.go`（新建） | 索引缓存命中/过期、淘汰、取消不写缓存、过滤与排序规则不变 |
| `internal/web/static_cache_test.go`（新建） | ETag/304、gzip 往返、Vary、index CSP、manifest 仍 no-store、API 仍 no-store |
| `docs/usage.md` | 「内存与性能观察」补一句：超长命令输出会保留首尾并带省略标记（导出仍取全量） |
| 本 spec | 实现后补「验收记录」 |

不新增依赖，不改 `AGENTS.md` / `go.mod` / `go.sum` / 发布文件。

## 6. 测试与验收标准

1. `node --test public/*.test.mjs`：
   - `cmdcap.test.mjs`：未超限逐字不变；跨过 `TRIM_AT` 后总长 ≤ `LIMIT` 且以省略标记连接头尾；`omitted` 累计正确；重复 append 仍受上限约束；切点不拆代理对、优先换行。
   - 静态断言：`paintItem`、`layoutActivity`、`railNode` 内无 `#messages .item[data-id=…]`；4 个创建点都调用 `registerMessageNode`；`showEmpty`/`rebuildFromThread` 调 `clearMessageNodes`；`dropTurns` 删索引。
   - 静态断言：`turnGroups` 命中缓存且所有写入路径调 `invalidateRailModel`；`updateRailActive` 路径不直接 `.replace(/\s+/g, ' ')`。
   - 静态断言：`updateFilePop` 使用 `AbortController`，`closeFilePop` 取消。
2. `go test ./...`：
   - 文件索引：TTL 内第二次调用不重建（新增文件暂不可见），TTL 后重建可见；缓存超过 32 个 cwd 淘汰最旧；`ctx` 取消时返回错误且不写缓存；`files` 仍是按深度/长度/字典序的前 50、`total` 与现规则一致。
   - 静态资源：首次 200 带 `ETag`、`Cache-Control: no-cache`、`Vary: Accept-Encoding`；带匹配 `If-None-Match` 得 304 且正文为空；`Accept-Encoding: gzip` 时 `Content-Encoding: gzip` 且解压后等于原文；`index.html` 仍带 CSP；`manifest.webmanifest` 与 `/api/*` 仍 `no-store`；未认证加载 `app.js` 仍 200。
3. 手工（长会话，120 轮窗口）：
   - Chrome Performance 录「滚动 + 流式输出」5 秒，对比改动前：`Layout`/`Recalculate Style` 与长任务数下降；`cdxDiag().domItemNodes` 不变。
   - 造一个输出 > 10 MiB 的命令：页面保持可滚动，`cdxDiag()` 无对应条目的巨量文本；复制得到带省略标记文本并提示；导出仍是全量。
4. 手工：在大仓库里快速连打 `@` 补全，Network 只看到最后一次请求完成，服务端无叠加的 `git` 进程；10 秒内重复输入不重复起 `git`。
5. 手工：刷新页面，DevTools Network 中 `app.js`/`style.css` 上显示 304 或 gzip；升级二进制后刷新拿到新 `app.js`（ETag 变化）。
6. 既有测试与行为不回退：`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx`、`node --test public/*.test.mjs` 全过；手工抽查流式输出、编辑重发、团队块、文件变更、产物、会话搜索。

## 7. 风险与回退

- **节点索引失配**（内存中有索引、DOM 被别处清掉）：`messageNode()` 兜底查询并写回，且整体重建点统一 `clearMessageNodes()`；若发现问题，回退只需让 `paintItem` 等重新走属性查询。
- **轮次条缓存漏失效**：所有写 `state.items` 的入口都调用 `invalidateRailModel()`；最坏表现是轮次条标题/预览滞后，不影响消息区。可随时改回 `turnGroups()` 实时计算。
- **输出上限改变复制/导出内容**：阈值高（1 MiB）且带显式标记；导出走服务端全量不受影响。回退只需把阈值调到极大或恢复原拼接。
- **文件索引 10s 内看不到新文件**：与编辑后按 TTL 刷新一致；如反馈强烈可调小 TTL 或在文件保存事件上失效。
- **静态缓存升级后旧代码**：`index.html` 与所有模块都是 `no-cache` + 内容哈希 ETag，升级即失效；不支持 gzip 的客户端走原文，不影响功能。
- 五块互相独立，可分别提交、分别回退。

## 8. 验收记录

实现日期：2026-12-19 · 未提交、未发布、未覆盖用户既有未跟踪文件。

- **自动化测试（全部通过）**
  - `node --test public/*.test.mjs`：478 通过 / 0 失败。新增 `cmdcap.test.mjs`（6 项：上限、未超限逐字不变、头尾保留与累计省略、换行切点、代理对不拆、append 流式与长期累积）、`msg-node-index.test.mjs`、`turn-rail-cache.test.mjs`、`file-pop-abort.test.mjs`；`history-window-render.test.mjs` 中 `dropTurns` 的旧断言随契约改为 `removeMessageNode(id)`。
  - `go vet ./...`：通过。
  - `go test ./...`：全部通过。新增 `store_files_test.go`（TTL 复用/过期刷新、32 cwd 淘汰最旧、取消不写缓存、过滤/排序/total、前 50）、`static_cache_test.go`（ETag/304/列表匹配、gzip 往返、未认证静态 200、index CSP、manifest 与 API no-store）。
  - `go build -o cdx ./cmd/cdx`：通过。
- **实现落点**
  - `public/app.js`：`messageNodes` 索引与四个辅助函数，热路径与 4 个创建点接入；`#messages` 整体重建/`dropTurns` 清索引；`turnGroups()` 缓存 + 写入口 `invalidateRailModel()`；`aggregatedOutput` 走 `cmdcap`、`_outputOmitted` 展示与复制提示；`filePop.ac` 取消旧请求。
  - `public/cmdcap.js`：1 MiB 上限、64 KiB 头、1.5 MiB 裁剪阈值，头尾保留 + 固定省略标记 + 代理对/换行处理，重复 append 累计省略不含旧标记字符。
  - `internal/web/store.go`：按规范化 cwd 缓存文件索引（10s TTL、32 项淘汰），`ListFiles(ctx, …)` 接收请求上下文，取消/超时不缓存；过滤/排序/前 50/total 规则不变。
  - `internal/web/server.go`：静态资源进程内缓存（内容哈希弱 ETag、`Cache-Control: no-cache`、`Vary: Accept-Encoding`、`If-None-Match` 304、文本类 ≥1 KiB 惰性 gzip）；`index.html` 仍加页面 CSP，manifest 与 API 仍 `no-store`。
  - `docs/usage.md`：补充超长命令输出保留首尾带省略标记、导出仍取全量的说明。
- **待手工验收（需用户在长会话/大仓库环境确认）**
  - Chrome Performance「滚动 + 流式输出」对比与 `cdxDiag().domItemNodes` 不变。
  - >10 MiB 命令输出：页面可滚动、复制带省略标记并提示、导出全量。
  - 大仓库快速连打 `@` 只留最后一次请求；10s 内重复输入不重跑 `git ls-files`。
  - DevTools 确认 `app.js`/`style.css` 命中 304 或 gzip，升级后 ETag 变化取新资源。
