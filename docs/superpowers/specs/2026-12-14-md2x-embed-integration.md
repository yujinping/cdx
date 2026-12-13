# 规格：右栏 Markdown 预览接入 md2x 嵌入式渲染

> 状态：**已批准并实现** · 2026-12-14 · 后端 `internal/web` + 前端 `public/`
> 验收记录：`internal/web/md2x_test.go` 8 组（成功/缺失/超时/渲染失败 4 例/超限/参数校验 7 例/缓存）先红后绿；`public/md2xframes.test.mjs` 5 例；`go test ./...`、`go vet ./...`、`go build`、`node --test public/*.test.mjs`（162 例）全通过。真实环境：冷 Mermaid 3.0s / 热 13ms / 越界 400；headless Chrome CDP 冒烟 11/11 ×3 次（iframe+ready、sandbox、高度、主题切换、点击拦截、切 tab、请求数、无 CSP 错误；脚本 `docs/superpowers/smoke/md2x-iframe-smoke.mjs`）；`MD2X_BIN` 指向不存在路径时前端停在基础渲染且无 UI 报错（仅浏览器网络日志记录 503）。
> 前置：md2x v1.8.11 已发布（`docs/spec/2026-12-13-embed-api.md`，本机 `md2x 1.8.11`）
> 交接来源：`md2x-embed-integration@codex` rev 2

> **修订（2026-12-14，实测）**：超时从 3s 调为 **8s**。冷启动渲染含 Mermaid 的文档需 3.2s（headless Chrome 烘焙 SVG），3s 会每次杀进程、图表缓存永远烘不热；8s 给 2.5 倍余量，回退视图已在首屏显示，慢升级不影响可读性。前端预检与后端 ctx 同步改为 8s。

**一句话：** 新增 `GET /api/md2x/preview`（text/html，独立 CSP，8s 超时，服务端缓存），前端对 `.md/.markdown/.mdx` 预览先照旧渲染 `renderMarkdown`，再异步升级为 `sandbox="allow-scripts"` 的 md2x iframe；任何失败/超时/缺失都静默停在回退视图，主题切换走 `postMessage` 不重渲染。

---

## 0. 现状与证据

- 现有预览：`public/app.js:3499` 对 Markdown 文件直接 `body.innerHTML = renderMarkdown(text)`；`MD_EXTS` 在第 3428 行附近，源码/预览切换在 8242 行。
- `loadFileViewTab`（`app.js:3560` 起）先 `GET /api/file` 拿全文，`tab._text` 缓存，刷新按 `force` 重读；`activateFpTab`（2980）切回已加载的 view tab 会复用 `_text`。
- 路由在 `internal/web/server.go` 的 `ServeHTTP` switch；路径安全逻辑在 `fileview.go:handleFileView`（`filepath.EvalSymlinks` + `filepath.Rel` 判越界）；`securityHeaders` 默认 `X-Frame-Options: DENY`、`frame-ancestors 'none'`。
- 本机实测（`cdx` 仓库 README，66 KB）：`md2x render ... --embed --meta=stderr` 15 ms 完成，stdout 纯 HTML，stderr 一行 meta JSON（`bytes/sha256/warnings/has_mermaid/diagram/embed/link_mode`），输出含 `data-md2x-embed="1"` 与 bridge 脚本、本地 `.md` 链接带 `data-md2x-href`。
- **关键约束（新发现）**：`srcdoc` 与 `blob:` 文档会继承父文档的 CSP（local scheme 的 policy container 继承），父页 `script-src 'self'` 会拦掉 md2x 的内联 bridge/Mermaid 脚本。因此 iframe 必须走真实 HTTP 响应，由该响应自带 CSP。
- 父页 CSP `default-src 'self'` 隐含 `frame-src 'self'`，同源 `/api/md2x/preview` 可被 iframe；但响应侧必须把 `X-Frame-Options` 改成 `SAMEORIGIN`、`frame-ancestors` 放成 `'self'`。

---

## 1. 目标 / 非目标

**目标**

1. 新接口 `GET /api/md2x/preview` 稳定返回可 iframe 的完整 HTML；md2x 不可用/超时/超限/输出非法时返回 JSON 错误，前端回退。
2. 前端 Markdown 预览先出基础渲染（零改动路径），md2x 成功后升级为 iframe；失败无感回退，不弹错、不阻塞预览。
3. 桥接：`ready`（记 `bridge_version`）、`height`（撑高 iframe）、`link`（工作区内 `.md/.markdown/.mdx/.dbml` 切 cdx tab）、`theme`（cdx 主题切换实时下发）。
4. 服务端缓存：同一文件（mtime+size 未变）同主题不重复跑 md2x；换主题只发消息。
5. 安全：路径必须落在请求的 `cwd` 内；iframe `sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox"`（不含 `allow-same-origin`）；md2x 子进程带 `--no-config --root <cwd> --max-output 16MiB`，不读用户配置。

**非目标**

- 不改 `renderMarkdown`、不改对话区 Markdown 渲染（仅在右栏文件预览启用）。
- 不做 `--fragment`、不做 `--sanitize`（md2x P2）；不做 DBML 文件预览（cdx 无 DBML 视图，链接只切源码 tab）。
- 不加设置项（开关/路径/超时都不进设置页）；v1 用 `MD2X_BIN` 环境变量覆盖二进制路径。
- 不做 iframe 内锚点定位、不做跨文件锚点滚动（只切 tab）。
- 不改 `/api/file` 契约。

---

## 2. 接口契约：`GET /api/md2x/preview`

查询参数：

| 参数 | 必填 | 规则 |
| --- | --- | --- |
| `cwd` | 是 | 工作区根；`NormalizePath` 后必须是存在的目录 |
| `path` | 是 | 文件绝对路径或相对 `cwd` 的路径；`EvalSymlinks` 后必须仍在 `cwd` 内；必须是普通文件 |
| `theme` | 否 | `light` / `dark`，缺省 `dark`；其他值 400 |

成功（200）：

- `Content-Type: text/html; charset=utf-8`
- `Cache-Control: no-store`（缓存由服务端做，前端每次加载带 `&v=<时间戳>` 防脏）
- `Content-Security-Policy: default-src 'none'; img-src data: blob: https: http:; style-src 'unsafe-inline'; script-src 'unsafe-inline' 'unsafe-eval' blob:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'`
- `X-Frame-Options: SAMEORIGIN`（覆盖默认 DENY）
- `X-Md2x-Version: <meta.version>`、`ETag: "<meta.sha256>"`、`X-Md2x-Warnings: <count>`

失败（JSON，沿用现有 `{ok:false,error:{message}}` 外层，`error.code` 给机器读）：

| 状态 | code | 场景 |
| --- | --- | --- |
| 400 | `bad_request` | 缺参数、theme 非法、路径越界、目标不是文件 |
| 404 | `not_found` | 文件不存在 |
| 413 | `too_large` | 源文件 > 2 MiB（与 `/api/file` 阈值一致，先判再跑）或 md2x 产物超限 |
| 503 | `md2x_unavailable` | PATH 与 `MD2X_BIN` 都找不到 md2x |
| 504 | `timeout` | 超过 8s |
| 500 | `render_failed` | md2x 非零退出、stderr 非单行 JSON、meta 非法、stdout 为空 |

前端只关心 2xx + `text/html`，其余一律回退，不展示错误细节。

---

## 3. 后端实现（`internal/web/md2x.go` 新文件 + `server.go` 挂路由）

1. **路径解析**：把 `handleFileView` 的「cwd 归一 → 绝对化 → EvalSymlinks → Rel 越界判定 → Stat 普通文件」抽成 `resolveWorkspaceFile(cwd, raw)`，`fileview.go` 与新 handler 共用（行为不变，`/api/file` 现有测试须全绿）。
2. **二进制探测**：`MD2X_BIN` 优先，否则 `exec.LookPath("md2x")`；结果带 60s 内存缓存，未找到也缓存 60s，避免每次请求扫 PATH。
3. **执行**：
   ```text
   md2x render <abs> -o - --embed --theme <theme> --meta=stderr --no-config \
        --root <cwd> --max-output 16MiB
   ```
   `exec.CommandContext` + `context.WithTimeout(8s)`；信号量限 2 个并发进程，超出的请求排队（仍受同一个 8s ctx 约束）；stdout 用限长 buffer（16 MiB + 1 字节，超限即 `too_large` 并 kill），stderr 限 64 KiB。
4. **meta 解析**：stderr 取最后一行非空 JSON，要求 `ok==true` 且 `sha256`/`bytes` 存在；否则 `render_failed`。`warnings` 只计数进响应头，不落库不写日志（服务端没有统一日志器，避免额外依赖）。
5. **缓存**：`sync.Mutex` + map，键 `abs|mtime.UnixNano|size|theme`，值 `{html, meta, at}`；LRU 上限 16 条或 64 MiB（先到先淘汰）。命中直接写响应。
6. **超时/退出区分**：`ctx.Err()==DeadlineExceeded` → `timeout`；`*exec.ExitError` → `render_failed`；找不到二进制在探测阶段就返回 `md2x_unavailable`。

---

## 4. 前端实现

新模块 `public/md2xframes.js`（纯函数，便于 node --test）：

- `md2xPreviewURL({cwd, path, theme, nonce})` → `/api/md2x/preview?...`（不含 `BASE` 前缀，调用方 `withBase`）。
- `md2xLinkTarget(href, fromPath, roots)` → `{absPath, anchor}` 或 `null`：拆掉 `#anchor`，按 `dirname(fromPath)` 解析 `./`、`../`，规范化后必须落在某个工作区根内；`http(s):`/`mailto:`/`//` 直接 `null`。
- `md2xSandbox()` 返回固定串 `allow-scripts allow-popups allow-popups-to-escape-sandbox`。

`public/app.js`：

1. `renderFileViewBody` 的 Markdown 分支：先照旧 `renderMarkdown` 出内容，调用 `upgradeToMd2x(tab, body)`。
2. `upgradeToMd2x`：
   - `AbortController` + 8s 超时 `fetch(url, {credentials:'same-origin'})` 预检；非 2xx 或 `content-type` 不是 `text/html` → 返回（停在回退视图）。
   - 成功才 `document.createElement('iframe')`：`className='fp-md2x-frame'`、`sandbox=md2xSandbox()`、`referrerPolicy='no-referrer'`、`src=url`（同一 URL，服务端缓存命中）。
   - 记录 `frame._md2xTab = tab.path`；上一个 frame 移除时其 `contentWindow` 消息自然失效。
   - 预检时 `seq !== viewRenderSeq` 或 `fpActiveTab() !== tab`（`tab.raw` 已切源码）就丢弃结果。
3. 全局 `window.addEventListener('message', ...)`（在 app 启动处注册一次）：
   - 只处理 `e.source === 某个 iframe.fp-md2x-frame.contentWindow`（`event.origin` 是 `"null"`，不做白名单）。
   - `md2x:ready` → `frame.dataset.bridge = String(msg.bridge_version||0)`，向该 frame `postMessage({type:'md2x:theme', theme:currentTheme()}, '*')`。
   - `md2x:height` → `frame.style.height = Math.max(0, Math.min(200000, msg.height)) + 'px'`。
   - `md2x:link` → `md2xLinkTarget(msg.href, frame._md2xTab, workspaceRoots())`；命中且 `cwdAllowed` → `openFileViewTab(abs)`；否则 `toast('该链接不在工作区，已忽略')`。
4. `applyTheme()` 末尾：`$$('iframe.fp-md2x-frame').forEach(f => f.contentWindow?.postMessage({type:'md2x:theme', theme:t}, '*'))`。
5. 回退：`loadFileViewTab` 的 `force` 刷新会重建 `body`，旧 frame 连同监听一起被丢弃；`v=<Date.now()>` 保证新 URL 不吃浏览器缓存。

样式（`public/style.css`）：`.fp-view-body.has-md2x { padding: 0; }`、`.fp-md2x-frame { display:block; width:100%; height:0; border:0; background:transparent; }`。

---

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `internal/web/md2x.go`（新） | handler、二进制探测、执行、meta 解析、缓存 |
| `internal/web/md2x_test.go`（新） | 见 §6 |
| `internal/web/fileview.go` | 抽出 `resolveWorkspaceFile` 并复用（行为不变） |
| `internal/web/server.go` | switch 增加 `GET /api/md2x/preview` |
| `public/md2xframes.js`（新） | URL/链接/沙箱纯函数 |
| `public/md2xframes.test.mjs`（新） | 纯函数单测 |
| `public/app.js` | Markdown 分支升级、message 监听、主题下发、链接切 tab |
| `public/style.css` | iframe 与容器样式 |
| `CHANGELOG.md` / `RELEASE_NOTES.md` / `internal/version/version.go` | 发版时更新（本 spec 不含发版） |

`public/index.html` 预计不动（无需新 DOM 容器）。

---

## 6. 测试与验收

**Go（先红后绿）**

1. 假 `md2x` 脚本（`t.TempDir()` 写 sh，`MD2X_BIN` 指向）返回固定 HTML + 合法 meta → 200、`text/html`、`X-Md2x-Version`、`ETag`、`X-Frame-Options: SAMEORIGIN`、CSP 含 `frame-ancestors 'self'`。
2. 未设 `MD2X_BIN` 且 `PATH` 清空 → 503 `md2x_unavailable`。
3. 假脚本 `sleep 5` → 504 `timeout`（测试里把超时改成 50ms 的包级变量）。
4. 假脚本退出码 1 / stderr 非 JSON / stdout 空 → 500 `render_failed`。
5. 假脚本输出超过 `md2xMaxBytes`（测试改小）→ 413 `too_large`。
6. 路径越界（`../`、绝对路径指向 cwd 外、symlink 逃逸）、非文件、theme 非 light/dark、缺参 → 400/404。
7. 二次请求命中缓存：假脚本带计数文件，断言只执行一次；改 mtime 后再次执行。
8. 既有 `TestLocalImage` / `/api/file` 相关用例保持通过（抽出 helper 不回归）。

**前端（`node --test public/*.test.mjs`）**

- `md2xLinkTarget`：同目录、`../`、多级、`#anchor`、`http(s)`、越界返回 null、`.dbml`/`.mdx` 接受。
- `md2xPreviewURL`：参数编码、theme 缺省、nonce 追加。

**命令**

```bash
go test ./... && go vet ./... && go build -o /tmp/cdx ./cmd/cdx
node --test public/*.test.mjs
```

**浏览器冒烟（人工，本机 GUI）**

1. 打开含 Mermaid 与相对图片的 `.md`：iframe 出现、高度贴合、无横向滚动。
2. 切换 cdx 主题：iframe 立即变色，网络面板无新 `/api/md2x/preview` 请求。
3. 点文档内 `.md` 链接：cdx 右栏切到目标文件 tab，iframe 不跳转。
4. 点外链：新开浏览器 tab。
5. `PATH` 里移走 md2x 后重启 cdx：预览仍是基础渲染。

---

## 7. Rulings（对交接 open_questions 的裁定）

1. **GET，不用 POST**：参数全是只读，URL 可审计、可手工复现；写操作才需要 `X-Codex-Web`/Origin 校验。
2. **`text/html` + 响应头，不回 JSON**：3.6 MB Mermaid 产物走 JSON 要二次转义，前端还要 `JSON.parse`；meta 只需 `sha256`（ETag）和 `version`（诊断），放头部足够。
3. **iframe 用 HTTP URL，不用 `srcdoc` / `blob:`**：两者都继承父页 CSP，`script-src 'self'` 会拦掉内联 bridge；独立响应才能给每帧单独 CSP。代价是响应头要放宽 `X-Frame-Options`/`frame-ancestors` 到 SAMEORIGIN/'self'。
4. **超时 8s，不暴露设置**：正常 2–80 ms，冷启动烘焙 Mermaid 实测 3.2s，故取 8s（见文首修订）；`MD2X_BIN` 留给排障。首屏始终先出 `renderMarkdown`，所以慢不阻塞阅读。
5. **链接不出工作区**：`md2x --root` 只 warning，cdx 侧在 `md2xLinkTarget` 里硬拦；工作区外给 toast，不打开、不读文件。
6. **外链要能点开**：md2x 对外链补 `target=_blank`，sandbox 必须加 `allow-popups allow-popups-to-escape-sandbox`，否则外链静默失效。
7. **iframe CSP 允许 `unsafe-inline`/`unsafe-eval`**：md2x 内联 bridge 与 Mermaid 运行时需要；风险由「opaque origin（无 `allow-same-origin`）+ `connect-src 'none'` + `frame-src 'none'` + 8s 服务端超时 + `--root`」共同收口，且只在本地回环使用。
8. **DBML 只切源码**：cdx 没有 DBML 渲染视图，v1 不扩。
9. **缓存按 mtime+size+theme**：写盘后 mtime 变即失效；`sha256` 只用于 ETag/诊断，不做二级键（避免为算 sha 先跑渲染）。
10. **`--max-output 16MiB` 固定**：与 md2x embed 默认一致；源文件 > 2 MiB 直接 413，远超正常预览需求。

## 8. 待人工

- 批准本 spec 后按 TDD 实现；`AGENTS.md` 要求先失败测试。
- 浏览器冒烟需要 GUI 会话；无 GUI 时由你本地跑 §6 第 3 步的 5 条。
