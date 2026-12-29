# CDX 内核抽取（Stage 1）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 `internal/web` 的领域逻辑抽到纯 Go 的 `internal/kernel`、共享 wire 类型放进 `api/`，并先建立 Web E2E 基线与等价矩阵 `e2e/parity.md`；Web / CLI 行为零变化。

**Architecture:** `internal/kernel` 是进程内 Go 库（无 `net/http`、无静态资源、无界面概念），持有 Store / Hub / 各类缓存 / OS 集成；`internal/web` 变成薄适配器（路由、认证、CSP、静态资源、JSON/SSE 编解码）；`api/` 是 Web 与桌面共用的 JSON DTO；`e2e/` 是自动化界面测试装置。桌面端（Stage 2）只消费 `api/` 与 `/api/*`。

**Tech Stack:** Go 1.21（根模块，**不升级**）、Node 24（现有 `node --test`；E2E 用 Playwright）、Python 3（假 codex app-server）。

**Spec:** `docs/superpowers/specs/2026-12-29-kernel-modularization-and-viva-desktop.md`

## Global Constraints

- 根 `go.mod` 保持 `go 1.21`，不新增运行时依赖；Playwright 只进 `package.json` 的 devDependencies，前端保持零构建。
- `/api/*` 与 `/api/events` 的 JSON/SSE 形状不变（只允许新增可选字段）。
- 三个命令必须全绿：`go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`（497 项）。
- `public/` 不改（Web UI 是本阶段不动的既有界面）。
- 每个任务 TDD：先写失败测试，再最小实现，再全量回归；提交信息 `feat|fix|perf|docs|chore(scope): 中文`。
- 并行规则：文件所有权不重叠才并行；`internal/web/server.go`、`internal/web/store.go`、`go.mod` 等共享文件串行。
- 不引入 `fmt.Fprintf(w, …)`/`http.*` 进 `internal/kernel`：内核函数只接受 `context.Context`、返回领域值或错误。

## 文件结构（Stage 1 结束后）

```
api/                       公开 wire DTO + golden（api/testdata/*.json）
internal/kernel/           package kernel：kernel.go、hub.go、store.go、git.go、gitignore.go、
                           threadsearch.go、threadchanges.go、fileview.go、filelinks.go、
                           md2x.go、attach.go、cost.go、usage.go、skills.go、diag.go、
                           openers.go、openprefs.go、browsers.go、appicons.go …（+ *_test.go）
internal/web/              server.go（路由/处理器/JSON）、security.go（认证）、static.go（静态/ETag/gzip/CSP）
e2e/
  fake-codex/fake_codex.py   独立假 app-server（env 场景开关）
  harness.sh                 起临时守护进程（临时 CDX_STATE_DIR / 端口 / CODEX_BIN）→ 打印 URL
  web/                       Playwright 用例（e2e/web/tests/*.spec.mjs）
  parity.md                  等价矩阵（ID · docs/usage.md 出处 · Web 用例 · Desktop 用例）
package.json               仅 e2e（devDependencies: @playwright/test）
```

---

### Task 1: 独立假 codex（`e2e/fake-codex/fake_codex.py`）+ 守护进程 harness

**Files:**
- Create: `e2e/fake-codex/fake_codex.py`
- Create: `e2e/harness.sh`
- Create: `e2e/harness_test.sh`

**Interfaces:**
- Produces: `e2e/fake-codex/fake_codex.py` —— 可执行，读 stdin 行 JSON-RPC、写 stdout 行 JSON；`CODEX_BIN` 指向它即可替代真 codex；环境变量 `FAKE_SCENARIO=default|slow|error|command` 控制 `turn/start` 行为。
- Produces: `e2e/harness.sh` —— 用法 `./e2e/harness.sh <cmd...>`，启动 cdx 守护进程（临时 `CDX_STATE_DIR`、临时端口、`CDX_NO_OPEN=1`、`CODEX_BIN=…/fake_codex.py`）后执行 `<cmd>`，末了杀进程；导出 `CDX_URL`（含 token 的 `http://127.0.0.1:<port>/?token=…`）、`CDX_BASE`（不带 token）。

- [ ] **Step 1: 把 `internal/web/server_test.go:23-76` 的 `fakeCodex` 原样抽成独立脚本**

```python
#!/usr/bin/env python3
# e2e/fake-codex/fake_codex.py — 从 internal/web/server_test.go 的 fakeCodex 抽出；
# 场景由 FAKE_SCENARIO 控制：default(默认) / slow(延迟流式) / error(向客户端报错) / command(带命令输出)
import json, sys, os, time
scenario = os.environ.get("FAKE_SCENARIO", "default")
def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n"); sys.stdout.flush()
# … 以下逐 method 原样保留 initialize / model/list / config/read / config/batchWrite /
#    account/read / account/rateLimits/read / thread/list / thread/start / skills/list /
#    turn/interrupt；turn/start 按 scenario 输出 …
```

- [ ] **Step 2: 写 harness 脚本并验证它能拉起守护进程**

`e2e/harness.sh`（要点）：

```sh
#!/usr/bin/env bash
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
STATE=$(mktemp -d); PORT=${CDX_TEST_PORT:-5399}
export CDX_STATE_DIR="$STATE" CDX_PORT="$PORT" CDX_NO_OPEN=1 \
       CODEX_BIN="$ROOT/e2e/fake-codex/fake_codex.py"
trap 'kill "$PID" 2>/dev/null || true; rm -rf "$STATE"' EXIT
(cd "$ROOT" && go run ./cmd/cdx run) >"$STATE/cdx.log" 2>&1 & PID=$!
for i in $(seq 1 60); do
  kill -0 "$PID" 2>/dev/null || { cat "$STATE/cdx.log"; exit 1; }
  curl -fsS "http://127.0.0.1:$PORT/api/health" >/dev/null 2>&1 && break
  sleep 0.25
done
export CDX_BASE="http://127.0.0.1:$PORT"
export CDX_URL="$CDX_BASE/?token=$(cat "$STATE/token")"
"$@"
```

- [ ] **Step 3: 写失败测试 `e2e/harness_test.sh` 并跑**

```sh
#!/usr/bin/env bash
set -euo pipefail
./e2e/harness.sh bash -c '
  curl -fsS "$CDX_BASE/api/health" | grep -q "\"ok\":true"
  curl -fsS "$CDX_BASE/api/threads?token=$(cat "$CDX_STATE_DIR/token")" | grep -q "\"ok\":true"
'
```

Run: `bash e2e/harness_test.sh` → PASS。

- [ ] **Step 4: 提交**

```bash
git add e2e && git commit -m "test(e2e): 独立假 codex 与 cdx 守护进程 harness"
```

---

### Task 2: Playwright Web E2E 基线 + 等价矩阵

**Files:**
- Create: `package.json`、`package-lock.json`（`npm i -D @playwright/test`）
- Create: `e2e/web/playwright.config.mjs`
- Create: `e2e/web/tests/chat.spec.mjs`、`approval.spec.mjs`、`files.spec.mjs`、`changes.spec.mjs`、`search-switch.spec.mjs`、`settings-theme.spec.mjs`
- Create: `e2e/parity.md`
- Create: `e2e/run-web.sh`

**Interfaces:**
- Produces: `npm run e2e:web` → 用 `e2e/harness.sh` 拉起的 `CDX_URL` 跑 Playwright（headless chromium，`CDX_URL`/`CDX_BASE` 从 env 读）。
- Produces: `e2e/parity.md` 等价矩阵：每行 `ID | docs/usage.md 出处 | Web 用例(文件::标题) | Desktop 用例(Stage 2 填) | 级别 P0/P1`；§7.4 的 18 组每组至少一行。

- [ ] **Step 1: 初始化 Playwright（只用于 E2E）**

```bash
npm init -y && npm i -D @playwright/test && npx playwright install chromium
# package.json: "scripts": { "e2e:web": "playwright test -c e2e/web/playwright.config.mjs" }
```

- [ ] **Step 2: `e2e/web/playwright.config.mjs`**

```js
import { defineConfig } from '@playwright/test';
export default defineConfig({
  testDir: './tests', headless: true, workers: 1, timeout: 30_000,
  use: { baseURL: process.env.CDX_URL },
});
```

- [ ] **Step 3: 写 P0 基线用例（先全部跑通 = 基线）**

`e2e/web/tests/chat.spec.mjs`（代表）：

```js
import { test, expect } from '@playwright/test';

test('CHAT-01 新会话发送 → 流式回答 → 完成', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: /新对话/ }).click();
  await page.locator('textarea').fill('你好');
  await page.keyboard.press('Enter');
  await expect(page.getByText('收到')).toBeVisible();
});
```

其余 P0 文件按 spec §9.3 的 P0 清单逐个写：`APPROVAL-01`（fake-codex 发出 `item/commandExecution/requestApproval` → 审批卡片 → 点「允许一次」）、`FILES-01`（文件树展开 → 预览 → 右键「复制相对路径」）、`CHANGES-01`（临时 git 仓库的变更列表分组）、`SEARCH-01`/`SWITCH-01`（`Cmd+F`、`Cmd+K`）、`SETTINGS-01`（开关写入 `settings.json`）、`THEME-01`（深/浅）、`TABS-01`（打开/关闭标签）。断言只看语义（可见文字/角色/数据状态），不锁样式。

- [ ] **Step 4: `e2e/run-web.sh` + 跑基线**

```sh
#!/usr/bin/env bash
set -euo pipefail
./e2e/harness.sh npm run e2e:web
```

Run: `bash e2e/run-web.sh` → PASS（**这就是 Stage 1 之后必须零改动复跑的基线**）。

- [ ] **Step 5: 写 `e2e/parity.md`**（18 组逐行填 ID/出处/Web 用例/级别），提交。

```bash
git add package.json package-lock.json e2e && git commit -m "test(e2e): Playwright Web E2E 基线 + 等价矩阵"
```

---

### Task 3: `api/` wire 类型 + golden 契约测试

**Files:**
- Create: `api/wire.go`、`api/golden_test.go`、`api/testdata/*.json`
- Create: `internal/web/contract_test.go`

**Interfaces:**
- Produces: `api.Health / api.ThreadsResponse / api.Bootstrap / api.GitStatus / api.FilesResponse / api.Settings / api.WorkspacesResponse / api.StateResponse / api.ThreadSearchResponse / api.ThreadChangesResponse / api.SkillsResponse / api.CostResponse / api.DiagResponse / api.PendingResponse` …（都用 `json` tag 锁定现有字段名；嵌套里形状不定的部分用 `json.RawMessage`）。
- Produces: `api/golden_test.go` 用 `api/testdata/<endpoint>.json` 断言 `json.Unmarshal` 成 DTO 再 `Marshal` 与原 JSON 语义相等（`assertJSONEqual`，键序无关）。
- Produces: `internal/web/contract_test.go` 用现有 `newServer(t)` 起测试服务，逐 endpoint 抓响应写进内存与 `api/testdata` 对比。

- [ ] **Step 1: 先写失败测试**：`internal/web/contract_test.go` 里对 `/api/health` 断言可解码为 `api.Health` 且 `ok==true`（`api` 包还没建 → 编译失败即红）。

```go
func TestAPIContractHealth(t *testing.T) {
    srv, ts, _ := newServer(t)   // 复用 server_test.go 的 helper
    _ = srv
    res, err := http.Get(ts.URL + "/api/health?token=" + tokenOf(srv))
    if err != nil { t.Fatal(err) }
    var h api.Health
    if err := json.NewDecoder(res.Body).Decode(&h); err != nil { t.Fatal(err) }
    if !h.OK || h.Version == "" { t.Fatalf("unexpected health: %+v", h) }
}
```

- [ ] **Step 2: 建 `api/wire.go`**（逐 endpoint 按 handler 现有输出字段定义，`json` tag 即契约）：

```go
package api

type Health struct {
    OK        bool   `json:"ok"`
    Version   string `json:"version"`
    AppServer any    `json:"appServer"`
    Pending   int    `json:"pending"`
    UptimeSec int    `json:"uptimeSec"`
}
```

- [ ] **Step 3: 建立 golden**：把每个 endpoint 的真实响应写入 `api/testdata/*.json`（由 `-update` 标志生成），`api/golden_test.go` 做语义相等断言；`internal/web/contract_test.go` 断言实时响应也能解进同一 DTO。
- [ ] **Step 4: 全量跑**：`go vet ./... && go test ./...` 全绿，提交 `feat(api): 共享 wire DTO 与 golden 契约测试`。

---

### Task 4: `internal/kernel` 骨架 + Hub 迁入

**Files:**
- Create: `internal/kernel/kernel.go`、`internal/kernel/hub.go`、`internal/kernel/hub_test.go`
- Modify: `internal/web/server.go`（`Server` 加 `k *kernel.Kernel`；`New` 构造内核）
- Delete: `internal/web/hub.go`（迁移）

**Interfaces:**
- Produces:

```go
package kernel

type Config struct {
    Version  string
    CWD      string
    StateDir string
    Client   *appserver.Client // 可为 nil（测试）
}

type Kernel struct {
    cfg   Config
    hub   *Hub
    store *Store
    // 后续任务的缓存/状态都挂在这里
}

func New(cfg Config) *Kernel
func (k *Kernel) Hub() *Hub
func (k *Kernel) Store() *Store
func (k *Kernel) Client() *appserver.Client
```

- [ ] **Step 1: 写失败测试** `internal/kernel/hub_test.go`：`New(Config{})` 后 `k.Hub().Subscribe()` 能收到 `k.Hub().Publish(map[string]any{"method":"x"})`。
- [ ] **Step 2: 最小实现**：`git mv internal/web/hub.go internal/kernel/hub.go`，包名改 `kernel`；`kernel.go` 按上面签名；`internal/web.New` 里 `k: kernel.New(kernel.Config{...})`，`Server.hub` 改成 `s.k.Hub()`。
- [ ] **Step 3: 回归**：`go build ./... && go test ./internal/web ./internal/kernel`；提交 `refactor(kernel): 内核骨架与事件总线迁入 internal/kernel`。

---

### Task 5: Store 迁入内核（设置/工作区/文件索引缓存/状态）

**Files:**
- Move: `internal/web/store.go` → `internal/kernel/store.go`，`internal/web/store_files_test.go` → `internal/kernel/store_files_test.go`
- Modify: `internal/web/server.go` 等处 `s.store` → `s.k.Store()`

**Interfaces:**
- Produces: `kernel.NewStore(stateDir, cwd, editor string) *Store`（签名不变，只是换包）。

- [ ] **Step 1: 机械迁移**：`git mv` 两个文件；`package web` → `package kernel`；包内引用同步。
- [ ] **Step 2: 修 `internal/web`**：把所有 `s.store` 改成 `s.k.Store()`；`New()` 里 `store` 从 `kernel.NewStore(...)` 来。
- [ ] **Step 3: 全量回归** `go vet ./... && go test ./...`，提交 `refactor(kernel): Store 迁入 internal/kernel`。

---

### Task 6: git / gitignore 迁入内核

**Files:**
- Move: `internal/web/git.go`、`gitignore.go` 及其 `_test.go` → `internal/kernel/`
- Modify: `internal/web/server.go` 的 `handleGitStatus`/`handleGitDiff`/`handleGitBranches`/`handleGitCheckout` 改为调用 `kernel.GitStatus/GitDiff/GitBranches/GitCheckout`

- [ ] **Step 1: 先写失败测试**（`internal/kernel/git_test.go` 已随机迁移）：`kernel.GitStatus(ctx, repoDir)` 对一个 `t.TempDir()` 的临时 git 仓库返回分支名与 `changed` 列表。
- [ ] **Step 2: 迁移实现**：把 `git.go`/`gitignore.go` 改成 `package kernel`，导出 `GitStatus/GitDiff/GitBranches/GitCheckout/GitCwd/GitIgnore*`；web handler 只做参数解析 + JSON。
- [ ] **Step 3: 全量回归**，提交 `refactor(kernel): git 与 gitignore 迁入 internal/kernel`。

---

### Task 7: 文件域迁入内核（fileview / filelinks / md2x / attach）

**Files:**
- Move: `internal/web/fileview.go`、`filelinks.go`、`md2x.go`、`attach.go` 及对应测试 → `internal/kernel/`
- Modify: `internal/web/server.go` 对应 handler 改成调 kernel（`handleFiles`、`handleFile`(…)、`handleFilesResolve`、`handleMd2xPreview`、`handleUpload` 的存储部分）

- [ ] **Step 1: 先写失败测试**：在 `internal/kernel/fileview_test.go`（迁移）里断言 `kernel.ReadFileView(ctx, path, …)` 返回截断/行号等既有行为。
- [ ] **Step 2: 迁移实现**：把 `*Server` 接收者改成 `*Kernel`（或纯函数 + `*Store` 参数），去除 `http.ResponseWriter`/`*http.Request` 依赖；web 侧把 multipart 解析与响应编码留下。
- [ ] **Step 3: 全量回归**，提交 `refactor(kernel): 文件域迁入 internal/kernel`。

---

### Task 8: threadsearch / threadchanges 迁入内核

- [ ] 同 Task 6/7 的做法：`git mv` 文件与测试 → `package kernel`；`handleThreadSearch`、`handleThreadChanges` 变成薄适配器。
- [ ] `go test ./...` 全绿，提交 `refactor(kernel): 会话搜索与会话变更迁入 internal/kernel`。

---

### Task 9: usage / cost 迁入内核

- [ ] `git mv internal/web/usage.go cost.go + tests → internal/kernel/`；`handleCost`、`handleCostApply`、`handleThreadUsage` 变薄。
- [ ] `go test ./...` 全绿，提交 `refactor(kernel): 用量与费用迁入 internal/kernel`。

---

### Task 10: skills / diag / openers（open_terminal、browsers、appicons、browsericons、openprefs）迁入内核

- [ ] 逐个 `git mv` → `package kernel`（OS 集成属于内核，见 spec §5）；web 只留 handler 的 HTTP 部分。
- [ ] `go test ./...` 全绿，提交 `refactor(kernel): skills、诊断与系统集成迁入 internal/kernel`。

---

### Task 11: conversation（app-server RPC / 审批 respond / 事件接线）收口

**Files:** `internal/web/server.go`、`internal/kernel/conversation.go`（新建）、`internal/kernel/events.go`

- [ ] **Step 1: 写失败测试** `internal/kernel/conversation_test.go`：用 `appserver.New(fakeCodex, "0.6.0")` 构造内核，调用 `k.RPC(ctx, "model/list", params)` 返回 JSON；`k.Respond(...)` 转发到 app-server；app-server 通知经 `k.Hub()` 发出。
- [ ] **Step 2: 实现**：把 `rpcCall`、`handleRespond` 的转发、`Client.Sink` 通知接线搬进 kernel；`handleRPC`/`handleRespond` 只解析 HTTP。
- [ ] **Step 3: 全量回归**，提交 `refactor(kernel): 会话 RPC、审批与事件接线迁入 internal/kernel`。

---

### Task 12: 收尾——`internal/web` 只剩适配器 + 全量回归

- [ ] `grep -rn "net/http" internal/kernel --include=*.go | grep -v _test` 必须为空。
- [ ] `grep -rn "internal/web" internal/kernel` 必须为空（内核不得反向依赖）。
- [ ] 跑：`go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`（497 项）、`bash e2e/run-web.sh`（**基线用例零改动通过**）。
- [ ] 手工冒烟：`cdx start` → 浏览器打开 → 新会话、发送、审批、文件树、变更、搜索、设置、主题各点一遍。
- [ ] 记录 `ls -l cdx` 体积（改前/改后），提交 `refactor(kernel): Stage 1 收尾与回归`。

---

## Self-review

- Spec §5 的内核领域全部映射到 Task 4–11（events=4，store=5，git=6，files=7，threadsearch/threadchanges=8，usage=9，skills/diag/openers=10，conversation=11）。
- Spec §9 的 E2E 基线由 Task 1–2 先建，Task 12 复跑零改动验证。
- Spec 的 `api/` 契约由 Task 3 建。
- 无占位符：所有命令、文件路径、签名均已给出。
