# 模型网关：按实例筛选模型（白名单）

> 状态：已批准 · 2027-01-01
>
> 一句话：cdx 管理实例的模型目录只显示用户在模型网关配置文件 `model-gateway-config.toml` 里点名的模型；
> 没点名的模型既不进菜单，也不能绕过菜单被请求。

本 spec 补充 `2027-01-01-cdx-model-gateway.md`：该 spec 定义了「实例目录合并为
模型菜单」与「逐模型能力声明」，但没有定义「只想要其中一部分模型」时怎么办。

## 1. 现场与根因

WorkBuddy 实例接入后，模型菜单直接列出上游目录的全部 44 个模型：其中有
`auto` / `balanced-model` / `deep-model` / `default` / `fast-model` 这类别名，
有 `hunyuan-image-alpha`、`kling-video-v3`、`minimax-video-h3` 这类非对话模型，
有 `glm-5.3-flash` / `glm-5.3-flash-paid` 这种同名重复，还有 free / paid 变体。
用户只关心其中少数几个，但 cdx 目前没有任何筛选手段：

- `[[instances.models]]` 只做能力声明（视觉、工具），不筛选模型；
- 菜单按目录全量列出，模型目录同步给 Codex 的也是全量。

## 2. 目标行为

### 2.0 配置文件位置

模型网关配置是用户手工编辑的配置，放在 cdx 配置目录
（`~/.config/cdx/model-gateway-config.toml`，解析规则见
`2027-01-01-cdx-config-dir.md`）；凭据仍放状态目录，配置里只有账号引用。

1. 模型网关配置（`$(config dir)/cdx/model-gateway-config.toml`，见 §2.0）的每个实例可以写一个模型白名单：

   ```toml
   [[instances]]
   id = "workbuddy"
   adapter = "workbuddy"
   display_name = "WorkBuddy"
   realm = "cn"
   model_ids = ["glm-5.3-flash", "deepseek-v4.1-flash"]
   ```

2. 写了 `model_ids` 且非空时：
   - 该实例的模型目录只包含白名单里的模型，顺序按白名单书写顺序（常用放最前）；
   - 模型菜单、同步给 Codex 的模型目录、`/api/bootstrap` 都只出现这些模型；
   - 菜单里不再出现 `auto`、图片/视频模型或未点名的变体；
   - 直接请求未列入白名单的模型，在网关入口按「模型不在目录中」拒绝，不调用上游。
3. 没写 `model_ids` 或写空数组：保持现状，列出该实例目录里的全部模型。
4. 白名单里写了目录中不存在的 ID：忽略该 ID，不报错、不禁用实例；其余合法 ID
   照常显示。
5. 白名单只决定「哪些模型存在」，不改变能力判定：白名单模型的视觉/工具能力仍
   按目录证据和 `[[instances.models]]` 声明决定；`[[instances.models]]` 仍然不筛模型。
6. 与 adapter 无关：WorkBuddy、Qoder 实例都适用；登录、刷新、目录变化后白名单
   继续生效。
7. 修改 `model-gateway-config.toml` 仍需重启 cdx 生效（与现有配置读取时机一致）。

## 3. 规则

### Ruling 1：在内核筛，不在界面筛

筛选由 cdx 内核在实例适配层完成（包装 adapter 的模型目录与请求校验），
`internal/web`、`public`、`desktop` 不做任何过滤。菜单、Codex 模型目录和网关路由
看到的是同一份筛选结果，不存在「菜单隐藏但请求还能打到」的旁路。

### Ruling 2：不按名字或类型猜

不自动排除 `auto`、图片/视频模型、paid/free 变体或同名模型；要显示哪些模型只由
白名单决定。

### Ruling 3：白名单文本按原样匹配模型 ID

按上游模型 ID 精确匹配（区分大小写），不做模糊或前缀匹配；忽略不存在的 ID 而不是
让整个实例不可用。

### Ruling 4：缺少 ID 不是错误

目录是随时间变的：今天存在的模型明天可能下线。白名单里已不存在的 ID 静默忽略，
不弹错误、不写失败状态；所有 ID 都不存在时该实例照常可用但目录为空（菜单显示
「模型目录暂不可用」的既有状态）。

### Ruling 5：请求被拒在网关入口

请求未列入白名单的模型时，在调用上游前返回模型不存在/不可用的稳定错误，不消耗
上游配额，不转给同名模型或其它 provider。

## 4. 接口

- `model-gateway-config.toml` 实例级字段 `model_ids`（`[]string`，可选）。
- `internal/modelgw/configured`：解析 `model_ids`，给实例适配器套上目录/请求白名单
  （路径解析见 `2027-01-01-cdx-config-dir.md`）。
- 内核目录、`managedModelLayer`、`/api/bootstrap`、Codex 模型目录沿用现有实现，
  只看到筛选后的目录。
- 不新增 Web/Desktop 接口或界面控件。

## 5. 验收标准

1. 给 WorkBuddy 实例写 `model_ids = ["glm-5.3-flash", "deepseek-v4.1-flash"]` 并重启
   后，模型菜单只出现这两个模型（顺序同配置），其余 42 个不出现。
2. 不带 `model_ids` 或 `model_ids = []` 的实例仍列出全部模型（现状不变）。
3. 白名单里有不存在的 ID 时，实例仍可用、其它模型照常显示；所有 ID 都不存在时目录
   为空并显示既有不可用原因，不报配置错误。
4. 请求白名单外的模型在网关入口被拒绝，模拟上游收不到任何请求。
5. 白名单模型的能力判定、登录/刷新、目录刷新、Codex thread 用的模型目录与菜单一致。
6. Qoder 实例同样支持；`[[instances.models]]` 能力声明与白名单互不影响。

## 6. 文件级改动

| 文件或包 | 改动 |
| --- | --- |
| `internal/modelgw/configured` | 解析 `model_ids`；给实例适配器套目录/请求白名单（配置路径见 config-dir spec） |
| `internal/modelgw` | 可复用的白名单包装（目录过滤 + 请求拒绝），与 adapter 无关 |
| `internal/modelgw/*_test.go`、`configured/*_test.go` | 顺序、缺失 ID、空/省略、拒绝请求不触达上游等测试 |
| `docs/usage.md` | 说明 `model_ids` 写法与语义 |
