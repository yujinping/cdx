# cdx 注意力状态接口 `GET /api/state`（供 dsh-auth 门户聚合并通知）

> 状态：**已批准并实现** · 2026-12-16 · 只改 cdx 后端
> 验收记录：`internal/appserver/client_test.go`（状态机单测）与 `TestStateEndpoint`（401 / `no-store` / `ok:false` / 审批 → `needs-you` → `working`）先红后绿；`go test ./...`、`go vet ./...`、`go build -o cdx ./cmd/cdx` 通过。
> 一句话：cdx 暴露本实例里 codex 会话的注意力状态，dsh-auth 门户跨实例聚合成一个页面，并在「等你」时推送。

## 1. 目标

- 在 dsh-auth 门户**一个页面**看到各台机器上 cdx 实例里的 codex 会话：哪个在等你（审批 / 回话）、哪个在干活、哪个刚跑完。
- 门户据此发手机 Web Push（只在「等你」时推，页面可见时抑制）。
- cdx 侧只加一个只读接口：`GET /api/state`，可被 5 秒轮询；不改现有接口和前端。

## 2. 非目标

- **不接 ACP / DSH**，不做 dsh provider（原 ACP 提案已放弃：只聚合 cdx 里的 codex 会话就满足目标，ACP 成本高）。
- 不做推送、订阅、页面（在 dsh-auth 仓库另开 spec）。
- 不改 `public/**`；不改 `/api/threads`、`/api/pending` 的现有响应。
- 不存历史、不记已读；cdx 不判断「刚完成」的时间窗（门户用 `idle` + `since` 算）。
- 不新增第三方依赖、不新增进程。

## 3. 状态来源

全部来自 app-server 已有的通知（现在只在浏览器里算，服务端只转发；本 spec 在 `internal/appserver.Client` 里加一份内存状态表）：

- `thread/status/changed`：`status.type` = `active` / `idle` / `systemError` / `notLoaded`；`activeFlags` 含 `waitingOnApproval` / `waitingOnUserInput`。
- `turn/started` / `turn/completed`。
- `thread/started`（带 `thread.id / cwd / name`）、`thread/name/updated`。
- server 发起的请求（审批 / 输入，`Client.PendingRequests()`，带 `ThreadID`）。

| 对外 `state` | 条件 |
| --- | --- |
| `needs-you` | 该线程有未答的 pending request（`PendingRequests()` 里 `ThreadID` 匹配）；或 thread status `active` 且 `activeFlags` 含 `waitingOnApproval` / `waitingOnUserInput` |
| `working` | thread status `active` 且无上述 waiting 标志（或收到 `turn/started`） |
| `idle` | thread status `idle`（或 `turn/completed` 且无 pending） |
| `error` | thread status `systemError` |

规则：

- 只跟踪**本次 cdx 进程运行期间观察到**的线程（出现上述任一事件）。cdx 启动前就有、本轮没有新事件的线程不出现。
- `notLoaded` 的线程不出现。pending request 到达一个尚未在表里的线程时，也建立条目（`state=needs-you`）。
- app-server 退出 / 重启 → 清空状态表；`Client.Status() != "ready"` 时实例 `ok:false`。
- `since`：进入当前对外 `state` 的 Unix 毫秒；状态没变则保留，变了（含 pending 出现 / 解决导致的变化）才更新。
- `title`：来自 `thread/started` / `thread/name/updated`，没有就空串。`cwd`：来自 `thread/started` 的 `thread.cwd`。

## 4. 接口

`GET /api/state` —— 认证与其它 `/api/*` 相同（cookie 或 `X-Auth-Token`，未认证 401），响应 `Cache-Control: no-store`。

```json
{
  "ok": true,
  "worst": "needs-you",
  "updated_at": 1765926536000,
  "sessions": [
    {"id": "thr_...", "title": "修登录重试", "cwd": "/path/proj", "state": "needs-you", "since": 1765926500000}
  ]
}
```

- `ok`：app-server 是否 ready；`false` 时 `sessions: []`、`worst: "unknown"`。
- `worst`：所有会话里优先级最高的 `state`；优先级 `needs-you > error > working > idle`；无会话为 `idle`；`ok:false` 为 `unknown`。
- `sessions` 按同一优先级排序，同档 `since` 新的在前。
- `updated_at`：响应生成时刻（Unix 毫秒）。

### 门户侧消费约定（在 dsh-auth 仓库实现，不在本 spec 范围）

- 按实例分组；每行显示 `title`（空则 `id` 前 8 位）、状态、工作区（`cwd` 的 basename）。
- 显示：`needs-you`、`working`、`error`，以及 `state == idle && now - since < 30min` 的「刚完成」；其余不显示。
- 实例按 `worst` 排序；推送只看 `needs-you`；页面可见时抑制。5 秒轮询即可（不做 SSE）。
- 门户页面是「此刻待办」，不替代 cdx 的会话列表。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `internal/appserver/client.go` | 在通知分发处维护线程状态表（`threadId → state/since/title/cwd`）；进程退出 / 重启清空；导出快照方法（如 `ThreadStates()`） |
| `internal/appserver/client_test.go`（新） | 状态机单测：直接喂通知 JSON，断言上表规则与 `since` 更新时机 |
| `internal/web/server.go` | `GET /api/state` 路由 + handler：组合 ready、pending 覆盖、`worst`、排序 |
| `internal/web/server_test.go` | 未认证 401；`Cache-Control: no-store`；`ok:false` 时 `worst=unknown` 且 `sessions=[]`；`worst` 与排序 |

## 6. 验收

- 先红后绿单测：`working` → `needs-you`（pending 或 activeFlags）→ `working` → `idle`；`systemError` → `error`；app-server 退出 → `ok:false`；`since` 只在状态变化时更新。
- `GET /api/state` 不带令牌 401；带令牌 200 且 `Cache-Control: no-store`；无会话时 `worst=idle`。
- 真机：cdx 里发一条要审批的命令 → `/api/state` 出现该线程 `needs-you` → 批准后回 `working` → 跑完 `idle`。
- `go test ./...`、`go vet ./...`、`go build -o cdx ./cmd/cdx` 通过（未动前端，不跑 node 测试）。

## 7. 已知边界

- cdx 重启后旧会话不出现（状态未知）——门户是「此刻待办」，不是会话列表。
- 不记已读：「刚完成」的 30 分钟是门户侧常量，过期即消失；同一会话再开新回合会重新出现。
