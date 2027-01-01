# cdx 模型网关 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. Do not create commits unless the user explicitly requests them; this workspace keeps work uncommitted.

**Goal:** 在不改变 Codex harness 的前提下，把 WorkBuddy 和 Qoder 模型作为支持文本、视觉和工具的普通 provider 接给 Codex。

**Architecture:** Codex 仍通过 Responses 调用本地网关；公共 Go 包负责规范化模型轮次、能力检查、路由和流语义；WorkBuddy、Qoder 各自只把上游模型调用翻译到公共类型。cdx 生成模型目录和 thread provider 层，不写用户配置。

**Tech Stack:** Go 标准库、现有 `go-toml/v2` 与 `net/http`；Go 内建测试服务器和脱敏协议 fixture。

**Spec:** `docs/superpowers/specs/2027-01-01-cdx-model-gateway.md`

## Global Constraints

- Codex 始终面对 Responses 子集；私有请求与事件类型只存在于 Go 内部。
- 网关不执行工具、不拥有权威会话、不创建服务端会话；每次请求使用完整输入。
- 图片和工具按模型逐项声明；未知能力不算支持，不支持时在调用上游前拒绝，不能删图。
- Qoder adapter 只接模型级推理接口；不得调用 Qoder CLI、Cloud Agent 或自动执行工具的会话。
- WorkBuddy 最终不启动或回退到 Rust `wb2api` 进程，不保留两条生产接单路径。
- Responses 入口只监听回环地址并要求本次运行的随机凭据。
- 凭据、图片、正文和工具参数默认不进入日志、诊断、接口或错误文案。
- 行为变化必须先用失败测试固定；最终运行 `go test ./...`，桌面文件有改动时再按仓库规则跑 desktop 检查。

## Review Focus

- 同一上游模型名来自两个实例时，请求仍按实例路由，不落到另一个账号。
- 图片与工具同时出现、模型只支持其中之一时，整个请求在首个上游请求前失败。
- Codex 把本地附件转成本机入口可读的形式；不能假定任意 OpenAI JSON 就代表真实 app-server 行为。
- 已向 Codex 输出文本或工具片段后发生上游错误，不能透明重试并拼接第二个回答。
- 取消、图片大小限制和工具参数解析失败必须取消上游且不能用半个结果伪装完成。

---

### Task 1: 公共模型轮次与能力契约

**Files:**
- Create: `internal/modelgw/types.go`
- Create: `internal/modelgw/capability.go`
- Test: `internal/modelgw/types_test.go`, `internal/modelgw/capability_test.go`

**Interfaces:**
- Produces: `InstanceID`, `ModelID`, `ModelKey`, `Model`, `TurnRequest`, `InputItem`, `ContentPart`, `Image`, `Tool`, `Event`, `Usage`, `TurnStream`。
- Produces: `ValidateRequest(Model, TurnRequest) error`；`ErrUnsupported` 可由 `errors.Is` 判断。

- [ ] 写失败测试，固定纯文本请求、模型身份不按显示名路由、图片能力未知/不支持/支持三种结果、多图限制，以及图片与不受支持的工具组合在首个动作前失败。
- [ ] 运行 `go test ./internal/modelgw`，确认因类型与能力函数不存在而失败。
- [ ] 定义不引用 HTTP、Responses、Codex RPC 或上游类型的有序输入、内容、工具和事件；实现只按显式模型能力做校验的 `ValidateRequest`。
- [ ] 再跑 `go test ./internal/modelgw`，确认通过。

### Task 2: adapter 注册、路由与流执行

**Files:**
- Create: `internal/modelgw/adapter.go`
- Create: `internal/modelgw/gateway.go`
- Test: `internal/modelgw/gateway_test.go`

**Interfaces:**
- Consumes: Task 1 的 `InstanceID`, `ModelKey`, `TurnRequest`, `Event`, `TurnStream`, `ValidateRequest`。
- Produces: `Adapter`（`ListModels(context.Context, InstanceID)`、`Open(context.Context, InstanceID, ModelID, TurnRequest)`）、`Registry`、`Gateway.ListModels`、`Gateway.Run`。
- Produces: `StreamResult`，让入口在已经观察到内容后把失败作为流错误处理，而不是触发全请求重放。

**Tests:** 实例隔离、同名模型不串路、一个实例目录失败不拖垮其它实例、未知模型拒绝、请求者取消传给 adapter、流正常结束必须收到 completed 事件、EOF 缺少完成事件视为截断、流开始后不重试。

- [ ] 先为以上每条行为写失败测试并运行 `go test ./internal/modelgw -run 'TestGateway'`。
- [ ] 实现最小注册表与轮次执行；不加入 HTTP、凭据或任何具体 provider。
- [ ] 跑包测试确认通过。

### Task 3: 本机 Responses 入口与图片编解码

**Files:**
- Create: `internal/modelgw/httpapi/handler.go`
- Create: `internal/modelgw/httpapi/responses.go`
- Test: `internal/modelgw/httpapi/handler_test.go`, `responses_test.go`

**Interfaces:**
- Consumes: Task 2 的 `Gateway`、`Gateway.Run` 和公共流类型。
- Produces: `httpapi.New(gateway, token, limits) http.Handler`；路由为 `/providers/{instance}/v1/responses` 和 `/v1/models`，只接受 Bearer token。

**Tests:** 文本 SSE、工具调用增量、非流式结果、错误前未发帧与已发内容后的流失败、取消请求、畸形/超长/未知字段、data URL 图片转成同一字节、文字和图片顺序不变、缺认证拒绝、文本模型有图在 adapter 前拒绝。

- [ ] 写上述失败测试并运行 `go test ./internal/modelgw/httpapi`。
- [ ] 实现一个统一 Responses 编解码器；响应 ID、项 ID、序号和终态只在这里生成。远程 URL、file URL 与私网地址按 spec 只保留为不透明引用，入口不主动读取。
- [ ] 跑入口测试确认通过，并跑 `go test ./internal/modelgw/...`。

### Task 4: WorkBuddy 模型目录、认证与纯文本流

**Files:**
- Create: `internal/modelgw/workbuddy/adapter.go`
- Create: `internal/modelgw/workbuddy/client.go`
- Create: `internal/modelgw/workbuddy/auth.go`
- Create: `internal/modelgw/workbuddy/testdata/*`
- Test: `internal/modelgw/workbuddy/adapter_test.go`, `client_test.go`, `auth_test.go`

**Interfaces:**
- Consumes: 公共 `Adapter`、模型与事件类型。
- Produces: `workbuddy.New(config, account, transport)`；账号凭据独立于 `http.Client`，支持加载、刷新、撤销和并发单次刷新。

**Tests:** 脱敏模型目录、文本 SSE 分块/非增量、上游暂时失败时保留实例状态、token 到期刷新、刷新只发生一次、401 只在明确的认证阶段刷新、错误不泄漏 token/正文。

- [ ] 将现有 `wb2api` fixture 需要的协议事实复制成脱敏样本，先写失败测试并运行 `go test ./internal/modelgw/workbuddy`。
- [ ] 实现 WorkBuddy 模型调用与账号刷新；只声明测试能证明的能力，先不声明图片或工具。
- [ ] 跑包测试确认纯文本闭环。

### Task 5: WorkBuddy 工具与视觉

**Files:**
- Modify: `internal/modelgw/workbuddy/client.go`, `adapter.go`
- Create: `internal/modelgw/workbuddy/translate.go`, `translate_test.go`
- Test data: `internal/modelgw/workbuddy/testdata/*` 的普通工具、custom tool、DSML、多工具和图片样本

**Interfaces:**
- Consumes: 公共工具、图片和事件类型；Task 4 的上游连接。
- Produces: 完整 canonical 到 WorkBuddy 请求/响应的转换；能力由模型目录或显式已验证登记决定。

**Tests:** 文本中混入 DSML、无增量参数、多个调用、跨轮工具结果、custom/freeform tool、图片顺序和多图、先看图再调用工具、工具结果图片在不支持位置时拒绝、模型只支持文本时入口前拒绝。

- [ ] 先加入失败的工具与视觉契约测试；对没有图片协议样本的模型断言能力未知，不能猜成支持。
- [ ] 实现转换并删除 provider 级“图片一律不支持”的分支；逐模型检查并映射。
- [ ] 跑 WorkBuddy 与网关全部测试。

### Task 6: Qoder 模型协议与 adapter

**Files:**
- Create: `internal/modelgw/qoder/adapter.go`
- Create: `internal/modelgw/qoder/client.go`
- Create: `internal/modelgw/qoder/auth.go`
- Create: `internal/modelgw/qoder/testdata/*`
- Test: `internal/modelgw/qoder/*_test.go`

**Interfaces:**
- Consumes: 公共 `Adapter` 与模型/事件类型。
- Produces: `qoder.New(config, account, transport)`；只接受已验证的模型级 HTTP 传输。没有传输或没有协议证据的实例明确不可用。

**Tests:** 模型目录、单轮流/非流、工具与工具结果、视觉能力逐模型、图片顺序、账号刷新、协议缺字段时不伪造 usage/工具完成、CLI 类型配置被拒绝、token 和正文不落错误。

**Verification gate:** 实现前把脱敏真实形状请求/响应保存为 fixture，并证明它是针对指定模型单次推理的接口而非自动执行工具的会话。无法取得该证据时不编造端点；adapter 与测试仍必须让“没有模型接口的实例不可用”，且不得调用 CLI。

- [ ] 固化协议 fixture 和能力证据；先写失败测试。
- [ ] 实现 Qoder 模型调用和转换，只启用证据覆盖的文本、图片和工具能力。
- [ ] 跑 Qoder 与网关全部测试。

### Task 7: provider 实例仓库和本机网关生命周期

**Files:**
- Create: `internal/modelgw/store.go`, `store_test.go`（若持久化不依赖具体目录可以先放公共包）
- Create: `internal/modelgw/host.go`, `host_test.go`
- Modify: `cmd/cdx/main.go`, 内核启动/关闭路径及测试

**Interfaces:**
- Produces: 内存中的实例注册、cdx 管理的非敏感配置与独立凭据引用；`Host` 启动随机端口的回环 HTTP 服务，提供实例路由、token 和关闭。
- Consumes: Tasks 3 的 `httpapi.New`、Tasks 4/6 的 adapter 构造。

**Tests:** 每次启动 token 不同、只绑回环、关闭取消活动请求、一个坏实例不影响启动、配置不含凭据、凭据文件权限和替换不暴露旧值。

- [ ] 先写生命周期与凭据边界测试。
- [ ] 实现 host 与注册；不在前台 API 暴露 token、内部地址细节或原始上游响应。
- [ ] 跑相关包与 `cmd/cdx` 测试。

### Task 8: 把实例注册为 Codex provider 与模型目录

**Files:**
- Modify: `internal/kernel/modelconfig.go`, `models.go`, `modelselection.go` 与测试
- Create: `internal/kernel/managedmodels.go`, `managedmodels_test.go`（如现有文件不再适合容纳）

**Interfaces:**
- Consumes: Task 7 发布的只读实例/模型目录快照和本机基址。
- Produces: 与用户配置来源并列的 cdx 管理来源；thread 配置层中的 `model_providers.<id>` 只含 `wire_api=responses` 和本机地址/环境键名。

**Tests:** 用户配置与 managed 模型并存、同名实例不合并、模型能力进入 Codex 目录、图片能力只在已确认时为 true、不写 config.toml、不启动第二个 app-server、thread start/resume/restart 使用同一实例、敏感值不进 HTTP。

- [ ] 先扩展现有配置来源测试覆盖 managed 来源和动态目录，确认失败。
- [ ] 生成模型层并沿用现有来源身份、确认与恢复语义；不改变用户配置来源行为。
- [ ] 跑 `go test ./internal/kernel`。

### Task 9: Web 与 Desktop 展示逐模型能力

**Files:**
- Modify: `api/wire.go`、`internal/web/server.go` 及测试
- Modify: `public/app.js`、相关 Node 测试
- Modify: `desktop/app/state.go`、`conversation.go`、`desktop/ui/model.go` 及测试

**Interfaces:**
- Consumes: Task 8 的 managed 来源与模型描述。
- Produces: 可显示实例、模型、视觉/工具能力和禁用原因的选择项；选择仍只携带现有来源/provider/model 身份。

**Tests:** 逐模型能力不串用、禁用原因可读、未知/坏实例不影响其它项、模型目录刷新只影响后续请求、没有凭据或内部认证细节、Web/Desktop 行为一致。

- [ ] 先写 API 形状和两端的失败测试。
- [ ] 只扩展选择项和说明，不新增绕过网关的调用或上传路径。
- [ ] 跑 Node 模型测试、Web 测试和 `cd desktop && go test ./...` 的相关部分。

### Task 10: 真实 Codex 闭环与 WorkBuddy 切换

**Files:**
- Modify: `e2e/fake-codex` 或增加捕获真实 wire 的测试入口
- Create/modify: `e2e` 中的 managed provider 场景
- Modify: WorkBuddy 启动/下载/停止路径及测试

**Interfaces:**
- Consumes: Tasks 1–9 的完整路径。
- Produces: 一条由 Codex 发起的 managed provider 端到端链路；WorkBuddy 只由 Go adapter 接单。

**Tests:** 模型菜单可见、thread 配置指向本机网关、真实 app-server 图片附件、工具调用及审批由 Codex 执行、取消、双实例不串路、停止 cdx 后旧 thread 明确失败而不是回退 Rust。

- [ ] 先用捕获的真实 Codex 请求写失败端到端场景；手造 Responses JSON 不能代替这一项。
- [ ] 完成接线后通过单一路径切换 WorkBuddy，删除生产启动、下载和回退依赖；开发对照开关不进入默认行为。
- [ ] 跑 `go test ./...`、Node 测试及相关 E2E；若改 desktop 文件再执行仓库规定的 desktop vet/test/Viva 检查。

## 执行记录

- 2027-01-01：按本计划完成任务 1–10 的实现与自动验证；模型网关、Responses 入口、
  WorkBuddy/Qoder adapter、managed provider 目录、Web/Desktop 能力展示和真实 Codex
  闭环均已接入。
- Ruling：生产能力只在 `modelgw.toml` 中逐模型显式登记；声明 `supported` 必须同时给出
  已确认的图片限制。目录能力与显式登记按字段合并，未声明字段保留目录默认值，未知能力
  继续在请求上游前拒绝。
- Ruling：凭据文件在 POSIX 上必须是仅当前用户可读写的普通文件；不安全的权限把对应实例
  标为不可用，不回退到宽权限读取。

执行时在这里只记录任务状态与偏离 spec 的裁决，详细红绿测试输出留在终端，不复制进计划。
