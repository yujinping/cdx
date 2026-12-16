# v0.16.6 — 新增注意力状态接口 GET /api/state

## 新增

- **`GET /api/state`**（认证同其它 `/api/*`，`Cache-Control: no-store`）：返回本 cdx 实例里 codex 会话的注意力状态，供 dsh-auth 门户把多台机器的多个会话聚合成一个页面并做通知。
  - 响应：`{ok, worst, updated_at, sessions:[{id,title,cwd,state,since}]}`。
  - `state`：`needs-you`（有未答的审批 / 输入请求，或线程在等待）、`working`、`idle`、`error`；优先级 `needs-you > error > working > idle`，`sessions` 按此排序。
  - 只跟踪本次 app-server 运行期间观察到的线程；`app-server` 未就绪时 `ok:false`、`worst:"unknown"`、`sessions: []`。
  - 不新增依赖、不改前端、不改现有接口。

## 验证

- `go test ./...`、`go vet ./...`、`go build -o cdx ./cmd/cdx` 通过（未改前端）

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 服务器：替换二进制后手动重启 cdx。
