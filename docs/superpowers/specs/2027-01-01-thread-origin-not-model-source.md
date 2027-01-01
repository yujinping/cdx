# 会话来源不是模型配置来源

> 状态：待批准 · 2027-01-01
>
> 一句话：Codex 线程里的 `source = "vscode"` 表示会话从 VS Code 发起，不表示模型来自
> 名为 `vscode` 的配置；模型菜单不得据此多出一组 provider。

## 1. 现场与问题

Codex 的线程列表和线程详情里有两个用途完全不同的字段：

- `source`：会话来自哪里，例如 `vscode`、`app` 或 CLI。同一个会话的
  `modelProvider` 仍是真实模型 provider，本机例子是 `aliyun-bailian`。
- 模型配置来源：`$CODEX_HOME/config.toml` 这个基础来源 `base`，或某份
  `<name>.config.toml` profile 的名字。它决定同一 `(provider, model)` 使用哪一组
  URL、凭据和配置层。

桌面端打开线程时，`desktop/app/conversation.go` 把线程响应顶层和嵌套线程对象里的通用
`source` 都写进了 `ModelSource`。`resolveThreadSource` 随后把这个非空值当成可信的模型
配置来源，`applyThreadModel` 又把它装进“来自该会话”的 `sessionModel`。模型菜单按
`(source, provider)` 分组，于是从 VS Code 发起的会话会把同一个 `aliyun-bailian` 再显示
成一组带 `vscode` 标签的选项，看起来像多了一个 provider。

VS Code 在这里只是会话来源。保留它本来没有错，错的是把它用于选择模型配置来源。

## 2. 目标行为

### 2.1 两类来源不混用

- 线程的通用 `source`、`threadSource` 等“从哪个客户端发起”的字段只表示会话来源。
  桌面端可以保留或忽略它，但不得写入 `Conversation.ModelSource`、模型选择的
  `Source`、模型菜单分组键或 provider 显示标签。
- 模型配置来源只能来自明确给出该语义的数据：用户在当前操作中确认的
  `(source, provider, model)` 选择，或模型目录中 `(provider, model)` 唯一命中的来源。
- 没有显式选择、目录中命中多个来源或完全没有命中时，模型配置来源保持空值，不拿线程
  来源、provider 名称或当前默认 profile 补值。

### 2.2 打开会话时按模型目录归位

- 线程报告 `modelProvider + model`，且该组合在当前 bootstrap 模型目录里恰好属于一个来源：
  当前模型选择补上这个来源，并匹配目录里的既有选项。菜单仍只有该 provider 原来的那一组。
- 同一组合属于多个来源：沿用现有“来源未确认”状态，不能根据 VS Code、CLI、桌面等会话
  来源猜一个，也不能仅凭线程记录自动选 profile。
- 模型不在目录中：保留当前模型作为“来自该会话”的兜底项，以便显示会话正在用什么；其
  模型配置来源仍为空。它不能被线程的通用 `source` 命名，也不能凭此生成一个可切换的
  provider 组。
- 线程没有模型或 provider：沿用现有降级，不制造模型来源或 provider。

### 2.3 不影响真实行为

- 从 VS Code 创建的旧会话仍可正常打开、显示和继续发送；真实 `modelProvider`、模型和
  会话历史不变。
- 桌面端确认 profile 后仍把用户明确选中的来源传给 thread resume / turn start，用于
  app-server 重启后的恢复。
- 基础配置与 `<name>.config.toml` profile 的发现、冲突规则、模型目录校验和 provider
  路由规则都不变。
- Codex 自己记录的会话来源不删除、不改写；线程列表仍可按原样显示 VS Code 会话。

## 3. 接口与数据规则

OpenAI/Codex 线程对象中的 `source` 保持其既有语义。当前线程文档没有“模型配置来源”字段，
因此打开线程时不需要新增或猜测协议字段，只做现有模型目录的唯一匹配。

cdx 自己发送的 `modelSelection` 仍是可信的显式选择：它在用户确认后随请求发送，其中的
`source` 是模型配置来源。接收线程详情时，不能把普通 Codex 响应里的 `source` 当成同一个
东西。

不修改 `/api/*` 响应形状、模型目录格式、线程存储或 Codex app-server 协议。前端/桌面端
仍用同一个 `(source, provider, model)` 三元组判断目录项、当前选择和恢复目标。

## 4. 规则

### Ruling 1：字段名相同不代表语义相同

线程 `source` 是会话发起端；模型选择的 `source` 是配置 profile。只有后者参与模型目录、
凭据和端点的选择。两者相同名字也不能直接赋值。

### Ruling 2：拿不准就保持未确认

模型目录无法唯一确定 profile 时，正确结果是空来源并要求用户显式确认，而不是从会话发起
端推导。这样不会向错误上游发送请求，也不会把客户端名称伪装成 provider。

### Ruling 3：保留当前模型，不把它升级成可路由来源

已消失或未收录的会话模型仍要显示“来自该会话”，但显示当前模型不等于知道它应走哪个来源。
兜底项可以展示，不能因此新增或改写 provider/profile 路由。

### Ruling 4：只修桌面端的解释，不改历史数据

旧会话中的 `source: vscode` 是正确的历史元数据，问题只在读取它的人。迁移或清理历史线程
既无必要，也会破坏 Codex 的其他客户端。

## 5. 验收标准

1. `thread/resume` 同时返回顶层 `source: "vscode"` 和
   `thread.source: "vscode"`，模型为 `aliyun-bailian / deepseek-v4.1-flash-1214`，且该组合
   在当前模型目录里唯一属于 `base`：当前选择来源为 `base`，模型菜单只有原有的一组，没有
   `vscode` 分组、后缀或 provider。
2. 顶层和嵌套线程来源分别为 `vscode`、`app`、`cli` 或未知值时，结果一致：这些值都不会
   出现在 `Conversation.ModelSource`、模型请求的 `modelSelection.source` 或 provider 标签里。
3. `(provider, model)` 在两个 profile 中同名出现时，打开会话仍把来源留空；用户显式确认后
   才能选择一个 profile 继续，不能自动选 `base` 或某个配置。
4. 会话模型已从目录消失时，仍显示一个“来自该会话”的当前选项，来源为空；不会因为线程
   来源是 `vscode` 就显示 VS Code provider，也不会把它变成可自动路由的新来源。
5. 无模型或 provider 的旧线程继续使用现有降级，不补造模型配置来源。
6. 从 VS Code 创建的会话在桌面端仍能打开并继续对话；实际发送的模型 provider/model 与
   修复前相同，历史记录和 `thread/list` 返回的 `source` 不被修改。
7. 用户从桌面端明确选择 profile 后，thread resume / turn start 仍携带正确的三元组；在
   app-server 重启恢复场景中不会因为本修复丢掉用户已确认的来源。

## 6. 文件级改动

| 文件或包 | 改动 |
| --- | --- |
| `desktop/app/conversation.go` | 不再把线程顶层或嵌套对象的通用 `source` 写入 `ModelSource`；打开会话时只按模型目录唯一匹配补来源，并保留空来源与兜底模型 |
| `desktop/app/conversation_test.go` | 增加 VS Code 等会话来源不进入模型选择的回归测试；保留唯一命中、多来源未确认、目录缺失模型和显式 profile 选择的覆盖 |
| `desktop/app/state.go` 及测试（仅当现分组仍会把空来源兜底项显示成假 provider 时） | 保证模型菜单不会用会话来源或未确认来源生成额外 provider 组；不改变已确认双 profile 的分组语义 |

不改变后端、Codex app-server、模型目录、配置发现、模型网关和公开 API；不需要迁移用户数据。
