# cdx 配置目录：用户可编辑配置迁到 `~/.config/cdx`

> 状态：已批准 · 2027-01-01
>
> 一句话：cdx 手工编辑的配置文件统一放 `~/.config/cdx/`（或 `$CDX_CONFIG_DIR`），
> 运行态与秘密继续放 `$CDX_STATE_DIR`（`~/.codex-web`）；升级时自动迁移旧位置的文件。

> 后续修订（已批准，2027-01-01）：默认状态目录已改为 `<配置目录>/states`，旧
> `~/.codex-web` 的迁移与活跃旧守护进程处理见
> `2027-01-01-cdx-state-dir-under-config.md`。本文中把默认状态目录写成
> `~/.codex-web` 的位置由该 spec 覆盖；配置/状态仍分开管理。

本 spec 修正 `2027-01-01-cdx-model-gateway.md` 落地时把实例配置放进
`$CDX_STATE_DIR/modelgw.toml` 的决定，并把 `settings.json` 等同样由用户编辑的
文件一起迁出状态目录。

## 1. 现场

cdx 目前只有一个目录 `$CDX_STATE_DIR`（默认 `~/.codex-web`），里面混着两类东西：

- 用户可编辑的配置：`settings.json`（开关）、`openers.json`（文件打开方式）、
  `workspaces.json`（工作区列表）、`pricing.json`（可选价格覆盖）、
  `modelgw.toml`（模型网关实例与白名单）。
- 纯运行态/秘密：`cdx.pid`、`cdx.port`、`cdx.log`、`cdx.lock`、`token`、
  `session-id`、`dsh-token.log`、`cdx.exe`、`audit.jsonl`、`uploads/`、
  `backups/`、`modelgw/catalog-*.json`（网关生成的 Codex 模型目录缓存）。

混在一起的后果：状态目录被清（换机、重装、脚本 `rm -rf`）会连手写配置一起丢；
`settings.json` 这类本应属于 XDG 配置目录的东西和 token 混在一个目录里。

## 2. 目标行为

### 2.1 两个目录

- 配置目录：`$CDX_CONFIG_DIR`，否则 `$XDG_CONFIG_HOME/cdx`，否则 `~/.config/cdx`。
- 状态目录：沿用现状（`$CDX_STATE_DIR` → `$CODEX_WEB_STATE_DIR` → `~/.codex-web`）。

### 2.2 文件归属

配置目录（可编辑，升级不丢）：

| 文件 | 说明 |
| --- | --- |
| `settings.json` | 常规开关（gitignore 过滤等） |
| `openers.json` | 文件类型的默认打开方式 |
| `workspaces.json` | 已保存的工作区列表 |
| `pricing.json` | 可选，价格覆盖（缺省用内置表） |
| `model-gateway-config.toml` | 模型网关实例、`model_ids` 白名单（原 `modelgw.toml` 改名） |

状态目录（保留不动）：`token`、`session-id`、`dsh-token.log`、`cdx.pid`、
`cdx.port`、`cdx.log`、`cdx.lock`、`cdx.exe`、`audit.jsonl`、`uploads/`、
`backups/`、`modelgw/catalog-*.json`、`modelgw/credentials/`（凭据，见登录 spec）。

### 2.3 迁移与兼容

- cdx 启动时（含 `cdx run/start`、`cdx restart` 启动的守护进程，以及测试）对每个
  配置文件检查：新位置不存在、旧位置（`$CDX_STATE_DIR` 下的同名文件、
  `modelgw.toml`）存在 → 迁到新位置（同文件系统 rename，否则复制后删除），
  权限保持仅当前用户可读写（0600）。
- 新位置已存在：以新位置为准，旧文件不动（留给用户自己清理），不覆盖用户的新配置。
- 迁移是一次性、幂等的：迁移失败（权限、只读挂载）不阻止 cdx 启动，旧文件仍生效
  还是报错按「最保守」处理——迁移失败就用旧路径读，并在日志里提示一次（不写内容）。
- 迁移后的旧文件删除；目录不存在时按需创建。
- 不保留「新路径没有就读旧路径」的长期分支：迁移完成后只有新路径。

### 2.4 其它约束

- 配置文件保持 0600、配置目录 0700（与现有状态目录权限一致）。
- 环境变量 `CDX_CONFIG_DIR` 可显式指定，用于测试与多环境；`CDX_STATE_DIR` 的
  既有优先级与回退（`CODEX_WEB_STATE_DIR`）不变。
- 桌面端启动守护进程时把配置目录环境变量一并传递（如已设置）；不设置时守护进程
  自己按上面规则解析。
- 客户端（Web/Desktop）只通过 `/api/*` 读写配置，不直接读配置文件；现有 API 语义
  不变，只是后端读写位置变了。
- docs、README、`cdx-gateway` README 中的路径文案同步更新。

## 3. 规则

### Ruling 1：配置与状态分家，配置归用户、状态归 cdx

配置目录里的文件是用户资产，cdx 只做最小写入（保存开关、记住打开方式等）；
状态目录里是 cdx 自己生成、可随时清空重建的东西（清空最多丢登录态与缓存）。

### Ruling 2：文件不改名（除了 `modelgw.toml`）

`settings.json`、`openers.json`、`workspaces.json`、`pricing.json` 保持原名搬到
配置目录；模型网关配置按用户定的名字改为 `model-gateway-config.toml`。

### Ruling 3：迁移是启动时的显式步骤，不是路径回退

不在每次读取时都去猜两个位置：启动时迁一次，之后只读新位置。便于排障，也不会
出现「两份文件各被读一半」的状态。

### Ruling 4：文档里写清楚两个目录各自放什么

`docs/usage.md` 增加「配置目录 vs 状态目录」小节，列出归属与迁移行为。

## 4. 接口

- 环境变量：`CDX_CONFIG_DIR`（新增）、`XDG_CONFIG_HOME`（回退）。
- 内核 `Store` 构造时接收 `ConfigDir` 与 `StateDir` 两个路径；`settingsFile()`、
  `workspaceFile()`、`OpenPreferencesFile()`、`LoadCostPricing()` 指向配置目录；
  `audit.jsonl`、`uploads/`、`backups/`、`modelgw/` 仍在状态目录。
- `cmd/cdx` 解析两个目录，启动前执行一次迁移；`configured.Install` 读配置目录里的
  `model-gateway-config.toml`。
- 不新增 Web/Desktop API。

## 5. 验收标准

1. 全新安装（两个目录都不存在）：cdx 启动后配置写在 `~/.config/cdx/`，状态写在
   `~/.codex-web/`；`settings.json`、`openers.json`、`workspaces.json`、
   `pricing.json`、`model-gateway-config.toml` 都在配置目录。
2. 老安装（配置文件在状态目录）：启动一次后文件迁到配置目录、旧文件移除、
   权限 0600，功能（设置、工作区、打开方式、价格、模型网关）与迁移前一致。
3. 两处都有同名文件：以配置目录为准，旧文件不被覆盖或删除。
4. 迁移失败（只读目录）时 cdx 仍能启动，并能读旧位置的文件（不丢现有配置），
   日志给出一次不含内容与路径以外敏感信息的提示。
5. `CDX_CONFIG_DIR`、`XDG_CONFIG_HOME`、`HOME` 的优先级符合 2.1；
   `CDX_STATE_DIR` 与 `CODEX_WEB_STATE_DIR` 的既有行为不变。
6. 状态类文件仍在状态目录；清空状态目录不影响配置目录里的内容。
7. Web/Desktop 的开关、工作区、打开方式、价格、模型菜单行为不变；
   文档与 README 中的路径更新一致。

## 6. 文件级改动

| 文件或包 | 改动 |
| --- | --- |
| `internal/kernel/store.go`、`openprefs.go`、`cost.go` 及测试 | `Store` 接收配置目录；配置类文件读写改到配置目录 |
| `internal/kernel`（迁移） | 启动时一次性迁移函数：旧状态目录 → 配置目录，幂等、失败降级读旧路径 |
| `cmd/cdx/main.go` 及测试 | 解析 `CDX_CONFIG_DIR`/`XDG_CONFIG_HOME`/`~/.config/cdx`；启动时迁移；模型网关配置读 `model-gateway-config.toml` |
| `internal/modelgw/configured` | 配置文件名与路径改到配置目录 |
| `desktop/platform/daemon.go` 及测试 | 启动守护进程时传递配置目录环境变量（不改变默认解析） |
| `e2e`、`desktop/e2e` | 测试环境显式设置 `CDX_CONFIG_DIR`（或隔离的 HOME），清理旧目录依赖 |
| `docs/usage.md`、`README.md`、`cmd/cdx-gateway/README.md`、`docs/security.md`、`docs/wsl.md` | 目录归属与迁移说明 |
