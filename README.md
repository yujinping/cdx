# Codex Web — 给 Codex CLI 的本地网页 GUI

官方 Codex 桌面版从 2026 年 8 月起要求 macOS 13+，macOS 12 装不上新版。
这个项目用 Codex CLI 自带的 `codex app-server`（官方 JSON-RPC 接口）套了一个**本地网页界面**：
浏览器里聊天、跑命令、看 diff、审批操作，和桌面版 GUI 的用法基本一致。

- 不依赖任何 npm 包，只用 Node.js 内置模块
- 只监听 `127.0.0.1`，带随机访问令牌
- 会话仍然是 Codex 自己的会话，存在 `~/.codex`，可以和 CLI 互相 `codex resume`
- macOS 12 / 13 / 14、Linux 都能用（只要能跑 Codex CLI）

当前版本：**0.5.0**。支持可调宽度的左右栏、右侧面板多 Tab（文件 / 变更）、命令输出默认折叠，以及审批生命周期、分页历史、多会话、图片输入、队列发送、用量展示和安全加固。

## 前置条件

1. 已安装 Codex CLI：`codex --version` 能输出版本（本项目在 `codex-cli 0.174.0` 上开发）
2. Node.js 18+：`node --version`
3. 模型能正常用：在终端里跑一次 `codex exec "你好"` 能出结果
   （若用自定义 provider，确保 `CODEX_API_KEY` 等环境变量在 shell 里已 `export`；也可以用 `codex login` 登录）

## 启动

```bash
cd codex-web
./cdx.sh start
```

常用命令：

```bash
./cdx.sh start     # 后台启动，就绪后自动打开浏览器
./cdx.sh status    # 查看是否在运行、当前地址和日志位置
./cdx.sh restart   # 重启（改了 server.mjs 之后用；令牌和会话 Cookie 不变）
./cdx.sh stop      # 停止
```

启动脚本会先检查 `node`、`codex` 和 API Key，在后台拉起服务，等端口就绪后再打开浏览器；
终端里同时打印网址。运行状态都在 `~/.codex-web/`：

| 文件 | 作用 |
| --- | --- |
| `cdx.pid` | 当前服务进程号，`stop`/`status` 靠它 |
| `cdx.log` | 服务日志，启动失败先看这里：`tail -n 50 ~/.codex-web/cdx.log` |
| `token` | 访问令牌，首次运行自动生成，之后一直复用 |

想换令牌就删掉 `~/.codex-web/token` 再 `./cdx.sh restart`；旧链接随即失效。

也可以前台运行（调试用，Ctrl+C 退出）：

```bash
npm start
```

启动后浏览器会自动打开；网址形如：

```
http://127.0.0.1:5299/?token=xxxxxxxx
```

打开带 `?token=` 的地址后，服务端会校验令牌、种下一个 `HttpOnly` 的会话 Cookie，
然后 302 跳到干净的 `http://127.0.0.1:5299/`。之后地址栏、浏览历史、截图里都不再有 token；
刷新或新开标签页只要 Cookie 还在（7 天有效）就能直接访问。会话密钥存在
`~/.codex-web/session-id`，`restart` 不会让已登录的浏览器掉线。

## 用法

### 对话

- **新对话**：左上角「＋ 新对话」；快捷键 `Cmd/Ctrl+N`
- **工作区**：每个工作区就是一个目录。点工作区行会打开它上次的会话；点右侧「＋」在该目录新开对话
- **添加工作区**：点「工作区」右边的「＋ 添加」，可以逐级浏览目录、点快捷入口，也可以直接粘贴路径后回车
- **移除工作区**：鼠标移到工作区行上，点右侧「✕」。只从列表移除，不删目录、不删会话
- **发送**：Enter 发送，Shift+Enter 换行，`Cmd/Ctrl+Enter` 也可以发送
- **排队**：回合运行中按 Enter 会把消息放入队列，本轮结束后自动发送；点队列上的「✕」可移除
- **停止**：回合运行中，右下角「■ 停止」；快捷键 `Cmd/Ctrl+.`
- **@ 文件**：输入 `@` 会弹出当前工作区的文件列表（优先用 `git ls-files`），`↑/↓` 选择、`Enter`/`Tab` 插入；`Esc` 关闭
- **步骤条**：多轮对话后，会话区右侧会出现一列短横线，每条代表一轮。鼠标悬停显示这一轮的提问和回答摘要；点击跳到该轮；当前阅读位置对应的横线会加亮

### 模型与权限

输入框底部一行可以改：模型、推理强度、权限。**权限从下一条消息开始生效**，模型和推理强度在下一次请求生效。

- 权限三档：**仅可查看**（只读，不会改文件）、**工作区内修改**（默认，只写当前目录）、**完全权限**（不限制目录和网络）
- 「完全权限」需要勾选确认；它不会在重启后自动恢复，危险状态会在顶部显示红色提示条
- 下拉框都是自绘的，支持 `↑/↓`、`Enter`、`Esc`

### 编辑、文件跳转

- 鼠标移到自己的某条消息上，点「编辑」：服务端会分叉会话到这条消息之前，把原文填回输入框并重新发送；第一条消息则直接新开会话。原会话保留
- 回答里的 `path/file.js:42` 会变成可点击链接，点击用本机编辑器打开到对应行（依次尝试 `zed`、`code`、`cursor`，可用 `CODEX_WEB_EDITOR` 指定）

### 右侧面板

- 右上角 **右侧栏** 图标（DSH 同款，竖线在右）打开右侧面板；默认停在「文件」Tab，顶部可切到「变更」
- **文件**：目录按需展开（懒加载），不递归扫描整个仓库；点文件会插入 `@相对路径` 到输入框  
  右键菜单：**添加到会话**、**用 Zed 打开**、**用 VS Code 打开**、**在 Finder 中显示**、**用默认应用打开**
- **变更**：汇总本会话里 Codex 写过的文件，按路径去重，显示新增/修改/删除与状态；点一行用默认编辑器打开，右键菜单同文件树
- 会话里生成/修改的文件（diff 卡片）也可以右键，菜单同样可以添加到下一条消息，或直接用外部工具打开
- 面板只在当前工作区生效；切换工作区后「文件」会刷新到新目录
- 拖动面板左边缘可以调宽（最小 280px），双击边缘恢复默认 300px

### 左下角与侧栏

- 侧栏可以整体收起：点标题栏右侧的 **«**，侧栏收成左上角一枚胶囊，再点胶囊展开；状态保存在本机
- 拖动侧栏右边缘可以调宽（最小 240px），双击边缘恢复默认 288px；拖到太窄时会自动停在最小宽度
- 左下角显示 API Key 和连接状态；不再内置终端和设置面板——需要终端或改 Codex 配置时，直接用系统终端 / `~/.codex/config.toml`

### 主题与多标签

- 侧栏标题栏右侧的 ☾/☀ 切换深色/浅色，选择会保存在本机
- 同一条会话在另一个标签页运行时，本页会提示并阻止再发一条消息，避免两个回合互相打断；后台回合的结果会实时同步到所有标签页

### 图片

- 可以直接把图片**粘贴**到输入框、**拖拽**进主区域，或点「＋图片」选择
- 支持 PNG / JPEG / GIF / WebP，单张 10MB 以内，最多 6 张
- 图片会存到 `~/.codex-web/uploads/`，随消息一起发给 Codex

### 会话管理

- 左侧默认只放一个放大镜：点它或按 `Cmd/Ctrl+K` 才展开搜索框，`Esc` 收起并清空（服务端 `thread/list searchTerm`）；旁边是归档图标
- 会话列表支持「加载更多」
- 左下角底栏显示本机 Codex CLI 版本（`codex --version`）：页面加载时读一次，不轮询，刷新页面才更新
- 每个会话行右侧「⋯」菜单：重命名、分叉、压缩上下文、导出 Markdown / JSON、复制 `codex resume …` 命令、归档、删除
- 会话行会显示运行中/未读状态；后台会话完成时会标记未读
- 恢复会话时通过分页接口（`thread/turns/list`）加载完整历史，兼容新版 app-server

### 审批

- Codex 要执行命令或改文件时，输入框上方会出现审批卡片；多个请求会一起列出，并标明属于哪个会话
- 命令审批会标出 `rm -rf`、`sudo`、`curl | sh`、强制推送等高风险模式
- 支持「允许一次 / 始终允许此命令（有 execpolicy 建议时）/ 本会话都允许 / 拒绝 / 取消本回合」
- 不支持的请求会提供「拒绝」，不会再把回合挂死
- 按 `Esc` 可以直接拒绝当前最靠前的一条命令/文件审批（需要填表单的请求不会被误拒）
- 所有审批决定都会追加到 `~/.codex-web/audit.jsonl`（时间、会话、命令、cwd、决定）

### 输出

- 思考过程默认折叠
- 命令执行完成后，输出默认折叠成一行「输出 N 行 · exit 0」，点一下展开；运行中保持展开方便看进度。展开状态会记住，切走再回来不变
- 流式回答原地更新文本，不逐字重建卡片
- 文件改动按文件折叠，带新旧行号和 diff 着色
- 代码块、消息、命令卡片都有复制按钮
- 显示当前会话累计 token / 上下文窗口，以及账号配额
- 点击消息里的图片可以放大预览

### 快捷键

| 快捷键 | 作用 |
| --- | --- |
| `Cmd/Ctrl+N` | 新对话 |
| `Cmd/Ctrl+K` | 聚焦会话搜索 |
| `Cmd/Ctrl+Enter` | 发送 / 排队 |
| `Cmd/Ctrl+.` | 停止当前回合 |
| `Esc` | 关闭弹窗 / 菜单 / 文件面板 / 图片预览；无弹窗时拒绝最新一条审批 |

## 数据放在哪

- 会话：`~/.codex/`（Codex 自己的会话库，和 CLI 共用）
- 工作区列表：`~/.codex-web/workspaces.json`（含手动添加的目录和隐藏列表，原子写入）
- 审批审计：`~/.codex-web/audit.jsonl`
- 上传图片：`~/.codex-web/uploads/`

想重来就删掉 `~/.codex-web/`，下次启动会重新生成。

## 工作方式

```
浏览器  ──HTTP/SSE──▶  server.mjs  ──stdio JSONL──▶  codex app-server  ──▶  模型
```

- `server.mjs` 启动 `codex app-server` 子进程，做四件事：
  1. 把 app-server 的通知（流式文本、命令输出、审批请求、token 用量）通过 SSE 推给浏览器
  2. 把浏览器操作（新建会话、发消息、停止、审批结果、会话管理）转成 JSON-RPC 请求
  3. 没配置 `CODEX_API_KEY` 时，自动从 `~/.zshrc` 读 `export CODEX_API_KEY=...` 传给它
  4. 子进程崩溃后按指数退避自动重启；SSE 断线重连后前端会重新同步会话状态和待审批请求
- 前端是纯静态三件套（`public/index.html`、`style.css`、`app.js`）+ 一个纯函数 Markdown 渲染模块 `public/md.js`，没有构建步骤
- 访问令牌每次启动随机生成；API 请求校验 `X-Auth-Token`、会话 Cookie，并校验 Host / Origin / `X-Codex-Web` 头

## 安全模型

这是本机单用户工具，但仍然做了几层防护：

- 只绑定 `127.0.0.1`，默认随机 token；token 只用于换取 7 天有效的 HttpOnly Cookie，文档页会 302 清洗地址栏
- 所有 `/api/*` 需要认证；写操作要求 `Content-Type: application/json`、同源 Origin 和 `X-Codex-Web: 1`（挡住跨站表单/CSRF）
- 校验 Host 必须是 `127.0.0.1/localhost/[::1]` + 当前端口（挡住 DNS rebinding）
- 响应带 CSP、`X-Frame-Options: DENY`、`nosniff`、`Referrer-Policy: no-referrer`
- `/api/rpc` 只允许白名单里的 app-server 方法
- 审批决定落审计日志；「完全放行」需确认且重启后不保留

## 环境变量

| 变量 | 作用 |
| --- | --- |
| `PORT` | 起始端口，默认 5299，占用时自动往后试 |
| `CODEX_WEB_TOKEN` | 固定访问令牌（默认随机生成） |
| `CODEX_WEB_STATE_DIR` | 状态目录，默认 `~/.codex-web` |
| `CODEX_WEB_CWD` | 新对话的默认目录，默认 `$HOME` |
| `CODEX_WEB_HOST` | 绑定地址，默认 `127.0.0.1`（不建议改） |
| `CODEX_WEB_NO_OPEN=1` | 不自动打开浏览器 |
| `CODEX_BIN` | `codex` 可执行文件路径 |

## 常见问题

**端口被占用**：默认 5299，会自动往后试 5300、5301…；也可 `PORT=5000 ./cdx.sh start`

**提示「缺少 CODEX_API_KEY」**：脚本会自动从 `~/.zshrc` 读取 `export CODEX_API_KEY=...`；也可以在启动它的终端里先 `export CODEX_API_KEY=...` 再 `./cdx.sh start`；
或者确认 `~/.zshrc` 里有 `export CODEX_API_KEY="..."`。用 ChatGPT 登录的话底部会显示「已登录 · 邮箱」。

**浏览器显示 401 / 「访问令牌无效或会话已过期」**：Cookie 过期（7 天）或令牌被换过，用 `./cdx.sh status` 打印的完整网址重新打开一次即可。页面检测到 401 会直接提示，不会无限转圈。

**服务端重启后页面一直「重连中…」**：页面会在 2 秒内探测 `/api/health`，如果是令牌失效会切到错误页；否则 EventSource 会自动重连并重新同步。用 `./cdx.sh restart` 重启时 Cookie 会保留，不需要重新打开。

**改了前端没生效**：服务端对静态文件禁用缓存（`no-store`），刷新即可；必要时 Cmd+Shift+R。

**会话列表是空的**：`thread/list` 只列当前 `~/.codex` 里的会话；换个 `CODEX_HOME` 启动的 CLI 会话不在这里。

**和 CLI 同时用一个会话**：可以，但不建议同时向同一个会话发消息；网页端刷新后会从服务端补齐历史。

**能否开机自启**：可以自己加 LaunchAgent，在项目目录执行 `./cdx.sh start`；`CODEX_API_KEY` 写进 `~/.zshrc` 即可，脚本会读取。

## 开发与测试

```bash
npm run check   # 语法检查
npm test        # 22 项：安全、RPC、审批、文件补全、Markdown（假 app-server，不需要真实模型）
```

Git 仓库从 0.2.1 基线起步，提交按 `feat/fix/perf/docs` 分组，便于回溯。

测试使用 `test/fake-codex.mjs` 模拟 `codex app-server`，覆盖鉴权、CSRF、RPC 白名单、审批闭环与审计、
工作区持久化、图片上传、会话重命名/归档等流程，不需要真实模型。

## 已知限制

- 单用户、单 app-server 子进程；多标签页共享同一个会话进程，仍不建议两个标签同时操作同一会话
- 只做了中文界面，没有 i18n；没有浅色主题
- MCP elicitation 只支持拒绝/取消，复杂的表单请求建议到 CLI 里处理
- 历史一次最多加载 3000 个 turn（30 页 × 100），足够日常使用
- Linux 下自动打开浏览器依赖 `xdg-open`；Windows 未做专门测试

## 目录

```
codex-web/
├── server.mjs              # 本地服务：app-server 桥接 + SSE + 静态文件 + 安全校验
├── server/lib/security.mjs # Host/Origin/Cookie 等纯函数
├── cdx.sh                  # 管理脚本：start / stop / restart / status
├── public/
│   ├── index.html
│   ├── style.css
│   ├── app.js              # 前端状态 / SSE / 渲染 / 审批 / 会话管理
│   └── md.js               # Markdown / diff / ANSI 纯函数渲染器
├── test/                   # node:test 单元 + 集成测试
├── package.json
└── README.md
```
