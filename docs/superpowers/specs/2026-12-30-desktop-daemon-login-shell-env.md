# Desktop 启动守护进程继承登录 Shell 环境变量

> 状态：**已批准 / 已实现** · 2026-12-30 · 分支 `refactor/kernel-viva`
>
> 一句话：Finder/Dock 启动的 Desktop 只有 launchd 的最小环境，`cdx start` 拉起的守护进程拿不到
> `~/.zshrc` 里 export 的变量（如 `ALIYUN_BAILIAN_API_KEY`），模型调用报
> `Missing environment variable`；改为启动守护进程前先采集用户登录 Shell 环境再传给 `cdx start`。

## 1. 现状与证据

- Desktop 里发消息，会话出现 `systemError` 卡片：`Missing environment variable: `ALIYUN_BAILIAN_API_KEY`.`
- 该变量只在 `~/.zshrc:47` 导出：`export ALIYUN_BAILIAN_API_KEY=...`。终端里
  `zsh -ilc 'echo $ALIYUN_BAILIAN_API_KEY'` 有值。
- `desktop/platform/daemon.go` 的 `Run()` 用 `deps.Environ()`（`os.Environ()`：Finder 启动时只有
  launchd 的 `PATH=/usr/bin:/bin:/usr/sbin:/sbin`、`HOME`、`TMPDIR` 等最小集合）调用 `cdx start`，
  `cdx start` fork 出的守护进程继承这份环境。
- 已确认当前守护进程（`/Applications/cdx-desktop.app/Contents/MacOS/cdx run`，pid 6049）环境里没有
  `ALIYUN_BAILIAN_API_KEY`；从终端启动的守护进程有。同一模型 Web 可用、Desktop 报缺变量。
- 与 UI 对齐无关，单独一项。

## 2. 目标与非目标

**目标**

1. Desktop 启动 `cdx start` 时，把用户登录 Shell（交互式）环境变量合并进传给守护进程的环境；
   `~/.zshrc` / `~/.zprofile` / `~/.bash_profile` 等导出的变量（API key 等）在守护进程与模型运行
   环境里可见。
2. 采集失败（shell 不存在、超时、不可解析）不阻塞启动：退回现有行为（用 App 自身环境）。
3. 不改变 `cdx start` 的启动方式、状态目录、端口/令牌与端点解析。

**非目标**

- 不改 `cmd/cdx` 的 `cdx start`（终端手动启动行为不变）。
- 不在 Desktop 应用进程里重设 `os.Environ`（桌面端自己读的 `CDX_*` 变量保持现状）。
- 不自动重启已在运行的守护进程；只影响此后新启动的守护进程。

## 3. 行为

1. shell 路径：`$SHELL` 非空则用，否则 `/bin/zsh`。
2. 采集：`<shell> -l -i -c "env -0"`，stdin 接 `/dev/null`，`cmd.Env` 用当前 App 环境，超时 5s
   （超时即 Kill）。`-l` 读登录配置（`.zprofile` / `.bash_profile`），`-i` 读交互配置
   （`.zshrc`），与在终端开窗口时一致。
3. 解析：stdout 按 NUL 切；只接受 `KEY=VALUE` 且 `KEY` 匹配 `[A-Za-z_][A-Za-z0-9_]*` 的条目，
   丢弃无效片段（shell 初始化往 stdout 打的提示语会与首条粘连）。
4. 合并：以 App 现有环境为底，Shell 环境按 `KEY` 覆盖同名项（Shell 的 `PATH` 优先，随后仍按现有
   `augmentPATH` 补 `~/.local/bin`、`/usr/local/bin`、`/opt/homebrew/bin`、`~/go/bin`），再按现有
   `cdxEnv` 强制 `CDX_NO_OPEN=1`。App 独有、Shell 没有的变量（如从终端一次性传入的）保留。
5. 采集失败/为空 → 用原有 `deps.Environ()`，行为同今天。
6. 采集到的环境只在内存里传给 `cdx start`，不写文件、不进日志/诊断输出。

## 4. Ruling

- **Ruling 1**：改 Desktop 启动器而不是 `cmd/cdx`——根因是 macOS GUI 启动环境差异；`cdx start`
  在终端里本来就有正确环境。
- **Ruling 2**：用 `-l -i` 且带 5s 超时 + 失败回退——`-i` 才能拿到 `.zshrc` 的 export，超时防止
  慢 rc 阻塞启动。
- **Ruling 3**：Shell 覆盖 App 同名项——等同终端启动；launchd 的最小 `PATH` 必须被 Shell `PATH` 覆盖。
- **Ruling 4**：不持久化、不打印采集到的环境（可能含密钥）。
- **Ruling 5**：不自动重启守护进程；用户手动退出旧守护进程后由 Desktop 重新拉起才带上新环境
  （遵守「禁止自动重启 cdx」）。

## 5. 实现结构

- 新增 `desktop/platform/shellenv.go`：
  - `loginShell(getenv func(string) string) string`：`$SHELL`，否则 `/bin/zsh`；
  - `parseEnvNUL(data []byte) []string`：NUL 解析 + key 校验；
  - `mergeEnv(base, over []string) []string`：按 key 覆盖合并；
  - `captureShellEnv(...) []string`：跑 `-l -i -c "env -0"`，超时/失败返回 nil，可注入 runner 测试；
  - `ShellEnv() []string`：真实实现（`exec.CommandContext` + 5s + `/dev/null` stdin）。
- `desktop/platform/daemon.go`：
  - `Deps` 增加 `ShellEnv func() []string`（nil 安全，测试可注入）；
  - `DefaultDeps()` 接 `ShellEnv: ShellEnv`；
  - `Run()` 调用 `runStart` 前：`baseEnv = mergeEnv(baseEnv, deps.ShellEnv())`。

## 6. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/platform/shellenv.go`（新） | 登录 Shell 环境采集、NUL 解析、合并、超时与回退 |
| `desktop/platform/daemon.go` | `Deps.ShellEnv`、`DefaultDeps` 接线、`Run` 合并环境 |
| `desktop/platform/shellenv_test.go`（新） | 解析 / 合并 / shell 路径 / 超时采集测试 |
| `desktop/platform/daemon_test.go` | `Run` 把 Shell 环境传给 `cdx start`、失败回退的断言 |
| 本 spec | 实现后补「验收记录」 |

不动 `cmd/cdx`、`public/`、`internal/`、`go.mod`、`AGENTS.md`、发布文件。

## 7. 测试计划（先写失败测试）

1. `parseEnvNUL`：正常多条；开头噪声与首条粘连时丢弃坏条目；无 `=` 的片段丢弃；空值 `A=` 保留。
2. `mergeEnv`：Shell 同名覆盖 App；Shell 新增变量进入结果；App 独有变量保留；同名不重复。
3. `loginShell`：`$SHELL` 非空用它；空 → `/bin/zsh`。
4. `captureShellEnv`：注入 runner 断言参数为 `["-l","-i","-c","env -0"]`；runner 报错/超时 → nil。
5. `Run()`：`Deps.ShellEnv` 返回 `PATH=...`、`ALIYUN_BAILIAN_API_KEY=sk-test` → `cdx start` 的 env
   含该变量、PATH 用 Shell 值再补齐、`CDX_NO_OPEN=1`；`ShellEnv` 返回 nil 时行为不变。
6. 回归：`cd desktop && go test ./...`、根 `go test ./...`、`go vet ./...`、`node --test public/*.test.mjs`。

## 8. 验收标准

1. Desktop 新启动守护进程后，`ps eww -p <daemon pid>` 能看到来自 `~/.zshrc` 的
   `ALIYUN_BAILIAN_API_KEY`（不写日志/磁盘）。
2. Desktop 里用该模型的新对话不再出现 `Missing environment variable: ALIYUN_BAILIAN_API_KEY` 的
   `systemError`。
3. 终端直接 `cdx start` 行为不变。
4. 自动化测试通过；构建并安装 Desktop app 与 dmg；未获确认前不提交、不推送。

## 9. 验收记录

2026-12-30 实现并验证（分支 `refactor/kernel-viva`，`v0.16.19`）：

1. 新增 `desktop/platform/shellenv.go`（`loginShell` / `parseEnvNUL` / `mergeEnv` / `captureShellEnv` /
   `runShellEnv` / `ShellEnv`），`daemon.go` 接 `Deps.ShellEnv`，`Run()` 在 `cdxEnv` 前合并。
2. 测试：`shellenv_test.go`（解析、合并、shell 路径、参数 `-l -i -c "env -0"`、失败/超时回退）与
   `daemon_test.go`（`Run` 把 Shell 的 `ALIYUN_BAILIAN_API_KEY`、PATH 传给 `cdx start`，`CDX_NO_OPEN=1`）
   通过；`cd desktop && go vet ./...`、根 `go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`（499）
   通过（仅既有无关 e2e `TestFILES01` 失败，干净 `bfe3b33` 同样失败）。
3. 真实 smoke：采到 70 条环境变量，含 `ALIYUN_BAILIAN_API_KEY` 与 `PATH`，耗时约 350ms。
4. 已构建并安装 `cdx` 与 `/Applications/cdx-desktop.app`（内嵌 `cdx` 0.16.19）。
5. **未自动重启旧守护进程**（遵守「禁止自动重启 cdx」）；旧 daemon pid 6049 仍为旧环境，
   用户手动退出旧 Desktop/守护进程后重新打开即生效。
   验证：`ps eww -p $(cat ~/.codex-web/cdx.pid) | grep -c ALIYUN_BAILIAN_API_KEY` 应为 1（只看键名）。
6. 未提交、未推送、未打 tag。
