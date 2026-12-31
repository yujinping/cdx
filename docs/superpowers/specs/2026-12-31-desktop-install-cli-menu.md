# Desktop 菜单：安装命令行工具（symlink 到 PATH）

> 状态：**已批准** · 2026-12-31 · 分支 `refactor/kernel-viva`
>
> 一句话：App 的「文件」菜单新增「安装命令行工具 / 卸载命令行工具」，一键把 App 内
> 置的 `cdx` 符号链接到用户 PATH 中的可写目录，终端里直接敲 `cdx` 就能用。

## 1. 用户需求

> App 加个安装命令行工具菜单入口，自动建 symlink 到 PATH。

背景：DMG 里的 `cdx-desktop.app` 已经内嵌 universal `cdx`
（`Contents/MacOS/cdx`），App 自己启动守护进程时会优先用它；但用户在终端里直接执行
`cdx` 仍找不到，除非手工 `ln -s` 或跑 `install.sh`。用菜单一步把内置 CLI 挂到 PATH。

## 2. 决策（Ruling）

- **Ruling 1：菜单入口**。macOS 原生菜单「文件」在「设置…」之后新增两项：
  - `安装命令行工具`
  - `卸载命令行工具`
  无快捷键；无 callback 时禁用（沿用 `action()` 约定）。卸载入口是为了让用户能撤回到
  安装前的状态，且只删除「指向当前 App」的符号链接。
- **Ruling 2：符号链接，不拷贝**。链接目标 = 当前运行 App 的同目录 `cdx`
  （`/Applications/cdx-desktop.app/Contents/MacOS/cdx`）；若同目录没有 `cdx`
  （开发环境的无 `BUNDLE_CDX` 构建），回退到 `findCDX` 解析到的 `cdx`
  （`CDX_BIN` → PATH）。链接名恒为 `cdx`。
  若可执行文件路径含 `AppTranslocation`（从 DMG 直接运行、未拖进「应用程序」），
  报错提示先把 App 拖进「应用程序」文件夹——那不是稳定路径，链接会失效。
- **Ruling 3：目标目录选择（按优先级）**。只看用户**登录 shell** 的 PATH
  （`ShellEnv`，与守护进程启动同源；Finder 启动的 App 自身 PATH 只有系统目录）：
  1. `~/.local/bin`：在 PATH 中且可写（不存在时在 PATH 中则可创建）→ 选它；
  2. `/usr/local/bin`、`/opt/homebrew/bin`：在 PATH 中且可写 → 按此顺序选；
  3. PATH 中其余第一个存在且可写的目录；
  4. 都不满足 → 回退 `~/.local/bin`（`MkdirAll` 创建），结果标记 `InPATH=false`，
     toast 提示该目录不在 PATH 并给出 `export PATH="$HOME/.local/bin:$PATH"`。
  不写 `/usr/bin`、`/bin` 等系统目录，不静默修改 `~/.zshrc` / `~/.bashrc`。
- **Ruling 4：不覆盖用户的已有 `cdx`**。
  - 目标位置不存在 → 建 symlink，成功。
  - 已是 symlink 且解析后指向当前 App 的 `cdx` → 幂等成功（`AlreadyInstalled=true`）。
  - 已是 symlink 但指向别处 / 普通文件 / 目录 → 报冲突错误（toast 说明路径），不覆盖。
  提示文案：
  - 安装成功：`已安装命令行工具：<link>`；
  - 已安装：`命令行工具已安装：<link>`；
  - 不在 PATH 的安装：`已安装命令行工具：<link>（该目录不在 PATH，请执行 export PATH="<dir>:$PATH" 后重开终端）`；
  - 失败：`安装命令行工具失败：<err>`；
  - 卸载成功：`已卸载命令行工具：<link>`；
  - 无可卸载：`未安装命令行工具`；
  - 卸载失败：`卸载命令行工具失败：<err>`。
- **Ruling 5：卸载**。扫描候选目录（`~/.local/bin`、`/usr/local/bin`、`/opt/homebrew/bin`、
  PATH 其余项），找到**指向当前 App `cdx`** 的 symlink 才删除；普通文件或指向别处的
  链接一律不动。多个目录都有指向当前 App 的链接时全部删除。
- **Ruling 6：可测试的纯函数**。目录选择、conflict 判定、链接创建/删除全部在
  `desktop/platform/cliinstall.go` 里以依赖注入的 `cliInstallDeps` 实现；生产默认值
  走 `os.UserHomeDir`、`ShellEnv`、`os.Executable`、`os.Lstat/Readlink/Symlink/Remove`。
  `dirWritable` 用临时探针文件判断（可写即建即删），不依赖权限位猜测 ACL。

## 3. 行为

- `文件 → 安装命令行工具`：按上述规则在 PATH 目录里建 `cdx -> <App>/Contents/MacOS/cdx`
  的符号链接，toast 结果；再次点击幂等返回「已安装」。
- `文件 → 卸载命令行工具`：只删指向当前 App 的符号链接，toast 结果。
- 菜单动作经 `ui.Model.InstallCLI / UninstallCLI` 执行（`InstallCLI`/`UninstallCLI`
  在 `ui.Commands` 上暴露），沿用 `m.toast` 显示。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/platform/cliinstall.go`（新） | `CLIInstallResult`、`InstallCLI()`、`UninstallCLI()`、`cliInstallDeps`、`resolveCLIDir`、`cliTarget`、`dirWritable` |
| `desktop/platform/cliinstall_test.go`（新） | 目录选择优先级、幂等、冲突不覆盖、AppTranslocation 拒绝、不在 PATH 的回退提示、卸载只删当前 App 链接 |
| `desktop/platform/menu.go` | `Actions` 增 `InstallCLI` / `UninstallCLI`；「文件」菜单增两项 |
| `desktop/platform/menu_test.go` | 覆盖两个新菜单项的动作与禁用 |
| `desktop/ui/commands.go` | `Commands` 增 `InstallCLI` / `UninstallCLI`；`Model.InstallCLI/UninstallCLI` + toast 文案 |
| `desktop/ui/commands_test.go` | toast 文案与 `Commands` 接线（用注入 seam，不碰真实文件系统） |
| `desktop/main.go` | 把 `cmds.InstallCLI/UninstallCLI` 接到 `platform.Actions` |

## 5. 验收标准

1. 「文件」菜单出现「安装命令行工具」「卸载命令行工具」，点击分别触发安装/卸载。
2. 登录 shell PATH 中 `~/.local/bin` 可写 → 安装后 `~/.local/bin/cdx` 是指向
   `<App>/Contents/MacOS/cdx` 的 symlink；重复点击幂等，toast「命令行工具已安装」。
3. `/usr/local/bin` 可写而 `~/.local/bin` 不在 PATH → 装到 `/usr/local/bin/cdx`。
4. 没有任何可用 PATH 目录 → 创建 `~/.local/bin/cdx`，toast 带 PATH 提示。
5. 已有 `cdx` 普通文件或指向别处的链接 → 不修改，toast 失败。
6. 卸载只删除指向当前 App 的 symlink，普通文件/其它链接不动。
7. `cd desktop && go vet ./... && go test ./... && go tool viva vet` 全绿；根模块
   `go vet ./... && go test ./...` 全绿。

## 6. 不做的事

- 不改 Web UI。
- 不自动改 `~/.zshrc` / `~/.bashrc`（只提示）。
- 不弹文件选择框 / 不申请管理员权限（`osascript` sudo 等）。
- 不实现自更新 / 版本检查。
