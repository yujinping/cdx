# 模型选单：按 provider 选择模型

> 状态：**已批准** · 2027-01-01
>
> 一句话：输入框的模型菜单先选 provider，再从二级菜单选它的模型；组件不适合子菜单时，
> 可以拍平成一个带 provider 标识的列表。最终仍以「provider + 模型」这组值创建或恢复
> 会话，而不是只改模型名、继续使用配置里的默认 provider。

## 1. 用户需求

用户配置了多个 Codex provider，各自有不同的模型目录（例如一个 Bailian 目录和一个本地
wb2api 目录）。现在的模型选单只展示一次 `model/list` 的结果，选项只有模型名；选中不同
目录里的模型时，cdx 仍用 `config.toml` 中的 `model_provider`，所以看起来换了模型，实际
没有换到产生该模型的 provider。

期望是在输入框的模型菜单里先看到 provider，再看到这个 provider 的模型；也可以拍平成一个
带 provider 标识的列表。最终选定的都是「某 provider 的某模型」，下一轮消息使用这组
设置；新会话和已有会话都要能工作，已有会话恢复后也要显示它真正使用的模型与 provider。

## 2. 约束与方案

当前 Codex 协议提供了一个不完整的基础：

- `modelProvider/list` 能列出 provider，并给出默认 provider。
- `model/list` 接受可选的 `modelProvider`，但模型条目本身没有 provider 字段；在用于
  验证的 Codex 0.180 中，带或不带该参数都返回同一份全局目录。
- `thread/start`、`thread/resume` 接受 `modelProvider`，但 `turn/start` 不接受。因此
  provider 必须在进入一轮对话之前，随线程创建或恢复确定。
- `model_catalog_json` 是全局启动配置。Codex 没有提供可由 cdx 查询的「provider 到目录
  文件」映射，用户机器上的 `models_catalog*.json` 也不是稳定的协议接口。

考虑过三种呈现方式：

1. **两级菜单：先 provider，后模型（采用）**。cdx 向 Codex 查询 provider，再把每次
   `model/list(modelProvider)` 的响应放进该 provider 的二级菜单。一级菜单只有 provider，
   二级菜单只列这个 provider 返回的模型；叶子选项确定 `(provider, model)`。它直接表达
   模型属于谁，也不会把不同 provider 的目录摊在同一层。
2. **拍平的一级菜单**。每个选项写成「provider · 模型」，作用和两级菜单相同，适合现有
   控件不能做子菜单的情况。它是允许的降级呈现，但 provider 仍必须显示，不能退回只剩
   模型名。
3. **cdx 读取 `models_catalog*.json`，或根据模型名、价格、端点推断归属**。文件名和目录
   内容都没有协议保证，猜测会让一次发送悄悄落到错误的服务。cdx 不拥有这些文件，也不
   应该在用户改目录后维护第二份映射。

优先采用方案 1，控件不支持子菜单时用方案 2。Codex 若不能提供 provider 维度，cdx 就保留
当前 provider 的旧行为，不假装已经支持跨 provider。

## 3. 决策（Ruling）

- **Ruling 1：选项的身份是 provider 与模型的有序一对。** 不从模型名反查 provider。
  选项相等要求 provider ID 和模型 ID 都相等；同一个模型由两个 provider 列出时保留为
  两个选项。cdx 只对同一 provider 内重复出现的相同模型去重，不跨 provider 去重。
- **Ruling 2：目录由 Codex 声明，cdx 只负责带上来源。**
  1. cdx 调 `modelProvider/list` 取得 provider ID 和显示名。
  2. 对每个 provider 调 `model/list`，参数为该 provider 的 ID；响应中的非隐藏模型全部
     归到这个 provider。保留 Codex 给的显示名、说明、推理强度和默认值。
  3. 如果 Codex 忽略了 `modelProvider`，各 provider 收到相同目录，cdx 仍按响应展示；
     它不比较目录、不按模型名猜测，也不读取目录文件。某个组合实际不受该服务支持时，
     由该轮调用返回错误，界面不得静默改用别的 provider。
  4. 不按 API key 是否存在、登录状态或 provider 是否内置来过滤选项。本地网关可以没有
     密钥，带密钥也不代表目录可用；认证问题交给 Codex 的真实调用。
- **Ruling 3：缺能力时降级，不让首屏失败。**
  - `modelProvider/list` 不存在或失败时，沿用一次不带参数的 `model/list`，全部选项标记为
    `config/read.model_provider` 指定的当前 provider。
  - 多 provider 查询中某个 provider 失败时，只省略该 provider 返回的目录，其余照常显示；
    不把别的响应复制给它。全部失败时退回 Ruling 3 的现有 provider 路径。
  - 当前配置中的模型即使没有出现在目录里，也要补成一个 `(当前 provider, 当前模型)` 的
    可选项。它保证选单能如实显示正在生效的配置，不代表 cdx 证明该 provider 支持它。
  - 没有显式选择时，默认值始终优先取 `config/read` 的 `(model_provider, model)`；
    provider 的 `isDefault` 只在配置没有给出模型时参与兜底，避免每个 provider 各有一个
    「默认」。
- **Ruling 4：两级选 provider 和模型，也可以等价地拍平。**
  - 两级菜单的一级由 `modelProvider/list` 给出，显示 provider 名；重名时同时显示 ID。
    展开或选中一个 provider 后，二级只列 Ruling 2 归到它的模型。一级只用于展开目录，
    单独点到 provider 还不提交设置；选中二级模型才确定完整的模型对。没有模型或加载失败
    的 provider 可以保留在一级，但必须禁用并说明原因，不能拿默认模型假装它可用。
  - 控件做不了子菜单时，可以把全部叶子模型拍成一个列表；每项必须同时显示 provider 与
    模型。它仍是同一份模型对，不是另一个数据源。相同模型由多个 provider 返回时仍是多项。
  - 当前 provider 与当前模型分别有选中标记。没有模型 ID 或名称时用可读回退值，仍然保留
    provider。搜索同时匹配 provider 与模型。选择只改变待提交的设置，不立即发 RPC，也不改
    `config.toml`。
  `/model` 也按模型对匹配。没有指定 provider 的查询命中多个 provider 时，不改当前选择，
  回复带 provider 的候选；只有唯一匹配才切换。
- **Ruling 5：线程创建与新线程。** 新会话第一次发送时，`thread/start` 同时带选中的
  `model` 与 `modelProvider`。之后同 provider 的模型或推理强度变化继续由 `turn/start`
  带模型和强度；cdx 绝不把 `modelProvider` 塞进 `turn/start`。
- **Ruling 6：已有会话切 provider 需要恢复线程，也必须先说清上下文去向。** 当前线程已有
  消息，而所选 provider 与线程的 provider 不同，提交下一条消息前要确认；确认文案写明
  「当前会话上下文将发送给 <provider>，不能只发送新消息」。取消时不调用
  `thread/resume`、不调用 `turn/start`、不自动新开会话。
  确认后在 `turn/start` 前调用 `thread/resume`，同时带线程 ID、选中的模型与 provider；
  只有恢复成功才继续发送。Codex 拒绝新 provider 时原样展示错误，不换个线程静默重试。
  同 provider 换模型不弹这个确认，沿用现有行为。
  旧线程没有返回 provider 时，当前配置只作为界面显示的基线，不是线程已确认的 provider。
  用户不动选择时沿用旧协议；用户明确选了任何模型对后，这个选择就是显式目标，即使它的
  provider 恰好等于配置值，也要恢复线程，不再用「线程 provider 未知」跳过切换。因为旧
  provider 无法核实，线程已有消息时同样先确认上下文将发往这个明确目标。
- **Ruling 7：加载线程与提交显式选择使用不同的确认规则。** 单纯加载历史时，Codex 返回的
  线程级 `model`、`modelProvider` 是实际状态，优先于浏览器或窗口上次的选择。线程缺少
  provider 时只能在界面标为当前配置的基线，不能写成线程已确认使用它，也不能从模型名猜。

  提交明确选择的 provider 时，`thread/resume` 的响应必须明确返回同一个 provider；响应
  缺少 provider 或返回另一个 provider，都视为没有完成切换，本轮不得调用
  `turn/start`。此时以错误告知用户，并保留已经确认的线程状态，不用错误响应覆盖用户选择。
  provider 已确认时，模型仍由随后 `turn/start` 的 `model` 参数落实，因此 resume 响应里的
  旧模型不能把用户选择改回去。app-server 重启后的自动重试也遵守这条核对规则。
- **Ruling 8：cdx 的重试元数据不进入 Codex 参数。** Web RPC 请求和桌面后端调用都增加
  cdx 自己的可选 `modelSelection` 字段，与发给 app-server 的 `params` 分开。它只供 cdx
  在 `thread not found` 后决定恢复线程时使用，cdx 发出前会移除该元数据，绝不把它放进
  Codex 的 `turn/start`。普通 turn 不会因为带了这个字段就切换 provider；正常切换仍须由
  Ruling 6 的显式恢复完成。没有该字段的普通 RPC 保留「只用线程 ID 恢复」的旧兼容路径。
- **Ruling 9：持久化保存这一对，不保存容易撞车的模型字符串。**
  Web 端保存 `{provider, model}`，并迁移旧的 `model` 值：只有它在当前配置的 provider
  下唯一存在时才接收，不能把旧值分配给任意 provider。失效保存值按 Ruling 3 的默认规则
  回退。桌面端沿用目前的进程内状态，不新增磁盘偏好，但状态中必须分别保留 provider 与
  模型。选择、`/model`、恢复线程和新会话都只接受完整的模型对。
- **Ruling 10：公共逻辑在内核，两个前端共用语义。** provider 目录的查询、合并、降级和
  默认项选择放在 `internal/kernel`，以可注入的 app-server 调用测试；`internal/web` 只把
  结果适配进 bootstrap。桌面端消费同一份 API，不在 Viva 代码里重新实现 provider 推断
  或目录读取。

## 4. 行为

### 选单与恢复

- 启动时，输入框的模型菜单先列 provider，再在其中列该 provider 的模型；不能做二级菜单
  时改列带 provider 标识的扁平叶子项。当前配置的兜底项也按 provider 归档。相同模型 ID
  在不同 provider 下不会被折叠。
- 选中选项后，发送框只显示这组选择。刷新 Web 页面或重启桌面窗口后，仍存在的选择可以
  恢复；不存在时回到配置默认值，不恢复一个模型相同、provider 已消失的组合。
- 从历史中选择会话时，选单切到该会话返回的模型与 provider。没有 provider 信息的旧会话
  不跳到某个猜出的 provider。
- 线程返回的模型对即使不在当前目录，或该 provider 的目录查询失败，也要作为「来自该
  会话」的临时可选项加入选单；相同模型对已在目录中时不重复加入。

### 发送与切换

- 新会话：`thread/start` 带模型和 provider，随后 `turn/start` 只带该协议已有的模型及
  推理设置。
- 已有会话、同 provider：直接进入下一轮，不为了模型变化额外恢复线程。
- 已有会话、换 provider、已有对话内容：先确认；确认后恢复线程再发送，取消则两个调用都
  不发生。恢复失败时本轮不发送，不新建会话。
- 线程因 app-server 重启丢失时，按本轮选中的模型对恢复后再重试；恢复后核对其返回的
  provider，不能用只有线程 ID 的恢复结果覆盖用户刚选的值。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `api/wire.go` | `Model` 增加 provider ID 与显示名；保留现有 bootstrap 字段，默认对仍由 `provider` 与 `defaultModel` 表达 |
| `internal/kernel/models.go`（新） | provider 查询、逐 provider 模型目录、同 provider 去重、部分失败与旧协议降级、配置兜底项；依赖 app-server 调用接口，不依赖 HTTP 或前端 |
| `internal/kernel/models_test.go`（新） | 多 provider、同模跨 provider、忽略 provider 参数、单个与全部失败、旧方法不存在、隐藏模型、默认项与合成兜底项 |
| `internal/kernel/conversation.go` | 接收独立的模型对元数据；重启后的 turn 重试用它恢复并核对 provider，没有选择时保持旧行为 |
| `internal/kernel/conversation_test.go` | `thread not found` 后先带模型对恢复再重试；恢复失败、provider 缺失或与请求不同时不重试 turn |
| `internal/web/server.go` | bootstrap 改用内核的目录结果；解析并转交 RPC 顶层的 `modelSelection`，不把它放进 app-server 参数 |
| `internal/web/server_test.go` | 覆盖新的 bootstrap 形状、按 provider 列表、部分失败仍返回 200、配置兜底及重试元数据不泄漏到 Codex |
| `desktop/cdxclient/*.go`、`desktop/app/backend.go` | 后端调用能传递独立的模型对元数据；daemon 路径与 Web 走同一信封，直连路径同样不把它塞进 `turn/start` |
| `public/app.js` | 用模型对作为选择和持久化单位；provider→模型的二级菜单及受支持的扁平回退、`/model` 歧义、旧值迁移、线程恢复、provider 切换确认、创建/恢复/重试调用 |
| `public/model-provider.test.mjs`（新） | provider 一级不会提交半组选择、二级只含该 provider 模型、扁平回退带 provider 标识；模型对相等与去重、歧义命令、保存值迁移、确认前无 RPC、恢复响应覆盖选单、重试保留 provider |
| `desktop/app/state.go` | 状态分别保存模型与 provider；`ModelOption`、选择和默认值均按模型对判断 |
| `desktop/app/conversation.go` | 读取并保留线程返回的 `modelProvider` |
| `desktop/app/composer.go` | 创建线程带 provider，已有线程换 provider 时先确认并恢复，重启重试保留模型对 |
| `desktop/app/*_test.go`、`desktop/app/apptest/apptest.go` | fake RPC 记录 provider；覆盖创建、恢复、确认取消、恢复失败与重启重试 |
| `desktop/ui/model.go`、`desktop/ui/composer.go` 及对应测试 | 优先提供 provider→模型二级菜单及扁平回退；确认文案明确当前上下文会发送给目标 provider，选择仍只改待发送状态 |
| `e2e/fake-codex/fake_codex.py`、`e2e/web/tests/model-provider.spec.mjs`（新） | 提供两个有同名模型的 provider；验证选单、持久化、恢复旧会话与换 provider 前确认 |

## 6. 验收标准

1. fake 协议返回 A、B 两个 provider：A 有 `shared`、`only-a`，B 有 `shared`、`only-b`。
   bootstrap 返回三个可区分的模型对，`shared` 不跨 provider 合并。采用两级菜单时，一级
   只有 A、B，A 的二级只有 `shared`、`only-a`，B 的二级只有 `shared`、`only-b`；采用
   扁平回退时，每项都带所属 provider，同样能区分两个 `shared`。仅点 provider 不会提交
   半组选择。
2. 选择 B 的模型后新开会话：`thread/start` 同时带该模型与 B；紧接着的 `turn/start`
   带模型，但不含 `modelProvider`。同一会话改 B 的另一个模型不触发额外 `thread/resume`。
3. A 的已有会话有历史消息，改选 B 后点击发送：先出现包含 B 名称与「上下文将发送给 B」
   的确认；取消时没有恢复或发送 RPC，自动开始新会话。确认时先以线程 ID、模型和 B 恢复，
   成功后才发 turn；恢复失败时没有 turn，也没有另一个线程被创建。
4. 打开一个属于 A 的旧会话，选单显示 A 及其模型；随后改选 B 再刷新并重新打开这个会话，
   选单回到该会话实际保存的 A，而不是全局保存的 B。旧版只保存的模型名不会被赋给 B。
5. 两个 `model/list(modelProvider)` 都返回完整全局目录时，两个 provider 下仍各有对应
   选项；选择哪个就发送哪个 provider，失败时直接报错，不自动换 provider。
6. `modelProvider/list` 不可用，或其中一个 provider 的查询失败时，bootstrap 仍成功；
   可用目录照常出现，失败 provider 不被标成拥有其它 provider 返回的模型。当前配置模型
   即使不在目录中也始终可选，并标为配置的 provider。
7. 只有 A、B 都有的模型名出现在 `/model shared` 的结果中时，命令不改当前选择并列出两个
   provider；带 provider 的查询或选单选择可以唯一切到目标项。
8. app-server 重启后第一次 turn 返回 `thread not found`：cdx 用明确的模型与 provider
   恢复后重试成功；恢复失败，或恢复响应缺少 provider/返回 A 而请求是 B 时，都不再调用
   turn。抓取 app-server 收到的请求，确认 `modelProvider` 没有出现在 `turn/start` 中，
   cdx 的 `modelSelection` 也没有泄漏过去。
9. 一个没有 provider 字段的旧线程显示当前配置的基线；不操作时不主动带 provider。明确
   选 B 后会按已有内容确认，并以 B 恢复；恢复仍不返回 provider 时不发送，也不把它标成
   B 已生效。
10. 线程返回的模型对已从当前目录消失，或它所属 provider 的查询失败时，选单仍显示这组
    「来自该会话」的模型与 provider；再次打开目录项不会产生重复行。
11. 根模块 `go vet ./...`、`go test ./...`、`node --test public/*.test.mjs` 通过，Web
   E2E 用 `bash e2e/run-web.sh` 通过；桌面相关改动用
   `cd desktop && go vet ./... && go test ./... && go tool viva vet` 验证。

## 7. 不做的事

- 不修改 `~/.codex/config.toml`、`model_catalog_json` 或用户的 `models_catalog*.json`，
  不写全局默认 provider，也不新增一份 provider→目录映射配置。
- 不解析目录文件、不探测 provider 的 `/models`、不按模型名或价格猜归属，不自动把同一模型
  加进多个 provider。
- 不增加 provider 登录、密钥填写或网络连通性设置；目录是否可信由 Codex 负责，调用报错由
  Codex 返回。
- 不在 `turn/start` 中超协议地夹带 `modelProvider`，不要求 Codex 修改模型目录格式。
- 不把用量、价格和余额改成按 provider 分账；现有按模型估算的展示保持原样。
- 不处理本地网关的代理绕过（如 `NO_PROXY`）。它影响某些 provider 能否连通，但不是模型
  选单识别或传递 provider 的一部分。
