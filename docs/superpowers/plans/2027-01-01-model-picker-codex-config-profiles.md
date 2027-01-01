# Codex 配置 profile 模型选单 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox syntax for tracking.

**Goal:** 让 Web 与 Desktop 的模型选单发现基础 `config.toml` 和所有 `<name>.config.toml` profile，并在创建或恢复 thread 时把所选来源的模型层交给 Codex。

**Architecture:** 内核读取 `$CODEX_HOME` 中的模型相关配置和显式目录，形成只包含不透明来源 ID 的模型列表；前端只回传 `{source, provider, model}`。内核按来源重建只含模型键的配置层，在 `thread/start`、`thread/resume` 和重启后的恢复中注入，前端与日志都看不到原始配置。

**Tech Stack:** Go 1.21、`github.com/pelletier/go-toml/v2`、vanilla JS/Node test、Viva Desktop、现有 app-server JSON-RPC。

**Spec:** `docs/superpowers/specs/2027-01-01-model-picker-codex-config-profiles.md`

## Global Constraints

- Spec 是唯一行为依据；不得把 profile 的 hooks、MCP、插件、项目层或沙箱设置带入模型切换。
- 不修改 `$CODEX_HOME/config.toml`、任何 profile 或目录 JSON；不启动第二套 app-server。
- API、前端状态、日志和错误中不得出现 provider 定义、内联凭据或目录文件路径。
- 只接受内核枚举出的来源 ID；不得把来源映射成前端可传入的任意文件路径。
- 保留工作区全部已有改动；本次不提交、不建分支、不推送。
- 新能力先写失败测试再实现。每个任务结束运行其指定测试；最终运行根 Go 测试、Node 测试、Web E2E、Desktop vet/test/Viva vet。
- 生产路径由 `cmd/cdx` 把与 app-server 相同的 Codex home 显式传给内核；测试没有显式设置时不启用文件发现，继续走旧兼容路径。

## Review Focus

- 同一 provider ID 出现在基础配置和 profile 中：菜单不能合并两组，选择任一来源都必须恢复对应端点。
- 目录损坏或 profile TOML 损坏：只禁用该来源，不能复用基础目录或让其它来源失败。
- 旧 Web/Desktop 保存值没有 `source`：只有 provider 与模型在全部来源中唯一命中时才迁移，否则回基础默认值。
- 非模型配置键与凭据：即使 profile 中有 hooks/MCP/内联 token，发给 Codex 的模型层和所有前端输出都不得包含它们。
- 创建、显式恢复、app-server 重启后的自动恢复：三条路径使用同一来源模型层，响应 provider 不符时都不能继续发送。

---

### Task 1: 内核发现配置来源并生成模型对

**Files:**
- Create: `internal/kernel/modelconfig.go`
- Create: `internal/kernel/modelconfig_test.go`
- Modify: `internal/kernel/models.go`、`internal/kernel/models_test.go`
- Modify: `internal/kernel/kernel.go`、`internal/web/server.go`、`internal/web/server_test.go`
- Modify: `api/wire.go`、`cmd/cdx/main.go`、`internal/appserver/client.go`
- Modify: `go.mod`、`go.sum`（新增 TOML parser）

**Interfaces:**
- `kernel.Config` 增加 `ModelConfigDir string`；`web.Config` 增加 `CodexHome string` 并传给内核。
- `appserver.CodexHome() string` 返回 `CODEX_HOME`，未设置时返回 `<home>/.codex`；`cmd/cdx` 用它填写 `web.Config.CodexHome`。
- `api.Model` 增加 `Source string json:"source"`、`SourceLabel string json:"sourceLabel,omitempty"`、`Disabled bool json:"disabled,omitempty"`、`DisabledReason string json:"disabledReason,omitempty"`；`api.Bootstrap` 增加 `DefaultSource string json:"defaultSource"`；`api.ModelSelection` 增加 `Source string json:"source,omitempty"`。
- `kernel.ModelChoice` 增加同名字段 `SourceID`、`SourceLabel`、`Disabled`、`DisabledReason`。
- 新文件内部接口：
  `type modelConfigSource struct { ID, Label, ProviderID, ProviderName, Model, CatalogPath string; Layer map[string]any; DisabledReason string }`
  `func discoverModelConfigSources(dir string) ([]modelConfigSource, error)`
  `func modelChoicesFromSources(sources []modelConfigSource, currentProvider, currentModel string) []ModelChoice`

- [ ] **Step 1: 写来源发现的失败测试。** 在临时目录创建 4 模型的基础 `config.toml` 和 2 模型的 `wb2api.config.toml`，调用 `discoverModelConfigSources`，断言来源顺序为 `base`、`wb2api`，目录与 provider 各自正确，`wb2api` 模型没有出现在基础来源。另写同 provider 两份配置、坏 JSON、缺 provider 定义、无显式目录四个表驱动用例，断言前三个按来源局部失败，最后一个只含配置当前模型。
- [ ] **Step 2: 跑失败测试。** `cd /Users/edy/workspace/yujinping.top/cdx && go test ./internal/kernel -run 'TestDiscoverModelConfigSources|TestModelChoicesFromSources' -count=1`；预期因新文件和符号不存在而失败。
- [ ] **Step 3: 实现来源发现。** 用 `pelletier/go-toml/v2` 解析 TOML，基础配置先加载，profile 按文件名排序并覆盖 `model`、`model_provider`、`model_catalog_json`、`model_reasoning_effort`；provider 表按 ID 合并后只保存选中的定义。解析目录 JSON 的 `slug`、`display_name`、`description`、`default_reasoning_level`、`supported_reasoning_levels[].effort`，过滤非列表可见项。来源 ID：基础文件为 `base`，profile 为文件名中的 `<name>`；若 profile 名为 `base` 则用 `profile:base`。
- [ ] **Step 4: 接入选单。** `ModelChoices` 在 `ModelConfigDir` 非空且发现到配置来源时直接转换这些来源；否则保留现有 app-server 查询路径。来源当前模型标为默认兜底；无效目录的当前模型标 `Disabled` 并带原因。不要调用 `modelProvider/list` 后把全局目录复制给每个来源。
- [ ] **Step 5: 把不透明来源和默认来源带到 bootstrap。** 扩展 API 类型和 web 映射；`DefaultSource` 只由基础来源的 `(provider, model)` 命中得到，旧 app-server 路径保持空值。生产启动传 `CodexHome`，测试不传时行为不变。
- [ ] **Step 6: 跑任务测试。** `go test ./internal/kernel ./internal/web ./internal/appserver -run 'Model|Bootstrap' -count=1`；全部通过，且 JSON 测试断言没有 `Layer`、目录路径或 provider 凭据。

### Task 2: 通过 thread 模型层落地来源

**Files:**
- Modify: `internal/kernel/modelconfig.go`、`internal/kernel/modelselection.go`
- Modify: `internal/kernel/modelselection_test.go`、`internal/kernel/conversation_test.go`
- Modify: `internal/web/server.go`、`internal/web/server_test.go`

**Interfaces:**
- `kernel.ModelSelection` 增加 `Source string`；完整条件仍是 provider 与 model 非空，source 可为空以兼容旧调用。
- `RPCWithModelSelection(ctx, method, params, timeout, selection)` 签名不变，但处理：
  `thread/start`、`thread/resume` 时先按来源注入模型层；`turn/start` 不注入，只在其 `thread not found` 恢复路径中使用同一模型层。
- 内部接口：`func (k *Kernel) modelConfigLayer(selection ModelSelection) (map[string]any, error)` 返回只含有效 `model`、`model_provider`、`model_catalog_json`、可选 `model_reasoning_effort` 和 `model_providers.<provider>` 的层；未知来源、provider 与来源不符或模型不在来源目录中时返回错误。
- `/api/rpc` 顶层 `modelSelection` 允许用于 `thread/start`、`thread/resume`、`turn/start`，解码来源并传给内核；请求体中的 cdx 元数据仍不得进入 Codex params。

- [ ] **Step 1: 写 RPC 失败测试。** fake RPC 记录 params，Set `ModelConfigDir` 后分别调用三个方法。断言 start/resume 注入同一个模型层，turn/start 本身不含 `config`，重启失败后的自动 restore 含模型层并只重试一次。断言 profile 里的 hooks/MCP/凭据其它键没有进入 `config`，默认基础调用与无来源旧调用不改变原有断言。再断言未知来源在第一次 RPC 前失败。
- [ ] **Step 2: 跑失败测试。** `go test ./internal/kernel -run 'ModelSelection|ThreadModelConfig' -count=1`；预期新断言失败。
- [ ] **Step 3: 实现模型层注入。** 从同一份来源快照验证 `(source, provider, model)`，复制调用者已有 `config` 后只覆盖上述模型键；合并 `model_providers` 时保留调用者其它 provider，只替换选中 provider。返回给 Codex 的 params 不出现 `source` 或 cdx 元数据。
- [ ] **Step 4: 更新恢复路径。** `thread/resume` 直接调用也先注入再校验响应 provider；`turn/start` 的 `thread not found` 重试构造的 resume params 带同一模型层。任何模型层解析、恢复 RPC 或 provider 校验失败都不得调用/重试 turn。
- [ ] **Step 5: 更新 Web RPC 解码。** 三种方法均接受可选 `source`；source 非空时仍必须同时有 provider 与 model。未知字段元数据继续由 handleRPC 剥离，不能转发。
- [ ] **Step 6: 跑任务测试。** `go test ./internal/kernel ./internal/web -run 'ModelSelection|ThreadModelConfig|RPC' -count=1`；通过。

### Task 3: Web 模型身份、菜单与请求携带来源

**Files:**
- Modify: `public/modelpair.js`、`public/model-provider.test.mjs`
- Modify: `public/app.js`
- Modify: `public/index.html`（仅模型菜单文案/属性需要时）

**Interfaces:**
- `CdxModelPair.pairOf(x)` 返回 `{source, provider, model}`；`key` 等于 `JSON.stringify([source, provider, model])`；`same` 比较三元组。
- `group(models, selected)` 以 `(source, provider)` 分组，组值仍为不透明字符串；provider 显示名重复时在组标签追加 `（<sourceLabel 或 source>）`，不合并来源。
- `migrate` 先精确匹配三元组；旧 `{provider, model}` 只有跨来源唯一命中才接收；旧模型字符串仍只在 fallback 的 provider 下唯一命中时接收，并把命中项的 source 写入返回值。
- `matches` 搜索 provider、source、模型及各自显示名。
- `state.modelChoice`、localStorage 的 `modelSelection`、线程创建/恢复请求顶层 `modelSelection` 都保存 `{source, provider, model}`。`state.threadSource` 记录当前 thread 已确认来源。

- [ ] **Step 1: 写失败 Node 测试。** 覆盖：两个来源同一 provider 不合并且标签消歧；同名模型跨来源保留；旧保存值单命中迁移、多命中回退；`same/key` 比较来源；查询可用来源名命中。另用现有 app 测试风格断言只点 provider 不提交、切换跨来源/跨 provider 都进入同一确认流程。
- [ ] **Step 2: 跑失败测试。** `node --test public/model-provider.test.mjs`；预期旧实现按二元组合并或丢 source 的断言失败。
- [ ] **Step 3: 实现三元组纯函数。** 更新键、相等、分组、迁移和匹配；模型组仅展示当前 provider 的叶子项，disabled 项仍显示原因且不可选。
- [ ] **Step 4: 更新 Web 状态与文案。** Bootstrap 设置 `modelChoice` 时包含 `defaultSource`；用户选择保存完整三元组。创建、显式恢复 thread 的顶层 `modelSelection` 都带来源；判断是否需要恢复时比较 `threadSource` 与选择 source，再比较 provider。确认文案在 provider 重名时显示来源名。
- [ ] **Step 5: 更新 `/model` 与显示名。** `/model` 用三元组去重和选值；provider 展示函数接收 source，在多个来源同名时返回 `provider · source`。不得把 source 放进发给 Codex 的 params。
- [ ] **Step 6: 跑任务测试。** `node --test public/*.test.mjs`；全部通过。

### Task 4: Desktop 来源状态、菜单与 RPC

**Files:**
- Modify: `desktop/app/state.go`、`desktop/app/composer.go`、`desktop/app/conversation.go`
- Modify: `desktop/app/state_test.go`、`composer_test.go`、`conversation_test.go`、`gui_test.go` 中受签名影响的断言
- Modify: `desktop/ui/model.go`、`desktop/ui/composer.go` 及对应测试

**Interfaces:**
- `State.ModelChoice() api.ModelSelection`、`State.SetModelChoice(api.ModelSelection)`；`State.ModelSource` 与 `Current.ModelSource` 分别表示待发送和 thread 已确认来源。
- `modelSwitchTarget() (api.ModelSelection, bool)`：来源或 provider 任一不同都返回目标；同来源同 provider 只换模型不恢复。
- 创建、显式恢复与 `turn/start` 都调用 `Backend.RPCWithModelSelection`，分别传 `thread/start`、`thread/resume`、`turn/start` 的完整 `api.ModelSelection`。成功后把来源记入 `Conversation.ModelSource`。
- 线程详情没有来源时，只有 provider+model 在目录中恰好对应一个来源才补来源；多个来源时保留空值，不能猜端点。

- [ ] **Step 1: 写失败 Desktop 测试。** bootstrap 含 base 与 profile，选择 profile 后断言状态保存三元组；创建 thread 的 metadata 带 source；跨来源同 provider 触发确认与 resume；取消无 RPC；恢复响应 provider 不同不发送；重启重试保留 source；菜单用 provider 分组且同名时显示 source。
- [ ] **Step 2: 跑失败测试。** `cd desktop && go test ./app ./ui -run 'Model|ProviderSwitch|Thread' -count=1`；预期新字段和签名相关失败。
- [ ] **Step 3: 更新 Desktop 状态与线程确认。** 用 `api.ModelSelection` 贯穿选择、ModelOption、session fallback、线程详情和确认结构；比较来源优先于 provider，确认文案与 Web 用同一来源消歧规则。
- [ ] **Step 4: 更新 RPC 路径。** 三个方法都通过 `RPCWithModelSelection`；成功后记录来源，失败不改变已确认来源。历史线程来源歧义时保持空值。
- [ ] **Step 5: 更新 Viva 模型菜单。** 用原生子菜单把 `(source, provider)` 放在一级、只把该组模型名放在二级；provider 名重复时一级显示 sourceLabel；灰色模型展示禁用原因且不可提交；当前项按三元组标记；不得拍平成一级长列表。
- [ ] **Step 6: 跑任务测试。** `cd desktop && go test ./app ./ui ./cdxclient -count=1`；通过。

### Task 5: E2E、文档与集成收口

**Files:**
- Modify: `e2e/fake-codex/fake_codex.py`
- Create: `e2e/web/tests/model-profile.spec.mjs`
- Modify: `e2e/web/tests/model-provider.spec.mjs`（只更新与新身份冲突的旧断言）
- Modify: `docs/usage.md`、`README.md`（仅补 profile 模型来源说明）

**Interfaces:**
- fake app-server 的 `thread/start`、`thread/resume` 读取并记录 params 的 `config.model_providers`，返回顶层 `modelProvider`；测试夹具能在隔离 `CODEX_HOME` 写基础配置、profile 和两份目录。
- E2E 只验证协议与用户可见结果，不读取前端不可见的配置层做断言之外的调试输出。

- [ ] **Step 1: 写失败 Web E2E。** 夹具写入基础 1 个模型、`wb2api.config.toml` 1 个不同模型及各自目录；打开菜单断言两个 provider 各自的模型。选择 `wb2api` 新建 thread，fake 记录顶层 `modelProvider=wb2api` 且 config 只含该 provider 的模型层；已有 thread 切回基础来源时出现确认，取消无请求，确认后 resume 带目标模型层。
- [ ] **Step 2: 扩展 fake 与夹具到最小可过。** fake 不推断 provider；只按收到的 config/参数记录。测试临时文件按目录隔离，不碰真实 `~/.codex`。
- [ ] **Step 3: 补排障文档。** 在模型选择说明中写明：`config.toml` 与 `<name>.config.toml` 各自显式声明的 `model_catalog_json` 会进入菜单；坏目录只禁用对应来源；切模型不写配置。不要写凭据或用户本机路径。
- [ ] **Step 4: 跑完整验证。** 根目录运行 `node --test public/*.test.mjs && go vet ./... && go test ./... && bash e2e/run-web.sh`；desktop 运行 `go vet ./... && go test ./... && go tool viva vet`。记录唯一已存在于基线的 `desktop/e2e TestFILES01`；新增失败不得归为基线。
- [ ] **Step 5: 本地重装（终审后由控制者执行）。** Task 5 的 E2E 与文档完成并通过任务审查、再通过最终审查后，从根目录构建 `cdx` 并 `install -m 755` 到 `/usr/local/bin/cdx`；桌面用 `VERSION=0.16.19 ARCHS="amd64 arm64" BUNDLE_CDX=1 bash desktop/build-app.sh`，保留旧应用后安装到 `/Applications/cdx-desktop.app`，校验版本、架构、签名和内嵌 CLI。不得自动重启应用。

## Final Review Gate

任务逐项审查通过后，派独立终审检查 spec 的全部验收标准、三元组在 Web/Desktop 与内核之间的一致性、配置层泄漏和所有新增测试覆盖。终审无未解决问题后才执行 Task 5 Step 5 的重装；安装后只报告验证结果并提示用户手动重启。
