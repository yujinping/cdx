# cdx 默认状态目录迁到配置目录下的 `states/`

> 状态：**已批准 · 已实现（已构建安装，待手动重启验收）** · 2027-01-01 · 分支 `refactor/kernel-viva`
>
> 一句话：默认状态目录从 `~/.codex-web` 改为 `<配置目录>/states`（通常
> `~/.config/cdx/states/`），运行态、模型网关缓存和 WorkBuddy 登录凭据随状态目录一起
> 落到 `.config/cdx/` 下；旧 `.codex-web` 在安全时自动迁移。

本 spec 覆盖 `2027-01-01-cdx-config-dir.md` 中「状态目录继续用 `~/.codex-web`、
`modelgw/credentials/` 留在状态目录」的决定，也覆盖 WorkBuddy 登录 spec 中对默认凭据
位置的描述。此前正是该决定让
`~/.codex-web/modelgw/credentials/workbuddy.json` 留在了旧目录。

## 1. 现场与证据

- 当前默认配置目录已经是 `CDX_CONFIG_DIR` → `$XDG_CONFIG_HOME/cdx` →
  `~/.config/cdx`，配置文件已迁到该目录。
- 当前默认状态目录仍由 `cmd/cdx`、`desktop/platform` 和 `cmd/cdx-gateway` 分别硬编码为
  `~/.codex-web`（或被 `CDX_STATE_DIR` / `CODEX_WEB_STATE_DIR` 覆盖）。运行态文件、
  `modelgw/catalog-*.json` 和 `modelgw/credentials/*.json` 都跟着它走。
- 本机实际存在 `~/.codex-web/modelgw/credentials/workbuddy.json`（0600），这是默认状态
  目录路径造成的，不是文件写错位置。
- `internal/modelgw/configured.ResolveCredentialPath` 对 WorkBuddy 的默认值是
  `<stateDir>/modelgw/credentials/<instance>.json`；`cdx modelgw` 和守护进程都用同一
  状态路径。状态目录改到 `<configDir>/states` 后，这份凭据自然变成
  `<configDir>/states/modelgw/credentials/<instance>.json`。

## 2. 目标路径

### 2.1 默认目录

- 配置目录：`$CDX_CONFIG_DIR`，否则 `$XDG_CONFIG_HOME/cdx`，否则 `~/.config/cdx`。
- 默认状态目录：未显式设置状态目录时，为 `<配置目录>/states`。
  - 本机默认结果：`~/.config/cdx/states/`。
  - 设置 `CDX_CONFIG_DIR=/x/cdx` 时默认结果：`/x/cdx/states/`。
  - 设置 `XDG_CONFIG_HOME=/x/config` 时默认结果：`/x/config/cdx/states/`。
- `CDX_STATE_DIR`、`CODEX_WEB_STATE_DIR` 仍是显式状态目录覆盖，优先级高于默认值；只设置
  配置目录时，状态目录跟随配置目录，不再落到 `~/.codex-web`。

### 2.2 目录内容和最终位置

默认安装下所有 cdx 数据都在 `~/.config/cdx/` 下：

| 位置 | 内容 |
| --- | --- |
| `~/.config/cdx/` | `settings.json`、`openers.json`、`workspaces.json`、`pricing.json`、`model-gateway-config.toml` 等用户可编辑配置 |
| `~/.config/cdx/states/` | `token`、`session-id`、`dsh-token.log`、`cdx.pid`、`cdx.port`、`cdx.log`、`cdx.lock`、`cdx.exe`、`audit.jsonl`、`uploads/`、`backups/` |
| `~/.config/cdx/states/modelgw/` | `catalog-*.json` 模型目录缓存 |
| `~/.config/cdx/states/modelgw/credentials/` | WorkBuddy 等文件型登录凭据，如 `workbuddy.json`（0600） |

配置文件和状态文件仍按原语义分目录，但默认根都在 `.config/cdx/` 下；`states/` 是
cdx 生成的状态目录，可整体清空重建，清空会丢登录态和缓存，不会丢根目录里的配置。

## 3. 迁移与运行

### 3.1 `~/.codex-web` → `<配置目录>/states`

- cdx 启动或执行 `cdx modelgw` 等需要读取状态的命令时，若旧状态目录存在、默认新状态
  目录尚未接管，且没有存活的旧守护进程，执行一次幂等迁移：把旧状态树（含
  `modelgw/credentials/workbuddy.json`、`modelgw/catalog-*.json`、token、session、
  audit、uploads、backups 等）迁到新状态目录。
- 迁移保持相对路径、目录 0700、文件 0600；同文件系统优先 rename，跨文件系统复制后用
  临时文件原子 rename，再删除旧文件。成功的迁移不得在 `.codex-web` 留下凭据或其它
  cdx 状态文件；空旧目录应删除。
- 目标文件已存在时以新目录为准，不覆盖、不删除旧副本；这与其他配置迁移的冲突规则
  一致。旧副本留给用户人工处理，不能靠覆盖丢失新登录态。
- 迁移失败时不能丢掉可用凭据：如果 WorkBuddy 凭据未能迁移，当前进程继续从旧路径读取
  有效凭据并给出一次不含 token 内容的日志提示；下一次启动重试迁移。启动本身不得因
  旧目录权限问题而失败。
- 迁移只由 cdx 负责，不能把 `~/.codex-web` 的整个目录粗暴移动到配置根目录；配置根
  已有文件必须保持原位置，状态必须落到 `states/`。

### 3.2 旧守护进程仍在运行时

- 如果 `~/.codex-web/cdx.pid` 指向存活的旧版本 daemon，或旧端口/token 仍能通过健康检查，
  CLI 和 Desktop 必须识别这个 legacy daemon，并继续用旧状态目录与它通信，不能新建
  `states/` daemon 造成两个实例或把正在使用的 token/凭据文件移走。
- `cdx status`、`cdx stop` 必须能找到并操作旧守护进程；`cdx restart` 先停止旧进程，再
  迁移状态并启动使用新目录的进程。旧进程退出后，下一次 `start` / 桌面启动完成迁移。
- Desktop 启动时同样先发现存活的 legacy daemon 就直接连接它；否则在新状态目录上启动
  daemon。`cdx-gateway` 读取的 token 也必须来自同一个当前有效状态目录，不能在旧 daemon
  运行时去新目录读空 token。
- 显式设置 `CDX_STATE_DIR` 或 `CODEX_WEB_STATE_DIR` 时以显式目录为该实例的有效状态目录，
  不自动改去 `<配置目录>/states`；同一进程链中的所有入口必须解析出同一个目录。

### 3.3 登录/退出/状态查询

- `cdx modelgw login`、`logout`、`status` 和 Web/Desktop 的模型菜单登录入口，必须读取
  当前有效的配置目录与状态目录；登录成功后的 WorkBuddy 凭据写入
  `<有效状态目录>/modelgw/credentials/<instance>.json`，默认即
  `~/.config/cdx/states/modelgw/credentials/workbuddy.json`。
- 已登录用户在升级后不需要重新登录：迁移成功时凭据文件原样保留并继续可读；旧 daemon
  尚未退出时登录入口继续写旧有效目录，避免运行中的 daemon 看不到新登录态。
- 退出登录删除有效状态目录中的凭据；不同目录之间不能出现一份删除、另一份仍保持登录
  的分裂状态。

## 4. 规则（Ruling）

1. **Ruling 1：状态目录跟着配置根走。** 未显式设置状态目录时使用
   `<配置目录>/states`；不再默认写 `~/.codex-web`。显式环境变量仍优先，配置根和状态根
   的概念不合并。
2. **Ruling 2：WorkBuddy 凭据不需要另立一套路径。** 它是状态目录的一部分，随
   `modelgw/credentials/` 一起迁到 `<配置目录>/states/modelgw/credentials/`；不把凭据
   移到配置根，避免配置目录里混入可执行秘密。
3. **Ruling 3：不在活守护进程脚下搬文件。** 旧 daemon 存活时先继续使用旧目录并保持
   单实例；只有旧进程停止后才迁移。这比为了立刻清空 `.codex-web` 而制造双实例安全。
4. **Ruling 4：迁移不覆盖新状态。** 目标存在时新目录胜出；旧文件保留给人工处理。
   只有确认目标不存在时才移动并删除旧文件。
5. **Ruling 5：所有入口使用同一个有效目录。** `cdx`、`cdx-gateway`、Desktop、CLI 登录和
   文件型凭据解析必须走同一套 `resolveConfigDir` / `resolveStateDir` 规则；不能某一个
   入口还硬编码 `~/.codex-web`。
6. **Ruling 6：不改变凭据格式和权限。** WorkBuddy JSON 字段、0600 文件权限、0700 目录
   权限、refresh 写回同一文件和登录协议均不变，只改位置与迁移。

## 5. 验收标准

1. 全新安装：不存在 `~/.codex-web`；`~/.config/cdx/states/` 创建并保存 token、port、
   pid、log、audit、uploads、backups 和模型网关缓存；WorkBuddy 登录写入
   `~/.config/cdx/states/modelgw/credentials/workbuddy.json`（0600）。
2. 现有安装已有 `~/.codex-web/modelgw/credentials/workbuddy.json`：无旧 daemon 时启动
   一次后文件出现在新状态目录，旧文件被移走，`cdx modelgw status` 仍显示已登录，模型
   菜单无需重新登录；旧目录不遗留 cdx 状态文件。
3. 旧 daemon 仍存活：新 CLI/Desktop 不启动第二个 daemon，不移动旧凭据；`cdx stop` /
   `cdx restart` 能操作旧进程；停止后下一次启动迁移并按新路径运行。
4. 两处都有同名状态文件：新目录文件保留且生效，旧文件不改不删；两处都有凭据时不会
   相互覆盖或出现登录态分裂。
5. 迁移失败（旧目录只读、跨盘复制失败）：进程仍能使用旧的有效凭据；错误日志不泄露
   token 内容；下次启动可重试成功。
6. 显式 `CDX_STATE_DIR`、`CODEX_WEB_STATE_DIR`、`CDX_CONFIG_DIR`、`XDG_CONFIG_HOME` 的
   优先级正确；`cdx`、`cdx-gateway`、Desktop 和 `cdx modelgw` 对同一进程链解析出一致
   路径。
7. 文档、README、安全说明和 gateway 说明中的路径统一更新；状态目录说明明确为
   `<配置目录>/states`，并说明旧目录迁移与显式覆盖行为。

## 6. 文件级改动

| 文件或包 | 改动 |
| --- | --- |
| `internal/kernel/configdir.go`（或新增 state-dir 文件）及测试 | 统一解析默认状态目录为 `<configDir>/states`；实现状态树迁移、冲突保留、旧 daemon 存活时不迁移和失败回退；覆盖新路径、旧 `.codex-web`、环境变量优先级与凭据迁移测试 |
| `cmd/cdx/main.go`、`cmd/cdx/modelgw.go` 及测试 | 启动/status/stop/restart/login/logout 前解析有效状态目录；legacy daemon 检测；迁移完成后再启动 gateway；登录/退出使用新凭据路径 |
| `cmd/cdx-gateway/main.go` 及测试 | token 文件路径与 cdx 使用同一状态目录解析，不能继续硬编码 `~/.codex-web` |
| `desktop/platform/daemon.go` 及测试 | 默认状态目录与 CLI 一致；发现旧 daemon 时连接旧端点，否则在新状态目录启动并传递一致环境；读取 port/token 的测试覆盖迁移前后 |
| `internal/modelgw/configured/configured.go` 及测试 | WorkBuddy 默认凭据路径随有效状态目录解析；登录、刷新、退出都作用于同一个新路径，保持 0600 |
| `internal/kernel/managedmodels.go` 及测试 | 模型目录缓存继续位于有效状态目录的 `modelgw/`，不混入配置根 |
| docs/README/安全与网关说明 | 更新状态目录默认值、最终目录表、迁移行为、显式环境变量与旧 daemon 说明 |

不改变配置目录里用户可编辑文件的位置；不改 Web UI/Desktop 布局、模型协议、凭据格式、
token 生成、端口分配、登录流程或依赖；不新增公开 API/环境变量，只把既有
`CDX_STATE_DIR` 的默认值改为 `<配置目录>/states`。
