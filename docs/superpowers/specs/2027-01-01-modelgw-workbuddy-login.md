# 模型网关：WorkBuddy 设备码登录与凭据托管

> 状态：已批准 · 2027-01-01
>
> 一句话：cdx 自己发起 WorkBuddy 设备码授权、轮询拿到 token，并把凭据写进
> cdx 状态目录；不依赖 `wb2api` 进程，也不借用它的凭据目录。

> 后续修订（已批准，2027-01-01）：状态目录默认值改为 `<配置目录>/states`，因此默认
> WorkBuddy 凭据路径为 `<配置目录>/states/modelgw/credentials/<instance>.json`，见
> `2027-01-01-cdx-state-dir-under-config.md`；凭据格式与登录流程不变。

本 spec 修正 `2027-01-01-cdx-model-gateway.md` 第 6 节「WorkBuddy adapter 承接
`wb2api` 已有的账号登录/导入和刷新」只在文档里出现、没有实际入口与凭据归属的问题。
其余关于能力校验、Responses 入口、两个 adapter 和失败可见性的要求继续有效。

## 1. 现场与根因

模型网关落地后，WorkBuddy 实例的唯一凭据来源是 `credential_file`，实际配的是
`~/Library/Application Support/wb2api/auth.json`——`wb2api` 的目录。结果是：

- cdx 的 WorkBuddy 实例能不能用，取决于另一个应用目录里的文件；凭据过期或吊销后，
  cdx 只能显示「账号凭据不可用」，没有任何重新登录的入口。
- 重新登录只能跑 `wb2api login --realm cn`，它又把新 token 写回 `wb2api` 的目录；
  cdx 要重启才读到。实测该 token 已被上游吊销（refresh 返回
  `invalid_grant: refresh token revoked`），登录后 cdx 仍要借助外部工具链恢复。
- `wb2api login` 的轮询与 cdx 的 401 重试不共享状态，登录窗口和 cdx 谁先取到
  token 不可控（本次就出现了浏览器已授权、CLI 轮询仍超时的情况）。

所以「登录」必须成为 cdx 自己的实例能力，凭据必须落在 cdx 自己的目录。

## 2. 目标行为

1. cdx 自己完成 WorkBuddy 设备码登录，三步与上游协议一致：
   - `POST {base_url}/v2/plugin/auth/state?platform=CLI` 取 `state` 与授权 URL；
   - 展示授权 URL，`GET {base_url}/v2/plugin/auth/token?state=…` 轮询直到拿到
     token 或超时；
   - `GET {base_url}/v2/plugin/login/account?state=…` 取 `uid` / `nickname`，
     然后写入凭据文件。
2. 凭据只写在 cdx 自己的状态目录：
   `$CDX_STATE_DIR/modelgw/credentials/<instance>.json`，目录 0700、文件 0600；
   内容与现有 `wb2api` auth JSON 的形状兼容（`access_token` / `refresh_token` /
   `expires_in` / `domain` / `realm` / `uid` / `nickname` / `expires_at`）。
   cdx 不读 `~/.workbuddy`，不读 `wb2api` 的目录。
3. 入口：
   - CLI：`cdx modelgw login <instance>`、`cdx modelgw logout <instance>`、
     `cdx modelgw status`。`login` 打印授权 URL、尝试打开浏览器、轮询到完成为止
     （`--no-open` 只打印 URL）。
   - Web / Desktop：模型菜单里 cdx 管理的 WorkBuddy 来源不可用（`账号凭据不可用`）
     时显示「登录 WorkBuddy」；点击后由客户端打开授权 URL，轮询状态，完成后自动
     刷新模型菜单，无需重启 cdx。
4. 登录状态对用户可见：等待授权 / 已登录 / 已取消 / 已超时 / 具体失败原因；
   任何界面都不显示 token、refresh token、state 或凭据文件内容。
5. token 到期前由实例用 refresh token 刷新并写回同一文件（既有 `FileAccount`
   行为，路径改到状态目录）。
6. 同一实例同一时间只跑一个登录流程；重复触发返回同一个授权 URL 与同一状态。

## 3. 规则

### Ruling 1：凭据归 cdx，配置不再指向别的应用

`model-gateway-config.toml`（配置目录见 allowlist spec §2.0）的 WorkBuddy 实例默认不写 `credential_file`，凭据路径由 instance id
和 `$CDX_STATE_DIR` 推出。已经写出的 `credential_file` 仍被接受，作为显式导入来源
（读它；登录与刷新写回它），不破坏既有部署；但文档与示例不再推荐。默认路径下文件
不存在不算配置错误，实例状态是「账号凭据不可用」，并给出登录入口。

### Ruling 2：登录是实例能力，不在 HTTP 层直连上游

设备码流程放在 `internal/modelgw/workbuddy`，由 `internal/modelgw` 的实例契约
（开始登录 / 轮询 / 取消 / 登出）暴露；`internal/web` 只做 API 适配，不拼上游 URL、
不解析上游 JSON。不同 adapter 的登录方式不同（Qoder 目前只有 service-account key），
网关不得假设所有实例都有设备码登录；没有登录能力的实例不显示该入口。

### Ruling 3：登录成功立即生效，不改 Codex 配置

登录、刷新、登出只影响实例自己的凭据与模型目录。不得写 `~/.codex`、不重启
app-server、不改已在运行 thread 的 provider；之后的 `/api/bootstrap` 和下一轮
请求就用新凭据。已有会话的历史不变。

### Ruling 4：敏感信息边界

授权 URL 是给用户点的，可以出现在 CLI 输出、Web/Desktop 响应与界面上；它带一次性
`state`，不写进日志、审计或错误文案，登录结束即作废。token、refresh token、凭据
文件内容永远不出现在日志、审计、API 返回、错误文案和诊断里。

### Ruling 5：写入原子、权限收紧

凭据文件与目录权限沿用现有凭据检查（文件 0600、目录 0700），写入用同目录临时文件
+ rename。登录失败、超时或取消不得破坏已有凭据文件；只有成功拿到 token 才替换。

### Ruling 6：单一进行中的登录，独立于客户端请求生命周期

登录流程由 cdx 进程持有（按实例单例）。CLI 或前端断开（关掉页面、Ctrl+C）不立即
终止轮询，只在超时、显式取消或实例/进程重启时结束；超时默认 10 分钟，与上游
`state` 有效期一致。超时或取消后同一个实例可重新发起登录。

## 4. 接口

内核（`internal/modelgw`）：

- `LoginCapable`（或等价名字）实例能力：`BeginLogin(ctx)` 返回
  `{URL, ExpiresAt}`；`LoginStatus(ctx)` 返回 `pending | authorized | failed |
  expired | none` 与稳定失败类别；`CancelLogin`、`Logout`。
- `workbuddy.FileAccount` 增加「替换凭据并刷新内存缓存」；登录成功、登出、
  外部文件变更后，模型目录与推理立即用新状态。
- `internal/modelgw/configured` 为 workbuddy 实例解析默认凭据路径
  `$CDX_STATE_DIR/modelgw/credentials/<instance>.json`。

HTTP（`internal/web`，只返回脱敏字段）：

- `POST /api/modelgw/instances/{id}/login` → `{ok, status, url, expiresAt}`；
- `GET /api/modelgw/instances/{id}/login` → `{ok, status, error?}`；
- `POST /api/modelgw/instances/{id}/login/cancel` → `{ok, status}`；
- `POST /api/modelgw/instances/{id}/logout` → `{ok}`（删除凭据并把实例置为
  `账号凭据不可用`）。
- 未知实例、没有登录能力的实例、未配置的实例分别返回 404 / 400 / 409 一类明确错误。

CLI（`cmd/cdx`）：

- `cdx modelgw login <instance> [--no-open]`：打印 URL、尝试打开浏览器、轮询；
  成功打印凭据路径（不打印凭据），失败打印稳定原因。
- `cdx modelgw logout <instance>`、`cdx modelgw status`：
  列出实例、adapter、凭据是否存在、目录可用性与不可用原因。

Web / Desktop：

- 模型菜单里 cdx 管理来源不可用且实例支持登录时，给一项「登录 WorkBuddy」；
  点击后打开系统浏览器（Web 新标签，Desktop 用现有系统打开方式），按钮进入
  「等待授权…」，完成后刷新模型菜单；失败或超时在菜单内显示原因并允许重试。
- 已登录的实例提供「退出登录」，确认后调用 logout。

## 5. 验收标准

1. 在没有 `wb2api` 进程、没有 `wb2api` 目录的机器上，用 cdx 自己的入口完成
   WorkBuddy 设备码登录：`$CDX_STATE_DIR/modelgw/credentials/<instance>.json`
   生成（0600），模型菜单里 WorkBuddy 从「账号凭据不可用」变为可用。
2. 登录完成后不重启 cdx、不改 `~/.codex`，模型菜单刷新即可选中 WorkBuddy 模型，
   并经本地网关完成一轮真实推理（用模拟上游验证流程；真实账号验证可选）。
3. 默认配置（不写 `credential_file`）生效；显式 `credential_file` 仍兼容，
   登录与刷新写回该文件。
4. 同一实例重复点击登录只产生一个进行中的流程，返回同一 URL；超时（10 分钟）、
   取消、上游失败都给出稳定的状态与原因，且原有凭据文件不被破坏。
5. 刷新 token 写回同一文件；登出删除凭据、把实例置为不可用，不影响其它实例与
   其它模型来源。
6. 并发与失败：登录失败不影响其它实例的目录和推理；不自动转给其它 provider 或
   默认模型。
7. 日志、审计、API 响应、诊断和错误文案中不出现 token、refresh token 或凭据内容；
   授权 URL 只出现在登录响应/CLI 输出与登录界面，登录结束后 API 不再返回它。
8. Web 与 Desktop 的行为一致（共用同一组内核与 HTTP 接口）；CLI 与界面互不干扰
   （一个入口发起的登录，另一个入口能看到状态并完成）。

## 6. 文件级改动

最终包名可以调整，但责任必须落在以下边界：

| 文件或包 | 改动 |
| --- | --- |
| `internal/modelgw` | 实例登录能力契约（开始/状态/取消/登出）与稳定状态、错误分类 |
| `internal/modelgw/workbuddy` | 设备码 `start/poll/account` 流程、凭据保存/替换/登出、刷新写回；用本地模拟上游测试，不访问真实账号 |
| `internal/modelgw/configured` | workbuddy 默认凭据路径解析到 cdx 状态目录；保留 `credential_file` 兼容；凭据权限检查 |
| `internal/modelgw/host` | 按实例托管登录流程（单例、超时、取消），登录后刷新目录并暴露状态 |
| `internal/kernel`、`internal/web`、`api/wire.go` 及测试 | `/api/modelgw/instances/{id}/login|cancel|logout` 适配与状态；不返回凭据/token；未知或无能力实例明确拒绝 |
| `cmd/cdx` | `cdx modelgw login|logout|status` 子命令（打印 URL、尝试打开浏览器、轮询） |
| `public`、`desktop` 及测试 | 模型菜单不可用项显示登录入口与等待状态，完成后刷新；已登录项提供退出登录 |
| `docs/usage.md` | 凭据位置、登录/登出方式、`credential_file` 兼容说明 |
