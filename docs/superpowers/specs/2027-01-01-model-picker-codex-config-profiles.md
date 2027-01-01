# 模型选单：发现 Codex 配置 profile 的 provider 与模型目录

> 状态：待批准 · 2027-01-01
>
> 一句话：模型选单必须同时看到用户放在 `$CODEX_HOME` 下的基础配置与
> `<name>.config.toml` profile；选择后只把这份配置的模型层交给对应的 thread，
> 不能用 app-server 启动时那份全局模型目录冒充所有 provider 的目录。

本 spec 修正
`2027-01-01-model-picker-provider-switch.md` 中把「provider 的模型」完全交给
`modelProvider/list` 与 `model/list(modelProvider)` 的假设，也取消该 spec 中
「不读取 Codex 配置文件、模型目录文件」的限制。其余关于两级菜单、选择身份、
上下文确认、恢复失败不发送、Web/桌面共用内核语义的要求继续有效；与本 spec
直接冲突的身份和切换规则以本 spec 为准。

## 1. 现场与根因

用户机器同时存在两份 Codex 配置：

- `$CODEX_HOME/config.toml`：当前 provider 是 `aliyun-bailian`，并设置
  `model_catalog_json` 指向包含 4 个模型的目录。
- `$CODEX_HOME/wb2api.config.toml`：这是 Codex profile。它声明 provider
  `wb2api` 和另一个包含 24 个模型的 `model_catalog_json`。

cdx 启动的是不带 profile 的 `codex app-server`。这个进程只知道基础
`config.toml`；它的 `modelProvider/list` 不会加载另一个 profile 文件，而
`model/list(modelProvider)` 仍使用进程唯一的全局 `model_catalog_json`，甚至会把
同一份 4 个模型的目录重复归给所有可见 provider。因此旧实现无论把菜单做成一级
还是二级，都看不到 `wb2api` 的 24 个模型。

Codex 的 `--profile` 又不能用于 `app-server`。当前协议允许在
`thread/start`、`thread/resume` 的 `config` 参数中按 thread 提供配置层；实测不设
全局 profile、只在 thread 配置层提供 `wb2api.config.toml` 的模型相关内容时，
Codex 接受 `wb2api + glm-5.3`。本方案使用这个协议能力，不启动第二套 app-server。

## 2. 目标行为

1. 启动或重新读取模型选单时，cdx 自动发现 `$CODEX_HOME/config.toml` 和
   `$CODEX_HOME/*.config.toml` 中可用于模型选择的配置来源。
2. 每个来源按「基础配置 → profile 覆盖」得到有效的 `model_provider`、`model`、
   `model_catalog_json` 与该 provider 的定义；显式目录里的可见模型属于这个来源，
   不复制给别的 provider。
3. 菜单必须使用 provider → 模型的两级结构：一级菜单只列 provider 分组，展开
   分组后的二级菜单只列该组模型；不能把所有 provider 的模型拍平成一列。不同
   来源恰好显示同名 provider 时，一级同时显示 profile 名来区分；不能把它们的
   模型合并。
4. 选中一个模型后，创建、恢复 thread 时把该来源的模型层交给 Codex。后续轮次
   真正走这个 provider，而不是沿用基础配置的默认 provider；不修改任何用户配置。
5. Web 与 Desktop 都显示同一份结果，并继续使用现有的换 provider 上下文确认、
   恢复成功后才发送、失败不静默重试规则。

## 3. 规则

### Ruling 1：配置来源也是隐藏身份的一部分

用户可选的完整身份是 `(来源 ID, provider ID, 模型 ID)`，显示时以 provider 和
模型为主。来源 ID 由 cdx 生成：基础 `config.toml` 使用保留值 `base`，profile
使用 `<name>.config.toml` 中的 `<name>`。来源 ID、目录路径和原始配置只留在后端，
不返回 Web/Desktop，也不写进 Codex 的模型字段。

同一个 provider ID 在两份配置中即使模型目录完全相同也保留为两个来源，因为端点、
凭据或其它 provider 设置可能不同。同一来源内才按模型 ID 去重。这个补充取代旧
spec 中只按 `(provider, model)` 判断选项相等的规则。

### Ruling 2：只解析模型相关的配置层

cdx 按 Codex profile 的覆盖语义处理这些键：

- `model`
- `model_provider`
- `model_catalog_json`
- `model_reasoning_effort`（存在时用于默认值）
- `model_providers.<选中的 provider ID>` 的完整定义

profile 里的 hooks、MCP、插件、项目信任、沙箱等其它设置不属于“换模型”，不得随
模型选择偷偷生效。provider 定义可能包含内联凭据，所以它只能由后端通过
app-server 的 stdin JSON-RPC 发送；不得出现在 HTTP 响应、URL、日志、错误文案或
命令行参数中。

`$CODEX_HOME` 的解析规则必须与启动 app-server 时一致。只接受该目录下的基础文件
与直属 `<name>.config.toml`，不能接受前端传来的任意路径。

### Ruling 3：模型目录决定来源内的可选项

来源显式设置 `model_catalog_json` 时，cdx 读取该 JSON 的模型目录，沿用 Codex 的
可见性规则，保留 slug、显示名、说明和推理强度。目录缺失或无效时，该来源显示
可读错误并禁用其目录项；仍然保留配置中的当前 `(provider, model)` 作为该项的
可恢复兜底，不能拿基础目录或另一个 profile 的目录补上。

来源没有显式目录时，不推导“文件名等于 provider ID”；它只显示配置里当前明确
写出的模型。需要完整目录的 profile 应在自己的 `model_catalog_json` 声明文件。
这张目录与来源的关联只来自该来源的有效配置，不按模型名、价格或端点猜测。

基础 app-server 自身的 `model/list` 可继续用于没有 profile 覆盖的兼容路径，但
不能把它返回的全局目录复制到每一个已知 provider。来源发现成功时，显式
`model_catalog_json` 是该来源模型列表的权威来源。

### Ruling 4：选择通过 thread 模型层落地

`thread/start` 与 `thread/resume` 同时带顶层 `model`、`modelProvider`，并在
`config` 中带 Ruling 2 的模型层：有效的 `model`、`model_provider`、
`model_catalog_json` 和选中的单个 provider 定义。只发送这些键。即使来源是
provider 看起来相同的另一份 profile，也必须恢复 thread，让新的端点定义成为
该 thread 的实际配置。

同来源、同 provider 只换模型时继续直接发下一轮；来源或 provider 任一变化都视为
切换。已有对话内容时，切换前的确认必须写清上下文会发往哪个 provider；来源名
用于消歧。取消时不调用 resume/start，也不发送 turn。恢复响应缺少 provider、
provider 不同或 RPC 失败时都不发送，并完整显示错误。

app-server 重启后的 `thread not found` 重试也必须带同一来源的模型层先恢复；
恢复结果未确认目标 provider 时不得重试 turn。

### Ruling 5：Web 与 Desktop 保存来源引用，不保存配置内容

Bootstrap/模型列表向前端提供稳定的来源 ID、provider 名、模型元数据及可用/禁用
原因。Web 的本地保存值和 Desktop 的进程内选择状态保存
`{来源 ID, provider ID, 模型 ID}`；只迁移能唯一解析到已知来源的旧模型值，歧义
时按当前基础配置回退。前端不接收或持久化 provider 配置、API key、目录文件路径。

用户做出选择仍只改变待发送设置，不立即改 `config.toml`，也不立即创建或恢复
thread。配置和目录的修改不要求热更新；下一次启动 cdx 时重新发现即可。

## 4. 数据流

1. 内核解析 `CODEX_HOME`，枚举 `base` 与直属 profile，形成只读来源快照。
2. 内核合并基础配置和 profile 的模型相关键，解析显式目录，生成去重后的模型对。
3. 模型列表与启动数据只暴露来源 ID 和可显示的模型元数据。
4. 用户选定模型后，前端只回传来源 ID、provider ID、模型 ID。
5. 内核用来源 ID 找回服务端快照，构造模型层；创建或恢复 thread 时发送。
6. thread 返回的 provider 必须与请求一致，之后才记录为已确认并允许发送 turn。

来源快照至少以 `CODEX_HOME`、基础/配置文件的路径与修改时间、目录文件的修改时间
为失效条件。一次操作内始终使用同一份快照，避免解析到一半配置被改写后把 A 的
目录和 B 的端点拼在一起。解析和 RPC 失败只影响对应来源，不拖垮其它来源和基础
聊天。

## 5. 验收标准

1. 临时 `CODEX_HOME` 中有基础配置（4 个模型）和 `wb2api.config.toml`（24 个
   模型）时，选单显示基础 provider 的 4 项与 `wb2api` 的 24 项；两组没有串用或
   复制目录。
2. 只加载不带 profile 的 app-server 时，选择 `wb2api` 模型仍会携带其模型层创建
   thread；fake app-server 收到的 `config` 只有模型相关键，顶层 provider 是
   `wb2api`。启动新 thread、恢复已有 thread、app-server 重启后重试三种路径一致。
3. 同 provider ID 的两份 profile 不合并；从一份切到另一份即使 provider 名相同也
   先恢复，并显示来源名。取消确认时没有 resume、thread/start 或 turn/start。
4. 目录不存在、JSON 无效、provider 定义缺失时，只有对应来源禁用并说明原因；
   基础来源和其它有效 profile 照常可选。禁止用基础目录填充坏 profile。
5. Web/Desktop 的 HTTP/本地状态中没有 provider 凭据、完整模型层或目录路径；错误
   和日志也不泄漏这些内容。前端伪造未知来源 ID 时后端拒绝，不读任意文件。
6. 不修改 `$CODEX_HOME/config.toml`、任何 `<name>.config.toml` 或目录 JSON；不
   启动第二套 app-server；不激活 profile 中的 hooks、MCP、插件或沙箱设置。
7. 现有跨 provider 选择、旧线程 provider 未知、同名模型歧义、确认取消、恢复失败、
   不跨 provider 去重等行为继续通过；新增断言必须覆盖「同一全局 app-server 只有
   基础目录，但菜单与 thread 仍能切到 profile 自己的目录」。
8. Web 与 Desktop 都先用一级菜单选 `(来源, provider)`，再在二级菜单选模型；一级
   不直接平铺任何一组的模型。Desktop 使用原生子菜单，鼠标点击与键盘 Right/Left
   都能进入和退出子菜单；Web 与 Desktop 选择后都仍提交完整的
   `(来源, provider, 模型)`。

## 6. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `internal/kernel/modelconfig.go`（新） | 发现并快照基础/profile 模型配置、解析 TOML 与模型目录、生成来源和模型对；只在后端保留模型层 |
| `internal/kernel/modelconfig_test.go`（新） | 两份配置不同目录、profile 覆盖、同 provider 多来源、坏目录/缺定义、路径限制、敏感字段不泄漏、快照失效 |
| `internal/kernel/models.go` | 用来源快照组装选单；只在兼容路径使用 app-server 全局目录，不再把全局目录复制给所有 provider |
| `internal/kernel/models_test.go` | 更新旧 provider/list 断言，覆盖基础目录与 profile 目录不混用 |
| `internal/kernel/modelselection.go`、`conversation.go` | 保存来源引用；创建、恢复与重启重试带模型层并核对 provider；模型层不进入 cdx 自造信封 |
| `internal/kernel/*_test.go` | 断言 thread/start、thread/resume、重启重试用同一来源模型层，失败不发送 |
| `api/wire.go`、`internal/web/server.go` | 模型对增加不透明来源 ID 与可用/禁用信息；请求按 ID 选来源；不返回配置内容 |
| `internal/web/server_test.go`、`contract_test.go` | 两份真实形状的文件产生两组目录、凭据不进入 HTTP、未知来源拒绝、恢复与重试保留来源 |
| `public/app.js`、`public/model-provider.test.mjs` | 选择/持久化来源引用；同名 provider 用 profile 消歧；旧值歧义回退；确认与恢复携带来源语义 |
| `desktop/app/state.go`、`composer.go`、`conversation.go` 及测试 | Desktop 状态保存来源；创建、恢复、重试走同一内核协议；同 provider 跨来源也恢复并确认 |
| `desktop/ui/model.go`、`composer.go` 及测试 | 一级只列按来源消歧的 provider 分组，二级只列该组模型名；禁用模型显示原因；不提供拍平回退 |
| `e2e/fake-codex/fake_codex.py`、`e2e/web/tests/model-provider.spec.mjs` | 模拟 app-server 全局只有基础目录；验证 profile 目录显示、thread 模型层、同名 provider 消歧与恢复 |

本 spec 不实现 profile 的完整激活语义、配置热更新、provider 登录/凭据填写、网络
连通性检测或按 provider 分账；也不改变已有模型目录 JSON 的格式。
