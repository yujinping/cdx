# 在 Windows 上通过 WSL2 使用 Codex Web

Codex Web 目前没有原生 Windows 二进制。Windows 10/11 可以先装 WSL2，
在 WSL 里运行 Linux 版 `cdx` + Codex CLI，再用 Windows 的浏览器访问。

整体结构：

```
Windows 浏览器  ──localhost──▶  WSL2 (Ubuntu)
                                  ├─ codex app-server
                                  └─ cdx (127.0.0.1:5299)
```

会话、令牌、日志都在 WSL 的用户目录里，和 Windows 侧文件系统分开。

## 1. 安装 WSL2

以管理员身份打开 PowerShell：

```powershell
wsl --install -d Ubuntu
wsl --update
wsl --set-default-version 2
```

装完重启，按提示创建 Linux 用户名和密码。确认版本：

```powershell
wsl -l -v
```

`VERSION` 应该是 `2`。

> 需要 Windows 10 2004+ 或 Windows 11。Windows 10 太老的版本只能升到 WSL1，
> WSL1 的 localhost 转发和文件性能都更差，不建议。

## 2. 在 WSL 里安装并验证 Codex CLI

打开 Ubuntu 终端（开始菜单里的 Ubuntu，或 PowerShell 里输入 `wsl`）：

```bash
codex --version
```

如果提示找不到命令，按官方文档安装 Linux 版 Codex CLI：
<https://developers.openai.com/codex/cli>

然后配置模型。以本项目的自定义 provider 为例：

```bash
mkdir -p ~/.codex
# 把 macOS 上的 ~/.codex/config.toml 复制过来，或按需重写
export CODEX_API_KEY="sk-..."
codex exec "你好"
```

`CODEX_API_KEY` 建议写进 `~/.bashrc`（或 `~/.zshrc`，取决于你的 shell）：

```bash
echo 'export CODEX_API_KEY="sk-..."' >> ~/.bashrc
source ~/.bashrc
```

能正常回复，再继续。

## 3. 安装 cdx

下载 Linux x64 版（当前 Windows 用户基本都是 x64）：

```bash
mkdir -p ~/.local/bin
curl -fL -o /tmp/cdx \
  https://github.com/yujinping/cdx/releases/latest/download/cdx-linux-amd64
chmod +x /tmp/cdx
install -m 755 /tmp/cdx ~/.local/bin/cdx

echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc
source ~/.bashrc
cdx version
```

> Release 目前只提供 `linux-amd64`。Windows on ARM（ARM64）需要自己在 WSL 里
> `go build -o cdx ./cmd/cdx`，或者在 x64 模拟下运行 x64 版。

## 4. 启动

WSL 里没有桌面环境，用 `CDX_NO_OPEN=1` 跳过自动开浏览器：

```bash
CDX_NO_OPEN=1 cdx start
cdx status
```

终端会打印类似：

```
http://127.0.0.1:5299/?token=xxxxxxxx
```

把整个地址复制到 Windows 的 Chrome / Edge 打开。第一次打开后服务端会种
HttpOnly Cookie 并 302 到干净的 `http://127.0.0.1:5299/`，之后刷新不用再带 token。

## 5. 如果 Windows 浏览器连不上

WSL2 默认有 localhost 转发，多数机器直接就能打开。连不上时按顺序试：

### 方案 A：启用镜像网络（推荐，Windows 11 22H2+）

在 Windows 用户目录新建或编辑 `C:\Users\<你的用户名>\.wslconfig`：

```ini
[wsl2]
networkingMode=mirrored
```

保存后关闭所有 WSL 终端，执行：

```powershell
wsl --shutdown
```

重新打开 Ubuntu，`CDX_NO_OPEN=1 cdx start`，再访问
`http://127.0.0.1:5299/`。镜像模式下 Windows 和 WSL 共享 localhost，
对绑定在 `127.0.0.1` 的服务最省事。

### 方案 B：端口转发（老的 WSL2 NAT 模式）

先让 `cdx` 监听所有地址（这样 WSL 虚拟网卡的请求才能进来）：

```bash
CDX_BIND=0.0.0.0 CDX_NO_OPEN=1 cdx restart
hostname -I | awk '{print $1}'    # 记下 WSL 的 IP，例如 172.24.x.x
```

在 Windows 管理员 PowerShell 里：

```powershell
netsh interface portproxy add v4tov4 `
  listenaddress=127.0.0.1 listenport=5299 `
  connectaddress=<WSL_IP> connectport=5299

netsh advfirewall firewall add rule name="cdx 5299" `
  dir=in action=allow protocol=TCP localport=5299
```

浏览器仍然访问 `http://127.0.0.1:5299/`，Host 头是 `localhost:5299`，
服务端的 Host 校验能通过。

注意：

- WSL 的 IP 每次重启可能变化，变了要重新执行 portproxy。
- `CDX_BIND=0.0.0.0` 会监听所有网卡，用完可以：
  ```powershell
  netsh interface portproxy delete v4tov4 listenaddress=127.0.0.1 listenport=5299
  netsh advfirewall firewall delete rule name="cdx 5299"
  ```
  然后改回默认的 `127.0.0.1`。

### 方案 C：SSH 隧道（可选）

如果 WSL 里装了 `openssh-server`，也可以在 Windows 上：

```powershell
ssh -L 5299:127.0.0.1:5299 <wsl用户>@<WSL_IP>
```

保持 SSH 窗口不关，浏览器访问 `http://127.0.0.1:5299/`。
这个方式不会把服务暴露到局域网，但配置比方案 A 麻烦。

## 6. 文件放在哪

- 代码仓库建议放在 WSL 的 ext4 里，例如 `~/code/my-project`。
  放在 `/mnt/c/Users/...` 也能用，但 `git status`、文件遍历会明显变慢。
- 工作区选择器里可以直接输入 `/home/<user>/code/...`。
- 状态目录：`~/.codex-web/`（WSL 内）。
- Codex 会话：`~/.codex/`（WSL 内，和 macOS 的不是同一份）。
- 想在 Windows 资源管理器里备份：
  `\\wsl$\Ubuntu\home\<user>\.codex-web`。

## 7. 常用操作

```bash
cdx status
cdx restart
cdx stop
```

升级：用第 3 步的 `curl` 覆盖 `~/.local/bin/cdx`，再 `cdx restart`。

WSL 不会开机自启，所以每次重启 Windows 后，要打开一次 WSL 并执行 `cdx start`。
如果确实需要开机自启，可以用 Windows 任务计划程序调用：

```powershell
wsl.exe -d Ubuntu -u <user> -- bash -lc "cdx start"
```

## 8. 已知限制

- 没有原生 `cdx.exe`；`cdx start/stop/status` 都要在 WSL 里执行。
- 文件树的「用 Zed / VS Code 打开」依赖 WSL 里存在对应命令。
  只装了 Windows 版编辑器时可能打不开，可以先用「复制路径」。
- 图片上传正常：浏览器把 Windows 文件上传到 WSL 里的 `~/.codex-web/uploads`。
- 只监听 loopback（方案 B 临时除外），局域网其他机器默认访问不到。