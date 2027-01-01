# 模型选单跨 Provider 切换 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development
> (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use
> checkbox (`- [ ]`) syntax for tracking.

**Goal:** 输入框的模型菜单按 provider 选择模型，并把完整模型对用于线程创建、恢复和重试。

**Architecture:** `internal/kernel` 把 Codex 的 provider 与模型目录组合成带来源的选项，并持有
恢复线程前的 provider 校验及重启重试。Web 和桌面只通过 cdx 自己的 RPC 信封传重试上下文，
Codex 的 `turn/start` 参数不变。两端的线程流程都只在用户确认后用
`thread/resume(modelProvider)` 切换已有会话。

**Tech Stack:** Go、原生 JavaScript、Viva 桌面 UI、Codex app-server JSON-RPC、Node test、
Go test、Playwright。

**Spec:** `docs/superpowers/specs/2027-01-01-model-picker-provider-switch.md`

## Global Constraints

- 每个行为先写会失败的测试，再做最小实现；不删旧断言，只在该行为被完整替代时重写。
- 模型身份始终是 `{provider, model}`；模型名相同不跨 provider 去重。
- 不读取 `models_catalog*.json`，不修改 `config.toml`，不按模型名或价格推断 provider。
- `modelProvider` 只进入 `thread/start` 和 `thread/resume`；永不进入 Codex `turn/start`。
- 已有消息的线程换 provider 前必须确认；取消时不恢复、不发送，也不新开会话。
- 显式恢复必须确认响应中的 provider；缺失或不一致时不得继续 turn。
- 重试上下文放在 cdx RPC 信封的顶层 `modelSelection`，发给 Codex 前移除。
- 不使用 `git commit`；本轮只修改工作树。
- 改 Web 行为后运行 `node --test public/*.test.mjs` 和 `bash e2e/run-web.sh`；改桌面后运行
  `cd desktop && go vet ./... && go test ./... && go tool viva vet`；根模块运行
  `go vet ./... && go test ./...`。

## Review Focus

- Codex 忽略 `model/list.modelProvider` 时，同一模型仍以不同 provider 各出现一次。
- cdx 的 `modelSelection` 可能被误传进 Codex 的 `turn/start` 或第三个参数。
- 没有 `modelProvider` 的旧线程被用户明确选择 provider 时，不能把配置兜底误认作已确认。
- 历史线程使用的模型已从目录消失时，恢复中的当前模型仍必须有一个不重复的选项。
- 确认被取消或恢复失败时，草稿、队列和当前线程不能被清空，也不能先发 turn 再补救。

---

### Task 1: 在公共内核组装模型对

**Files:**
- Modify: `api/wire.go`
- Create: `internal/kernel/models.go`
- Create: `internal/kernel/models_test.go`

**Interfaces:**
- Produces: `api.Model.Provider string`（JSON `provider`）与
  `api.Model.ProviderLabel string`（JSON `providerLabel`）。
- Produces: `kernel.ModelChoice{ProviderID, ProviderName, Value, Label, Description string;
  IsDefault bool; DefaultEffort string; Efforts []string}`。
- Produces: `func (k *Kernel) ModelChoices(ctx context.Context, currentProvider, currentModel string) []ModelChoice`。
  函数永不因目录不可用返回 error；当前配置项和已有成功结果仍要返回。

- [ ] **Step 1: 写失败的目录组合测试。** 在 `models_test.go` 用 `SetRPCCall` 记录请求并覆盖：
  `TestModelChoicesPairsEachListWithItsProvider`（A 返回 `only-a`、B 返回 `only-b`，结果各自带
  请求时的 provider）、`TestModelChoicesKeepsSameModelAcrossProviders`（两边都返回 `shared`，
  结果有两个 `{provider, shared}`）、`TestModelChoicesTrustsRepeatedBackendCatalog`（两边都
  返回整份目录，不跨 provider 去重）、`TestModelChoicesSkipsFailedProvider`（B 的
  `model/list` 报错，A 仍返回且没有 B 项）、
  `TestModelChoicesFallsBackWhenProvidersUnsupported`（`modelProvider/list` 报
  method not found，只请求一次无参 `model/list`，结果归到 `currentProvider`）和
  `TestModelChoicesAddsConfiguredPairOnce`（目录没有当前模型时补一项，已有则不重复）。
- [ ] **Step 2: 跑 `go test ./internal/kernel -run TestModelChoices -v`。** 预期包因
  `ModelChoices` 和 `ModelChoice` 尚未定义而失败。
- [ ] **Step 3: 实现最小内核函数。** 先读 `modelProvider/list`，按后端顺序逐 provider 调
  `model/list {"modelProvider": id}`；过滤隐藏项，按 `(provider, value)` 去重，保留每个
  provider 返回的顺序。provider 名为空用 ID；任何 provider 失败只丢弃该 provider。provider
  列表不可用时退回一次无参 `model/list`，且只归给 `currentProvider`。最后用完整键补当前配置
  模型。模型字段转换沿用 `server.go` 现在对 `model`/`id`、`displayName`、
  `supportedReasoningEfforts` 的读取规则。
- [ ] **Step 4: 再跑 Task 1 的命令。** 六个测试通过；`go test ./internal/kernel` 没有回归。

### Task 2: Bootstrap 返回带 provider 的模型表

**Files:**
- Modify: `internal/web/server.go`
- Modify: `internal/web/server_test.go`

**Interfaces:**
- Consumes: Task 1 的 `Kernel.ModelChoices` 与 `api.Model` 新字段。
- Produces: `GET /api/bootstrap` 的每个 `models[]` 都有 `provider`、`providerLabel`；
  `defaultModel` 与 `provider` 继续分别表示配置中的模型和 provider，不新增第二套默认值。

- [ ] **Step 1: 扩展现有 fake app-server 并写失败断言。** 让脚本回应
  `modelProvider/list` 和按 provider 返回不同目录的 `model/list`。在
  `TestBootstrapCarriesProviderModels` 断言 A/B 两个 `shared` 都返回且 provider 不同；在
  `TestBootstrapKeepsAvailableProvidersAfterOneFailure` 让 B 列出错，断言 HTTP 200、A 仍在、
  没有错标成 B；在 `TestBootstrapUsesLegacyModelList` 删除 `modelProvider/list` 分支，断言
  旧响应仍成功且模型归当前配置 provider。
- [ ] **Step 2: 跑 `go test ./internal/web -run 'TestBootstrap(Carries|Keeps|Uses)' -v`。**
  预期缺少 provider 字段或新方法调用时失败。
- [ ] **Step 3: 改 bootstrap 的读取顺序。** `config/read` 仍与 account/rate 查询并行，但先解析
  `model_provider`、`model` 后调用一次 `ModelChoices`；删除适配层自己的无 provider
  `model/list` 组装。只把 `ModelChoice` 映射成 `api.Model`，不在这里重做去重、降级或默认选择。
- [ ] **Step 4: 跑 `go test ./internal/web`。** Bootstrap、权限、账号和静态路由测试全部通过。

### Task 3: 内核校验恢复结果并按模型对重试

**Files:**
- Modify: `api/wire.go`
- Create: `internal/kernel/modelselection.go`
- Modify: `internal/kernel/conversation.go`
- Create: `internal/kernel/modelselection_test.go`

**Interfaces:**
- Produces: `api.ModelSelection{Provider, Model string}`，JSON 字段为 `provider`、`model`。
- Produces: 内核私有 `ModelSelection{Provider, Model string}` 和
  `func (k *Kernel) RPCWithModelSelection(ctx context.Context, method string, params json.RawMessage,
  timeout time.Duration, selection *ModelSelection) (json.RawMessage, error)`。
- Preserves: `Kernel.RPC` 等价于带 `nil` 选择调用，不改变已有普通 RPC。
- Produces: 所有显式 `thread/resume` 的返回校验；成功后把 response 原样交回，缺失或不等于请求
  `modelProvider` 时返回含两者值的错误。

- [ ] **Step 1: 用 `SetRPCCall` 写失败测试。** 覆盖
  `TestRPCWithSelectionResumesAndRetriesTurn`（先 `turn/start` 报 thread not found，再
  `thread/resume`，请求含 threadId/选中的 model/modelProvider；返回 B，最后重发原 turn）、
  `TestRPCWithSelectionStopsWhenResumeProviderDiffers`、
  `TestRPCWithSelectionStopsWhenResumeOmitsProvider`、
  `TestRPCWithoutSelectionKeepsThreadIDOnlyResume` 和
  `TestRPCValidatesStandaloneExplicitResume`。记录每次参数，断言没有测试修改 cdx 选择值。
- [ ] **Step 2: 跑 `go test ./internal/kernel -run 'TestRPC(With|Validates)' -v`。** 预期新签名和
  校验尚未存在。
- [ ] **Step 3: 实现调用与校验。** 内核用注入的 `rpcCall`；普通 `thread/resume` 若 params 里
  有 `modelProvider`，只返回 provider 与它相同的成功结果。`turn/start` 报 thread not found
  且 selection 完整时，以 threadId、model、modelProvider 恢复并经过同一个校验，再重发原
  turn；没有 selection 时保留旧的 threadId-only 恢复。
- [ ] **Step 4: 跑 `go test ./internal/kernel`。** 新测试和现有内核测试通过。

### Task 4: 让 Web 与桌面客户端传递独立的重试元数据

**Files:**
- Modify: `internal/web/server.go`
- Modify: `internal/web/server_test.go`
- Modify: `desktop/cdxclient/client.go`
- Modify: `desktop/cdxclient/adapter.go`
- Modify: `desktop/cdxclient/client_test.go`
- Modify: `desktop/app/backend.go`
- Modify: `desktop/app/apptest/apptest.go`

**Interfaces:**
- Web wire: `POST /api/rpc` 可带顶层
  `modelSelection: {"provider":"B","model":"m"}`；`params` 原样转发。只有 `turn/start` 接受
  该字段，字段不完整返回 HTTP 400。
- Go client: `Client.RPCWithModelSelection(ctx, method, params, timeoutMs, *api.ModelSelection)`；
  原 `RPC` 传 `nil`。`Backend` 与 `cdxclient` adapter 暴露同名方法。
- Test seam: `apptest.RPCCall` 增加 `ModelSelection *api.ModelSelection`；`Fake` 增加
  `RPCWithSelectionFn`，未设置时退回现有 `RPCFn`，不重写所有旧 fake。

- [ ] **Step 1: 写失败传输测试。** Web 测试让 fake app-server 重现 thread not found，断言
  `/api/rpc` 顶层选择只用于恢复，第一次和重试的 `turn/start.params` 都没有
  `modelProvider`/`modelSelection`；另断言普通 `thread/list` 带该字段被 400 拒绝。客户端测试
  用 `httptest` 抓 body，断言元数据与 params 同级；adapter 测试断言选择传到 client。
- [ ] **Step 2: 跑定向测试。**
  `go test ./internal/web -run TestRPCSelection -v` 与
  `cd desktop && go test ./cdxclient -run RPCWithModelSelection -v`，
  预期签名、字段或记录缺失而失败。
- [ ] **Step 3: 实现最小穿透。** Web handler 解码 `api.ModelSelection` 并转换为内核类型，经
  `RPCWithModelSelection` 调用；不往 `params` 写任何字段。Go client 只把非空选择加到 cdx 的
  HTTP body。adapter、Backend 和 Fake 原样记录或转发。
- [ ] **Step 4: 跑根模块 `go test ./internal/web ./internal/kernel` 与桌面
  `go test ./cdxclient ./app/apptest`。** 旧 `RPC` 测试不能改变请求形状或失败。

### Task 5: Web 用模型对驱动二级选单与恢复

**Files:**
- Create: `public/modelpair.js`
- Create: `public/model-provider.test.mjs`
- Modify: `public/index.html`
- Modify: `public/style.css`
- Modify: `public/app.js`

**Interfaces:**
- Produces global `CdxModelPair`：
  `key(pair)` 返回 `[provider,model]` 的 JSON 键；`same(a,b)`；
  `group(models, selected)` 按 provider 分组并标记当前叶子；
  `migrate(savedPair, savedModel, models, fallback)`；`matches(query, model)` 返回全部命中，
  不自行取第一项。
- `createDropdown` 增加 `setGroups(groups, preferred)`；group 为
  `{value,label,options:[{value,label,provider,model,...}]}`。一级点击只展开，不调用
  `onSelect`；叶子点击才返回完整 option。
- `state.modelChoice` 是唯一的当前选择；`LS` 新键 `modelSelection` 保存同一对象。旧的
  `model` 只在 fallback provider 下有唯一同名项时迁移。

- [ ] **Step 1: 写 Node 失败测试。** 在 `model-provider.test.mjs` 覆盖：键不靠分隔符拼串；
  两个 provider 的同名模型分组不相合；迁移不把旧模型分给非 fallback provider；目录失效回到
  fallback；查询命中两项返回两项。测试同时读取 `app.js` 的相关函数，用 fake dropdown
  断言 provider 点击没有调用 `onSelect`，线程返回的未知模型对会生成一个「来自该会话」选项。
- [ ] **Step 2: 跑 `node --test public/model-provider.test.mjs`。** 预期模块与函数缺失。
- [ ] **Step 3: 加入纯模型对函数和分组菜单。** 新脚本在 `app.js` 前加载。Web 默认渲染
  provider 一级、模型二级；一级只改变展开的 provider，叶子才更新 `state.modelChoice`。
  `buildModelSelect`、`currentModel`、effort 默认值和 `/model` 全部比较模型对。`/model`
  查询多命中时只列候选，不改选择。恢复线程时读取 `res.modelProvider`；响应有值就按它加项，
  缺失就保留「provider 未确认」标记，不从模型名推断。
- [ ] **Step 4: 跑 `node --test public/*.test.mjs`。** 新测试和原有静态/行为测试通过。

### Task 6: Web 发送前确认、恢复线程并保留重试上下文

**Files:**
- Modify: `public/app.js`
- Modify: `public/model-provider.test.mjs`
- Modify: `e2e/fake-codex/fake_codex.py`
- Create: `e2e/web/tests/model-provider.spec.mjs`

**Interfaces:**
- `rpc(method, params, timeoutMs, opts)` 在 `opts.modelSelection` 存在时把它放到 cdx body
  顶层；`opts.signal` 仍表示取消。模型 provider 不进入 `params`。
- Web 发送辅助函数统一输出三种决定：新线程用
  `thread/start {cwd, model, modelProvider, ...}`；同 provider 直接 `turn/start`；已有线程
  的显式 provider 变化先恢复。显式切换的 resume body 只含 `threadId`、`model`、
  `modelProvider`。HTTP 返回成功后线程 provider 才改成目标值。
- 有历史且需要确认时复用 `openDialog`，取消后不发 RPC；确认才进入恢复。恢复错误不动草稿。
  正常 `turn/start` 带 `modelSelection`；不再由浏览器用 threadId-only resume 抢在内核前重试。

- [ ] **Step 1: 写失败状态测试和 E2E。** Node 测试用 fake `rpc` 断言：(a) A 的 `shared` 与 B
  的 `shared` 各启动一次正确 provider；(b) 新线程只把 provider 放 `thread/start`；(c) 同 provider
  换模型不发 resume；(d) A 的历史线程选 B 后取消没有 resume/turn；(e) 确认按
  resume→turn 顺序；(f) resume 失败不发 turn、草稿仍在；(g) turn 的 cdx body 带
  `modelSelection`，params 不带 provider；(h) 无 provider 的旧线程明确选 A 也会先恢复。
  E2E fake 同时提供 A/B 与两个 `shared`，并在页面检查一级只列 provider、二级只列该 provider
  的模型、取消/确认按钮和刷新后的线程 provider。
- [ ] **Step 2: 跑 `node --test public/model-provider.test.mjs`。** 预期确认与调用顺序断言失败；
  用 `bash e2e/run-web.sh --grep MODEL-PROVIDER` 只跑新增用例，确认 UI 形态当前不存在。
- [ ] **Step 3: 改唯一发送路径。** 在创建/复用线程前先算是否需要恢复；不要在选择菜单时发
  RPC。确认成功后先 await resume，由内核校验 B 已返回；再调 turn。新线程完成时记录
  `thread/start` 的模型/provider。仅在显式模型对存在时把该对作为顶层 `modelSelection` 交给
  turn，删除旧的客户端 threadId-only 重试分支。取消和恢复失败都早于状态清理。
- [ ] **Step 4: 更新 fake codex 并跑验证。** fake 的 provider 列表、按 provider 的模型响应、
  resume 返回 provider、线程 provider 记录都要真实变化；最后运行
  `node --test public/*.test.mjs` 与 `bash e2e/run-web.sh`。

### Task 7: 桌面状态、线程恢复和发送共用同一模型对

**Files:**
- Modify: `desktop/app/state.go`
- Modify: `desktop/app/conversation.go`
- Modify: `desktop/app/composer.go`
- Modify: `desktop/app/state_test.go`
- Modify: `desktop/app/conversation_test.go`
- Modify: `desktop/app/composer_test.go`
- Modify: `desktop/app/apptest/apptest.go`

**Interfaces:**
- `State` 增加 `ModelProvider string`；`State.ModelChoice() (provider, model string)` 与
  `State.SetModelChoice(provider, model string)` 是写入口，`ModelOption` 只按完整对匹配。
- `threadDetail` 增加 `ModelProvider string`；空值表示后端没有确认，不用
  `State.ModelProvider` 填造 provenance。
- 发送产生 `ProviderSwitchRequired{Current, Target string}`。`Send` 在需要确认时不清草稿、
  不入队、不改线程地返回它；`SendConfirmed` 才执行 resume→turn。没有该情况的 `Send` 行为
  不变。
- 新线程 `thread/start` 带 provider；同 provider 的 turn 不带 provider；显式恢复使用
  普通 `RPC` 的 `thread/resume` params（threadId、model、modelProvider），由内核校验响应；
  随后 turn 的 cdx 顶层信封才带模型对，Codex params 仍只有 model/effort。

- [ ] **Step 1: 写失败的 app 测试。** 用 Fake 记录模型对与调用顺序，覆盖：bootstrap 默认完整
  对、恢复线程使用响应 provider、目录中消失的线程模型被保留、没有 provider 的旧线程显式选 A
  先恢复、A→B 首次 `Send` 返回确认错误且草稿仍在、取消路径零 RPC、`SendConfirmed` 按
  resume→turn、resume provider 不符不发 turn、重启 retry 的顶层选择不出现于 params。另断言
  B 和 A 的 `shared` 是两个 `ModelOption`，改同 provider 模型不恢复线程。
- [ ] **Step 2: 跑 `cd desktop && go test ./app -run 'Test(ModelChoice|ProviderSwitch|RestartRetry)' -v`。**
  预期字段与错误类型尚未存在。
- [ ] **Step 3: 实现状态和调用。** bootstrap 保存默认对；读取线程把响应 provider 与模型一起
  应用到状态。`send` 先判断新线程、同 provider、显式切换三条路径；只有切换会构造需要确认的
  错误。`SendConfirmed` 恢复并核对后端结果后才把线程 provider 改成目标，再启动 turn。
  app-server 重启的重试完全交给内核，桌面不再先发 threadId-only resume。
- [ ] **Step 4: 跑 `cd desktop && go test ./app`。** 旧发送、编辑重发、队列和线程恢复测试通过。

### Task 8: Viva 菜单与确认界面

**Files:**
- Modify: `desktop/ui/composer.go`
- Modify: `desktop/ui/model.go`
- Modify: `desktop/ui/composer_test.go`
- Modify: `desktop/ui/commands_test.go`

**Interfaces:**
- 这版 Viva 采用 spec 允许的扁平回退：每个菜单项显示
  `ProviderLabel · ModelLabel`，选中项按 `(provider, model)` 标 Checked；相同模型仍有两项。
- `modelPicker` 只调用 `State.SetModelChoice`。发送按钮和 auto-send 遇到
  `ProviderSwitchRequired` 时打开确认 Modal，显示当前/目标 provider 和「当前会话上下文将发送给
  目标 provider」，确认调用 `SendConfirmed`，取消不改状态。

- [ ] **Step 1: 写失败的 Viva 快照/行为测试。** 同一模型源为 A、B 时菜单有两个带 provider 的
  label，只勾当前对；点击菜单不调用发送接口。历史线程 A 选 B 后点发送，首帧出现确认文案且
  Fake 无 RPC；取消后仍无 RPC，确认后才出现 resume 和 turn。auto-send 遇到同一情况也先弹框，
  不能绕过确认。
- [ ] **Step 2: 跑 `cd desktop && go test ./ui -run 'TestModelPicker|TestProviderSwitch' -v`。**
  预期没有 provider label、Modal 或确认后入口。
- [ ] **Step 3: 实现菜单与确认。** 从 `Boot.Models` 构造完整标签并比较模型对；把两种发送入口
  都接到同一个发送前分流函数，Modal 确认才调用 `SendConfirmed`。不改菜单枚举、effort 和权限
  控件的既有行为。
- [ ] **Step 4: 跑桌面完整检查。** 在 `desktop/` 运行
  `go vet ./... && go test ./... && go tool viva vet`。

### Task 9: 回归、边界与完成检查

**Files:**
- Modify as required only by failures found in this task。

**Interfaces:**
- Consumes every interface above；不增加新公共 API。

- [ ] **Step 1: 逐条对照验收标准做缺口检查。** 从 spec 的 11 条验收抄出证据位置或测试名；
  特别确认“取消零 RPC”“resume 缺 provider 不 turn”“模型对从目录消失仍显示”“重试元数据未进入
  Codex”“扁平回退仍显示 provider”都已有断言。缺哪一条就在拥有该行为的任务里先补失败测试再修。
- [ ] **Step 2: 跑根模块检查。**
  `node --test public/*.test.mjs && go vet ./... && go test ./...`，预期全部通过。
- [ ] **Step 3: 跑 Web E2E。** `bash e2e/run-web.sh`，预期新增的 provider 菜单、刷新恢复和
  切换确认用例通过，旧聊天/权限/文件用例不回归。
- [ ] **Step 4: 跑桌面检查。**
  `cd desktop && go vet ./... && go test ./... && go tool viva vet`，预期全部通过。
- [ ] **Step 5: 检查最终 diff 的协议边界。** 搜索所有 `turn/start` 构造点和 `modelProvider`：
  `modelProvider` 只能出现在 `thread/start`、`thread/resume` 的 Codex params；cdx 顶层
  `modelSelection` 使用 `provider` 字段。Codex turn params 中一个也不能有。工作树只包含本计划
  相关文件，不提交。
