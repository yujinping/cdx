# E2E 基线发现的缺陷与备注

Web E2E 基线（Task 2）在跑现有 `cdx` + 假 codex 时发现的**存量缺陷**。这些不是 E2E 装置的问题，
而是被测产品当前的真实行为；修好之后把对应 `test.fixme` 改回 `test` 即可。

## D-01 审批卡片「允许一次」按钮实际按拒绝处理（P0，已修复）

- **现象**：点审批卡片上的「允许一次」后，命令项显示「已拒绝」，不会执行。
- **复现**：`e2e/web/tests/approval.spec.mjs` 的 `APPROVAL-01`。
- **定位**：`public/app.js` 的 `respond()`：

  ```js
  async function respond(id, payload) {
    const j = await api('/api/respond', { id, ...payload });
  ```

  审批点击传进来的 `payload` 是 `decisionPayload()` 返回的 `{ decision: 'accept' }`
  （以及 `{ permissions, scope }`、`{ answers }`、`{ action, content, _meta }` 等），
  于是浏览器 POST 的 body 是 `{"id":"900","decision":"accept"}`。

  服务端 `internal/web/server.go` 的 `handleRespond` 只读 `body["result"]` / `body["error"]`
  （`internal/web/server_test.go` 里的契约也是 `{"id":900,"result":{"decision":"accept"}}`），
  所以 `result` 为 nil → `appserver.Client.Respond` 补成 `"result": {}` → 假 codex（与真
  codex app-server 一样）读不到 `decision`，按未接受处理 → 命令项 `declined`。
- **抓包证据**：

  ```
  REQUEST POST /api/respond {"id":"900","decision":"accept"}
  RESPONSE 200 {"ok":true}
  → 假 codex 收到 {"id":900,"result":{}} → 产出 status=declined 的命令项
  ```
- **影响**：Web UI（和被替换前的 WKWebView 桌面端）里命令/文件审批的「允许一次」「本会话都允许」
  「始终允许此命令」「额外权限」「用户选择」「MCP elicitation」全部拿不到用户选择；只有
  「拒绝 / 取消 / Esc 拒绝」（`decline` / `cancel` 与缺省一致）碰巧是对的。
- **建议修复**（`public/**` 不在 E2E 任务的文件所有权内，未改）：把 payload 包进 `result`，
  例如 `respond()` 改成：

  ```js
  async function respond(id, payload) {
    const body = (payload && (payload.result || payload.error)) ? payload : { result: payload };
    const j = await api('/api/respond', { id, ...body });
    ...
  }
  ```

  或让 `decisionPayload()` 等调用方各自返回 `{ result: ... }`。
- **已修复**：`public/app.js` 的 `respond()` 把载荷包进 `result`（JSON-RPC error 走 `error`），
  单元测试 `public/respond-payload.test.mjs` 锁定，`APPROVAL-01` 已转为常规回归用例。

## D-02 分支下拉切换分支失败（P0，已修复）

- **现象**：新会话前从分支下拉选 `feature`，toast 显示
  `切换分支失败：error: pathspec 'feature' did not match any file(s) known to git`，分支不变。
- **复现**：`e2e/web/tests/changes.spec.mjs` 的 `GIT-02`（`test.fixme`）。
- **定位**：`public/app.js` 的 `checkoutBranch()`：

  ```js
  const j = await api('/api/git/checkout', { cwd: state.cwd, branch: name });
  ```

  把 `cwd` 放在 POST body 里；而 `internal/web/server.go` 的 `handleGitCheckout` 只从
  **query** 取 cwd：

  ```go
  cwd, ok := kernel.GitCwd(r.URL.Query().Get("cwd"), s.k.Store())
  ```

  `GitCwd("")` 退回 `store.DefaultCWD`（守护进程默认目录，不是当前工作区），
  于是 `git checkout feature` 在错误的仓库里执行 → pathspec 报错。
  `/api/git/status`、`/api/git/branches` 前后端都用 query，只有 checkout 两侧对不上。
- **抓包/接口证据**：

  ```
  POST /api/git/checkout  {"cwd":"/…/workspace","branch":"feature"}
  → 400 {"ok":false,"error":{"message":"切换分支失败：error: pathspec 'feature' did not match any file(s) known to git"}}
  POST /api/git/checkout?cwd=/…/workspace  {"branch":"feature"}
  → 200 {"ok":true,"branch":"feature","detached":false}
  ```
- **建议修复**（`public/**`、`internal/**` 都不在 E2E 任务的文件所有权内，未改）：二选一
  - 前端改成 `api('/api/git/checkout?cwd=' + encodeURIComponent(state.cwd), { branch: name })`；
  - 或服务端 `handleGitCheckout` 在 query 的 cwd 为空时回落到 body 里的 `cwd`（与其它
    git 接口兼容）。
- **已修复**：`public/app.js` 的 `checkoutBranch()` 改为 `/api/git/checkout?cwd=…`，
  `public/respond-payload.test.mjs` 锁定，`GIT-02` 已转为常规回归用例。

## 备注（非缺陷）

- 假 codex 的 `slow` / `plain` 场景已改用事件循环分块推进（`select`），
  `turn/interrupt` 会立刻应答并异步收尾（约 150ms 后补 `turn/completed`，`status: "interrupted"`），
  与真 codex 的「应答立刻返回、回合随后结束」一致；CHAT-02 的 `Cmd+.` 停止因此可稳定断言。
- Playwright 1.52 在 Node v24.23 上 ESM loader 会死锁，已升到 `@playwright/test@1.56.0`。
  本机缺 1.56 对应的 chromium revision 时，`e2e/run-web.sh` 自动回退 `channel: chrome`
  （可用 `CDX_E2E_CHANNEL` / `CDX_E2E_CHROMIUM` 显式覆盖）。
- 假 codex 每次收到 `turn/start` 会把 `{threadId, turnId, input}` 写到
  `$CDX_STATE_DIR/fake-last-turn.json`，供 `IMG-01` 断言附件确实以 `localImage`
  随消息发出（不是前端自说自话）。
- Stage 1 Web E2E 全量：`bash e2e/run-web.sh`（会现编 cdx）→ **18 passed，约 49s**；
  复用二进制 `CDX_E2E_BIN=/tmp/cdx-e2e bash e2e/run-web.sh` 同样 18 passed。
