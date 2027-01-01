<div align="center">

# CDX

**把 Codex CLI 装进浏览器**<br>
本地网页工作台：聊天、跑命令、看 diff、审批。会话仍存在 `~/.codex`。

[![Release](https://img.shields.io/github/v/release/yujinping/cdx?display_name=tag&sort=semver)](https://github.com/yujinping/cdx/releases)
[![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Linux%20%7C%20WSL2-4c8dff)](docs/operations.md)
[![Go](https://img.shields.io/badge/Go-1.21%2B-00ADD8)](https://go.dev/)
[![License](https://img.shields.io/badge/license-MIT-green)](LICENSE)

[一键安装](#一键安装) · [功能截图](#一眼看懂) · [快速开始](#快速开始) · [安全模型](#安全与边界)

</div>

<img src="docs/assets/readme/hero-workbench.webp" alt="CDX 三栏工作台：左侧会话列表、中间对话与折叠过程、右侧代码预览" width="100%">

## 为什么是 cdx

- **本地优先**：只监听 `127.0.0.1`，浏览器直连本机服务，不经过第三方 Web 面板；模型请求仍由 Codex app-server 按你的配置发出。
- **真实 Codex 会话**：共用 `~/.codex`，网页里开的会话可以在终端 `codex resume` 接续，反过来也行。
- **模型选单跟随 Codex 配置**：同时读取 `config.toml` 与 `<name>.config.toml`（profile）里显式声明的 `model_catalog_json`，按来源列出各自的 provider 与模型；选 profile 里的模型时只把该来源的模型层交给对应 thread，不改写任何配置文件。
- **可托管本机模型网关**：通过 `~/.config/cdx/model-gateway-config.toml`（`$CDX_CONFIG_DIR` 可改）把 WorkBuddy、Qoder 账号中的模型作为普通 Codex provider 使用；`model_ids` 可筛想要的模型，WorkBuddy 由 cdx 自己完成设备码登录并把凭据存在状态目录；文本、视觉和工具能力逐模型确认，工具仍由 Codex 执行。
- **单二进制**：`start / stop / restart / status` 全在一个 Go 二进制里，前端是纯静态文件，无 npm 构建。

## 一眼看懂

<table>
<tr>
<td width="50%"><img src="docs/assets/readme/file-panel.webp" alt="右侧文件面板：文件树、README 预览标签和打开方式菜单" width="100%"><br><sub><b>右侧文件与变更</b>：文件树、Markdown / 代码预览、Git diff，不必离开对话。</sub></td>
<td width="50%"><img src="docs/assets/readme/team-agents.webp" alt="多智能体团队块：成员状态、派生任务与子智能体回报" width="100%"><br><sub><b>多智能体可见</b>：团队块、子智能体状态与回报都折叠在过程里。</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/assets/readme/chat-approval.webp" alt="命令审批卡片：高风险标签、命令、工作目录与允许 / 拒绝按钮" width="100%"><br><sub><b>审批不失控</b>：高风险命令标记，允许一次 / 本会话 / 拒绝，决定写入审计日志。</sub></td>
<td width="50%"><img src="docs/assets/readme/chat-process.webp" alt="桌面端对话：折叠的思考与命令过程、最终答复和输入区" width="100%"><br><sub><b>对话与过程折叠</b>：思考、命令、工具合并成一行，最终答复始终完整。</sub></td>
</tr>
</table>

## 手机与 PWA

<table>
<tr>
<td width="34%"><img src="docs/assets/readme/mobile-pwa.webp" alt="手机宽度下的 CDX 界面：顶栏、对话、折叠过程与输入区" width="100%"></td>
<td>
<p>窄屏下侧栏改为抽屉，会话区保留完整阅读宽度；输入框支持粘贴 / 拖拽图片，Chrome 可以把本地页面安装成独立窗口应用。</p>
<ul>
<li>顶栏菜单打开工作区与会话列表</li>
<li>支持 PNG / JPEG / GIF / WebP，单张 10MB 以内，最多 6 张</li>
<li>手机横屏时右栏常驻「对话」Tab：输入区移到右侧，文件 / 变更同栏切换，消息区不再被输入框挤扁</li>
<li>PWA 启动时用相对地址重新种 7 天 Cookie，不会因令牌轮换被当成新应用</li>
</ul>
</td>
</tr>
</table>

## 功能亮点

<table>
<tr>
<td width="50%"><img src="docs/assets/readme/icons/chat.svg" width="22" alt="会话图标"> <b>真实 Codex 会话</b><br>共用 <code>~/.codex</code>，和 CLI 互相 <code>codex resume</code>。</td>
<td width="50%"><img src="docs/assets/readme/icons/fold.svg" width="22" alt="过程折叠图标"> <b>过程默认折叠</b><br>思考、命令、工具、子智能体合成一行，最终答复始终完整。</td>
</tr>
<tr>
<td width="50%"><img src="docs/assets/readme/icons/files.svg" width="22" alt="文件图标"> <b>右侧文件与变更</b><br>文件树、Markdown / 代码预览、Git diff 集中在一个可调宽面板。</td>
<td width="50%"><img src="docs/assets/readme/icons/shield.svg" width="22" alt="审批图标"> <b>审批不失控</b><br>高风险命令标记、允许一次 / 本会话 / 拒绝，审计落盘。</td>
</tr>
<tr>
<td width="50%"><img src="docs/assets/readme/icons/agents.svg" width="22" alt="多智能体图标"> <b>多智能体可见</b><br>团队块、子智能体 tab、派生 / 等待 / 中断状态一目了然。</td>
<td width="50%"><img src="docs/assets/readme/icons/lock.svg" width="22" alt="安全图标"> <b>本地优先安全</b><br>随机令牌、HttpOnly Cookie、Host / Origin 校验与 RPC 白名单。</td>
</tr>
<tr>
<td width="50%"><img src="docs/assets/readme/icons/terminal.svg" width="22" alt="终端图标"> <b>单二进制</b><br><code>start / stop / restart / status</code> 全在一个 Go 二进制里。</td>
<td width="50%"><img src="docs/assets/readme/icons/phone.svg" width="22" alt="手机图标"> <b>手机与 PWA</b><br>窄屏抽屉、图片粘贴、安装为独立窗口应用。</td>
</tr>
</table>

## 一键安装

macOS / Linux / WSL2 使用同一行命令：

```bash
curl -fsSL https://raw.githubusercontent.com/yujinping/cdx/master/install.sh | bash
```

脚本会识别平台与 CPU 架构，从 GitHub Release 下载最新二进制，用 `SHA256SUMS` 校验后安装到 `/usr/local/bin`（不可写时用 `~/.local/bin`）。自定义目录、固定版本和 Windows 细节见 [安装、运维与排障](docs/operations.md)。

## 快速开始

```bash
# 1. 确认 Codex CLI 可用
codex --version && codex exec "你好"

# 2. 安装 cdx
curl -fsSL https://raw.githubusercontent.com/yujinping/cdx/master/install.sh | bash

# 3. 启动（默认 http://127.0.0.1:5299）
cdx start
```

`cdx start` 会后台启动并在就绪后打开浏览器；`cdx status` 查看端口和地址，`cdx stop` 停止。完全权限需要手动确认，重启后不会保留。

## 桌面应用（macOS）

除浏览器与 PWA 外，cdx 还提供一个基于 [Viva](https://github.com/vivaui/viva) 的原生桌面应用 `cdx-desktop.app`（Go 自绘界面、无 WebView）。它和 Web UI 共用同一个 `cdx` 守护进程与内核，支持原生菜单、单实例、窗口状态记忆、系统通知与 Dock 徽标，功能与浏览器端等价。

```sh
# 本地构建（需要 Go；在发布版本上还需 macOS）
cd desktop && VERSION=$(cd .. && git describe --tags --abbrev=0 | sed 's/^v//') bash build-app.sh
cp -R dist/cdx-desktop.app /Applications/
open /Applications/cdx-desktop.app

# 生成内含 universal 二进制的 DMG
VERSION=$(git describe --tags --abbrev=0 | sed 's/^v//') ./desktop/package-dmg.sh
```

桌面端细节与已知限制见 [使用手册 › 桌面应用](docs/usage.md#桌面应用cdx-desktopappmacos)。桌面端的自动化界面测试（Viva headless）与 Web 用例一一对应，见 [等价矩阵](e2e/parity.md)；发版前人工验收清单见 [UAT](docs/uat.md)。

## 平台支持

| 平台 | 支持 | 说明 |
| --- | --- | --- |
| macOS 12+ | ✅ | 官方桌面版要求 macOS 13+ 时的本地替代方案 |
| Linux | ✅ | amd64 / arm64，能跑 Codex CLI 即可 |
| Windows 10/11 | ✅ | 通过 WSL2 使用 Linux 版，见 [docs/wsl.md](docs/wsl.md) |
| 自行编译 | Go 1.21+ | 运行编译好的 `cdx` 不需要 Go / Node |

## 工作方式

<img src="docs/assets/readme/architecture.svg" alt="架构图：浏览器通过 HTTP / SSE 连接 cdx，cdx 通过 JSONL stdio 连接 codex app-server，app-server 再访问模型" width="100%">

```text
浏览器  ──HTTP/SSE──▶  cdx（Go）  ──stdio JSONL──▶  codex app-server  ──▶  模型
```

`cdx` 启动 `codex app-server` 子进程，把流式文本、命令输出、审批请求和 token 用量通过 SSE 推给浏览器，再把新建会话、发消息、停止与审批结果转成 JSON-RPC。子进程崩溃会按指数退避自动重启，SSE 断线后前端会重新同步状态。

## 安全与边界

- 只绑定 `127.0.0.1`，启动时生成随机 token；token 换取 7 天有效的 HttpOnly Cookie，地址栏会被 302 清洗。
- 所有 `/api/*` 需要认证；写操作校验同源 Origin、`Content-Type` 和 `X-Codex-Web: 1`，并校验 Host 防 DNS rebinding。
- `/api/rpc` 只允许白名单方法；审批决定追加到 `~/.config/cdx/states/audit.jsonl`。
- 单用户、单 app-server 子进程；不建议两个标签页同时操作同一会话。

完整防护与 dsh-auth 子路径部署见 [安全模型](docs/security.md)。

## 文档

| 文档 | 内容 |
| --- | --- |
| [使用手册](docs/usage.md) | 对话、模型与权限、右侧面板、Git 分支、会话管理、审批、快捷键 |
| [安装、运维与排障](docs/operations.md) | 编译启动、状态文件、环境变量、数据位置、常见问题、已知限制 |
| [安全模型](docs/security.md) | 本机防护、Cookie / CSRF / Host 校验、dsh-auth 子路径部署 |
| [开发与测试](docs/development.md) | `go test`、目录结构、设计来源与第三方许可 |
| [Windows / WSL2](docs/wsl.md) | WSL2 安装、端口转发、文件存放与限制 |
| [更新日志](CHANGELOG.md) | 每个版本的修复与改进 |

## 设计来源与许可

配色、圆角、阴影与字体栈参考 [microsoft/FreeHand](https://github.com/microsoft/FreeHand) 的 Web 主题（MIT License），只沿用设计语言与 token 取值；右栏代码高亮使用 [CodeMirror 5](https://codemirror.net/5/)（MIT License），源码随二进制内嵌，不依赖 CDN。

项目以 [MIT License](LICENSE) 发布。历史截图与架构图说明见 [docs/assets/readme/SOURCES.md](docs/assets/readme/SOURCES.md)。
