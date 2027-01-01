# 安装、运维与排障

本页保留完整安装步骤、状态文件、环境变量、常见问题和已知限制；只想先跑起来可以回 README 看三步快速开始。

[← 返回 README](../README.md)


## 一键安装（macOS / Linux / WSL2）

```bash
curl -fsSL https://raw.githubusercontent.com/yujinping/cdx/master/install.sh | bash
```

脚本会：

- 自动识别 macOS / Linux 与 CPU 架构（amd64 / arm64）
- 从 GitHub Release 下载**最新版**对应的二进制
- 用 `SHA256SUMS` 校验下载内容
- 安装到 `/usr/local/bin`（可写时）或 `~/.local/bin`，并设置可执行权限
- 目录不在 `PATH` 时，自动写入 `~/.zshrc` / `~/.bashrc`

常用变体：

```bash
# 安装到自定义目录，不修改 PATH
curl -fsSL https://raw.githubusercontent.com/yujinping/cdx/master/install.sh | bash -s -- --dir "$HOME/bin" --no-path
```

Windows 用户先按 [Windows / WSL2 说明](wsl.md) 装好 WSL2，再在 WSL 里执行上面同一行命令。
安装完成后仍然需要本机 Codex CLI 可用，然后 `cdx start`。

## 前置条件

1. 已安装 Codex CLI：`codex --version` 能输出版本（本项目在 `codex-cli 0.174.0` 上开发）
2. 模型能正常用：在终端里跑一次 `codex exec "你好"` 能出结果
   （若用自定义 provider，确保 `CODEX_API_KEY` 等环境变量在 shell 里已 `export`；也可以用 `codex login` 登录）
3. 只有**自己编译**时才需要 Go 1.21+；直接运行编译好的 `cdx` 不需要 Node、Go 或任何运行时

## 编译与启动

```bash
cd codex-web
go build -o cdx ./cmd/cdx
./cdx start
```

想在任何目录直接使用 `cdx`：

```bash
install -m 755 cdx /usr/local/bin/cdx
cdx status
```

常用命令：

```bash
./cdx start     # 后台启动，就绪后自动打开浏览器
./cdx status    # 查看是否在运行、当前端口和地址
./cdx restart   # 重启（令牌和会话 Cookie 不变，不打开浏览器）
./cdx stop      # 停止
./cdx run       # 前台运行，调试用，Ctrl+C 退出
```

`cdx start` 会把自己 fork 成后台进程，日志写到 `<配置目录>/states/cdx.log`（默认 `~/.config/cdx/states/cdx.log`），等端口就绪后再打开浏览器。
运行状态都在 `<配置目录>/states/`（默认 `~/.config/cdx/states/`）：

| 文件 | 作用 |
| --- | --- |
| `cdx.pid` | 当前服务进程号，`stop`/`status` 靠它判断 |
| `cdx.port` | 实际监听端口（5299 被占用时会自动往后试） |
| `cdx.exe` | 启动它的二进制路径，防止误停别的进程 |
| `cdx.log` | 服务日志，启动失败先看这里：`tail -n 50 ~/.config/cdx/states/cdx.log` |
| `token` | 访问令牌，首次运行自动生成，之后一直复用 |
| `session-id` | 会话 Cookie 密钥，重启后浏览器不掉线 |

想换令牌就删掉 `~/.config/cdx/states/token` 再 `./cdx restart`；旧链接随即失效。

从 0.5.2 Node 版迁移：如果旧的 Node 服务还在运行，先在旧目录执行 `./cdx.sh stop`；旧目录已删除的话，先确认 5299 端口没有被占用。
旧版本遗留的 `~/.codex-web` 会在没有旧守护进程运行时自动迁到 `~/.config/cdx/states/`；令牌和会话 Cookie 保持不变，已登录的浏览器不需要重新打开。旧守护进程仍存活时先复用旧目录，停止后再迁。

启动后浏览器会自动打开；网址形如：

```
http://127.0.0.1:5299/?token=xxxxxxxx
```

打开带 `?token=` 的地址后，服务端会校验令牌、种下一个 `HttpOnly` 的会话 Cookie，
然后 302 跳到干净的 `http://127.0.0.1:5299/`。之后地址栏、浏览历史、截图里都不再有 token；
刷新或新开标签页只要 Cookie 还在（7 天有效）就能直接访问。

## Windows：通过 WSL2 使用

没有原生 Windows 二进制；Windows 10/11 在 WSL2 里跑 Linux 版 `cdx`，用 Windows 浏览器访问。

1. 管理员 PowerShell 安装 WSL2：`wsl --install -d Ubuntu`，然后 `wsl --update`
2. 在 Ubuntu 里按[官方文档](https://developers.openai.com/codex/cli)装 Codex CLI，确认 `codex exec "你好"` 能用
3. 安装 cdx（与 macOS/Linux 同一条命令）：
   ```bash
   curl -fsSL https://raw.githubusercontent.com/yujinping/cdx/master/install.sh | bash
   source ~/.bashrc
   ```
4. 启动：`CDX_NO_OPEN=1 cdx start`，把打印的 `http://127.0.0.1:5299/?token=...` 复制到 Windows 浏览器
5. 连不上：Windows 11 22H2+ 可在 `C:\Users\<你>\.wslconfig` 写 `[wsl2]` / `networkingMode=mirrored`，再 `wsl --shutdown`；老版本用端口转发

完整步骤、端口转发、文件存放和已知限制见 [Windows / WSL2 说明](wsl.md)。

## 数据放在哪

- 会话：`~/.codex/`（Codex 自己的会话库，和 CLI 共用）
- 工作区列表：`~/.config/cdx/workspaces.json`（含手动添加的目录和隐藏列表，原子写入）
- 审批审计：`~/.config/cdx/states/audit.jsonl`
- 上传图片：`~/.config/cdx/states/uploads/`

想重来就删掉 `~/.config/cdx/states/`，下次启动会重新生成；配置根里的 `settings.json` 等用户配置不会被删。

## 环境变量

| 变量 | 作用 |
| --- | --- |
| `CDX_PORT` / `PORT` | 起始端口，默认 5299，占用时自动往后试 |
| `CDX_BIND` / `CODEX_WEB_HOST` | 绑定地址，默认 `127.0.0.1`（不建议改） |
| `CDX_STATE_DIR` / `CODEX_WEB_STATE_DIR` | 状态目录，默认 `<配置目录>/states`（通常 `~/.config/cdx/states`） |
| `CODEX_WEB_TOKEN` | 固定访问令牌（默认随机生成并复用） |
| `CDX_NO_OPEN=1` / `CODEX_WEB_NO_OPEN=1` | 不自动打开浏览器 |
| `CODEX_BIN` | `codex` 可执行文件路径 |
| `CDX_REQUIRE_AUTH=1` | 页面导航必须已认证，401 供 dsh-auth 引导；API/静态资源仍按原规则 |
| `CDX_DSH_TOKEN_LOG` | 启动时写入 dsh-auth 可读的 `dsh web: …?token=…` 行 |

## 常见问题

**端口被占用**：默认 5299，会自动往后试 5300、5301…；也可 `CDX_PORT=5000 ./cdx start`

**提示「缺少 CODEX_API_KEY」**：二进制会自动从 `~/.zshrc` 读取 `export CODEX_API_KEY=...`；
也可以在启动它的终端里先 `export CODEX_API_KEY=...` 再 `./cdx start`。用 ChatGPT 登录的话底部会显示「已登录 · 邮箱」。

**浏览器显示 401 / 「访问令牌无效或会话已过期」**：Cookie 过期（7 天）或令牌被换过，
用 `./cdx status` 打印的完整网址重新打开一次即可。页面检测到 401 会直接提示，不会无限转圈。

**服务端重启后页面一直「重连中…」**：页面会在 2 秒内探测 `/api/health`，如果是令牌失效会切到错误页；
否则 EventSource 会自动重连并重新同步。`./cdx restart` 会保留 Cookie，不需要重新打开。

**改了前端没生效**：服务端对静态文件禁用缓存（`no-store`），刷新即可；必要时 Cmd+Shift+R。

**改了 Go 代码怎么生效**：重新 `go build -o cdx ./cmd/cdx`，再 `./cdx restart`。

**会话列表是空的**：`thread/list` 只列当前 `~/.codex` 里的会话；换个 `CODEX_HOME` 启动的 CLI 会话不在这里。

**和 CLI 同时用一个会话**：可以，但不建议同时向同一个会话发消息；网页端刷新后会从服务端补齐历史。

**能否开机自启**：可以自己加 LaunchAgent，在项目目录执行 `/绝对路径/cdx start`；
`CODEX_API_KEY` 写进 `~/.zshrc` 即可，二进制会读取。

## 已知限制

- 单用户、单 app-server 子进程；多标签页共享同一个会话进程，仍不建议两个标签同时操作同一会话
- 只做了中文界面，没有 i18n；浅色主题已支持，但没有独立的主题编辑器
- MCP elicitation 只支持拒绝/取消，复杂的表单请求建议到 CLI 里处理
- 历史一次最多加载 3000 个 turn（30 页 × 100），足够日常使用
- Linux 下自动打开浏览器依赖 `xdg-open`；Windows 通过 WSL2 使用，见 [Windows / WSL2 说明](wsl.md)
