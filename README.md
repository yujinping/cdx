# Codex Web — 给 Codex CLI 的本地网页 GUI（Go 版）

官方 Codex 桌面版从 2026 年 8 月起要求 macOS 13+，macOS 12 装不上新版。
这个项目用 Codex CLI 自带的 `codex app-server`（官方 JSON-RPC 接口）套了一个**本地网页界面**：
浏览器里聊天、跑命令、看 diff、审批操作，和桌面版 GUI 的用法基本一致。

- **单个 Go 二进制 `cdx`**：自带 `start / stop / restart / status`，不再需要 Node.js 或额外的 shell 管理脚本
- 前端是纯静态文件，没有构建步骤、没有 npm 依赖
- 只监听 `127.0.0.1`，带随机访问令牌和 HttpOnly Cookie
- 会话仍然是 Codex 自己的会话，存在 `~/.codex`，可以和 CLI 互相 `codex resume`
- macOS 12 / 13 / 14、Linux 都能用（只要能跑 Codex CLI）；Windows 10/11 通过 WSL2 使用 Linux 版，见 [docs/wsl.md](docs/wsl.md)

支持可调宽度的左右栏、右侧面板多 Tab（文件 / 变更）、文件类型图标与「打开方式」子菜单、
命令输出默认折叠、输入框上方的 Git 分支切换、底栏上下文占比、缓存命中、生成速度与本轮花费，
以及审批生命周期、分页历史、多会话、图片输入、队列发送、用量展示和安全加固。
回复正文里本轮新增的文件名会变成链接，点击直接在右栏预览；右栏不认识的类型就地提供「打开方式」。

多智能体（Codex `multi_agent_v2`）任务会折叠成一个「团队」块：每个子智能体一行状态，
派生 / 等待 / 中断 / 结束各有语义化卡片，正文里泄漏的 ` 片段会拆成可折叠的思考段。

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

Windows 用户先按 [docs/wsl.md](docs/wsl.md) 装好 WSL2，再在 WSL 里执行上面同一行命令。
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

`cdx start` 会把自己 fork 成后台进程，日志写到 `~/.codex-web/cdx.log`，等端口就绪后再打开浏览器。
运行状态都在 `~/.codex-web/`：

| 文件 | 作用 |
| --- | --- |
| `cdx.pid` | 当前服务进程号，`stop`/`status` 靠它判断 |
| `cdx.port` | 实际监听端口（5299 被占用时会自动往后试） |
| `cdx.exe` | 启动它的二进制路径，防止误停别的进程 |
| `cdx.log` | 服务日志，启动失败先看这里：`tail -n 50 ~/.codex-web/cdx.log` |
| `token` | 访问令牌，首次运行自动生成，之后一直复用 |
| `session-id` | 会话 Cookie 密钥，重启后浏览器不掉线 |

想换令牌就删掉 `~/.codex-web/token` 再 `./cdx restart`；旧链接随即失效。

从 0.5.2 Node 版迁移：如果旧的 Node 服务还在运行，先在旧目录执行 `./cdx.sh stop`；旧目录已删除的话，先确认 5299 端口没有被占用。
状态目录、令牌、会话 Cookie 都沿用 `~/.codex-web`，已登录的浏览器不需要重新打开。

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

完整步骤、端口转发、文件存放和已知限制见 [docs/wsl.md](docs/wsl.md)。

## 用法

### 对话

- **新对话**：左上角「＋ 新对话」；快捷键 `Cmd/Ctrl+N`
- **工作区**：每个工作区就是一个目录。点工作区行会打开它上次的会话；点右侧「＋」在该目录新开对话
- **添加工作区**：点「工作区」右边的目录图标，或「视图选项」菜单里的「添加工作目录…」；可以逐级浏览目录、点快捷入口，也可以直接粘贴路径后回车
- **移除工作区**：鼠标移到工作区行上，点右侧「✕」。只从列表移除，不删目录、不删会话
- **发送**：Enter 发送，Shift+Enter 换行，`Cmd/Ctrl+Enter` 也可以发送
- **排队**：回合运行中按 Enter 会把消息放入队列，本轮结束后自动发送；点队列上的「✕」可移除
- **停止**：回合运行中，输入框右下角的发送按钮会变成「■」停止键；快捷键 `Cmd/Ctrl+.`
- **@ 文件**：输入 `@` 会弹出当前工作区的文件列表（优先用 `git ls-files`），`↑/↓` 选择、`Enter`/`Tab` 插入；`Esc` 关闭
- **引用**：在会话里选中一段文字，选区上方会出现「引用」气泡；点击后以 `>` 引用块插入输入框，可继续在下方补充问题
- **/ 或 $ 技能**：在消息开头或空格/标点后输入 `/` 或 `$` 都会列出 Codex skills（来自 app-server 的 `skills/list`），可按名称/描述搜索；开头输入 `/` 还会列出内置命令，句中只列技能。`↑/↓` 选择、`Enter`/`Tab` 插入；发送时 `/技能` 统一转成 `$技能名`，并附带显式 `skill` 输入项
- **步骤条**：多轮对话后，会话区右侧会出现一列短横线，每条代表一轮。鼠标悬停显示这一轮的提问和回答摘要；点击跳到该轮；当前阅读位置对应的横线会加亮
- **过程折叠**：每轮里连续的思考、命令、文件改动、工具调用、联网搜索、计划与子智能体合并成一行「过程」，默认收起。运行中只显示当前步骤并每秒计时，命令长时间无输出会标「暂无输出」；点该行展开全部细节。你的消息、最终答复和报错始终完整显示。设置「常规 → 会话区收起过程」可关闭

### 模型与权限

输入框底部一行可以改：模型、推理强度、权限。**权限从下一条消息开始生效**，模型和推理强度在下一次请求生效。

- 权限三档：**仅可查看**（只读，不会改文件）、**工作区内修改**（默认，只写当前目录）、**完全权限**（不限制目录和网络）
- 「完全权限」需要勾选确认；它不会在重启后自动恢复，危险状态会在顶部显示红色提示条
- 下拉框都是自绘的，支持 `↑/↓`、`Enter`、`Esc`

### 编辑、文件跳转

- 鼠标移到自己的某条消息上，点「编辑」：服务端会分叉会话到这条消息之前，把原文填回输入框并重新发送；第一条消息则直接新开会话。原会话保留
- 回答里的 `path/file.js:42` 会变成可点击链接，点击用本机编辑器打开到对应行（依次尝试 `zed`、`code`、`cursor`，可用 `CODEX_WEB_EDITOR` 指定）

### 右侧面板

- 右上角 **右侧栏** 图标（DSH 同款，竖线在右）打开右侧面板；面板是 DSH 式的多标签预览，默认停在「文件」标签
- 「文件」标签是常驻页，没有关闭按钮（中键也关不掉），要收起面板点右上角关闭侧栏；改动 / 文件预览标签各有自己的关闭按钮（中键也可以关），关掉当前标签会自动切到相邻标签
- 标签右侧是共用工具栏：**↻** 刷新当前标签内容（文件树 / Git 变更 / 改动），**展开图标**让面板铺满整个窗口（再点变回收起图标，或按 **Esc** 恢复），**✕** 关闭侧栏
- **文件**：目录按需展开（懒加载），不递归扫描整个仓库；文件夹与常见文件类型（代码、Markdown、图片、压缩包、锁文件等）显示对应图标；单击文件在右栏直接预览，**Shift+单击**插入 `@相对路径` 到输入框  
  右键菜单：**添加到会话**、**打开文件**。**打开文件**右侧显示当前默认应用图标，悬停展开子菜单，可选本机已安装的编辑器（Zed / VS Code / Cursor）、Finder 或系统默认应用；图标取自真实 macOS 应用（非手绘），选择后会记住，作为下次的默认打开方式
- 文件树默认隐藏 `.gitignore`（以及 `.git/info/exclude`、全局忽略规则）命中的文件与文件夹，`node_modules`、`dist` 这类目录不再占满列表；可在「设置 → 常规」关掉，关掉后立即恢复完整列表
- **变更**：默认不显示，在「设置 → 常规」打开「右侧栏显示『变更』」后才出现；读取当前工作区的 Git 状态（分支、上游领先/落后），按「已暂存的更改 / 更改 / 未跟踪 / 冲突」分组，逐行显示增删行数；点一行会**新开一个改动标签页**（同一文件不会重复开），标签内可切换工作区/已暂存版本，重命名显示原路径，二进制文件给出提示；点工具栏 ↻ 或切回窗口时刷新。工作区不是 Git 仓库时，退回显示本会话写入的文件
- 文件预览：Markdown 默认渲染（其中的代码块也带语法高亮），可切换「源码 / 预览」，源码视图带行号；代码走只读的 CodeMirror 高亮（横向滚动），常见语言按需加载；图片直接显示；超过 400KB 或 15000 行的文件退回带行号的纯文本，避免右栏卡顿
- 会话里生成/修改的文件（diff 卡片）也可以右键，菜单同样可以添加到下一条消息，或直接用外部工具打开
- 面板只在当前工作区生效；切换工作区后「文件」会刷新到新目录
- 拖动面板左边缘可以调宽（最小 280px），双击边缘恢复默认 300px

### Git 分支

- 当前工作区是 Git 仓库时，输入框上方右侧显示分支图标和自绘下拉框；不是仓库时整个控件隐藏
- 新会话开始前，分支行最左侧还有「工作区」下拉：默认停在上次使用的工作区，菜单列出已保存的工作区（目录名 + 完整路径），选择后左栏、顶栏、右栏文件树与 Git 分支一起切过去；首条消息发出后变为只读。非 Git 工作区的新会话也显示这一行（只有工作区控件）
- 新会话开始前可以切换本地分支；会话开始后改为只读显示当前分支，避免中途切换打断上下文
- AI 在回合里自行 `git checkout` 后，回合结束会重新读取仓库，界面如实显示新分支
- 切换分支会同时刷新右侧「变更」和文件树；有未提交改动导致切换失败时，直接提示 Git 的原始原因

### 左下角与侧栏

- 侧栏可以整体收起：点标题栏右侧的 **«**，侧栏收成左上角一枚胶囊，再点胶囊展开；状态保存在本机
- 拖动侧栏右边缘可以调宽（最小 240px），双击边缘恢复默认 288px；拖到太窄时会自动停在最小宽度
- 左下角显示 Codex CLI 版本和连接状态；API Key 正常时不占位，只有缺少 Key 或登录状态未知时才出现提示徽章。内置设置面板只放界面偏好与优化配置；其余 Codex 配置仍直接改 `~/.codex/config.toml`

### 主题与多标签

- 侧栏标题栏右侧的 ☾/☀ 切换深色/浅色，选择会保存在本机
- 同一条会话在另一个标签页运行时，本页会提示并阻止再发一条消息，避免两个回合互相打断；后台回合的结果会实时同步到所有标签页

### 安装为桌面应用（PWA）

- 页面自带 manifest、192/512 与 maskable 图标，Chrome 可以把 `http://127.0.0.1:<端口>` 装成独立窗口的应用：地址栏右侧的安装图标，或菜单「投放、保存和分享 → 将网页安装为应用…」
- 「设置 → 常规」里的「安装为桌面应用」在 Chrome 允许安装时出现，点一下直接调起安装；已经在应用窗口里打开或装好后自动隐藏
- 装好后从启动台 / 应用程序打开，没有地址栏；窗口边框颜色跟随深/浅主题
- manifest 的 `start_url` 只在带 Cookie 请求时附上访问令牌，应用启动即重新种 7 天 Cookie，装好的应用不会因 Cookie 过期掉线；`id` 固定为 `./`，令牌轮换不会被当成另一个应用
- 附带一个只转发、不缓存的 `sw.js`：Chrome 的安装图标要求存在带 fetch 处理的 Service Worker；cdx 是本地服务，前端资源每次现取，不会被 SW 缓存成旧版本

### 图片

- 点输入框左侧的「＋」打开自绘的图片选择器：浏览**当前工作区**里的图片，缩略图点一下即附加；不弹出系统文件选择器
- 桌面端仍支持把图片**粘贴**到输入框、**拖拽**进主区域
- 工作区图片按本地路径随消息发送，不复制；粘贴的图片存到 `~/.codex-web/uploads/`
- 支持 PNG / JPEG / GIF / WebP，单张 10MB 以内，最多 6 张

### 会话管理

- 「工作区」标题右侧是三个图标：搜索、视图选项、添加目录。搜索平时不占行：点放大镜或按 `Cmd/Ctrl+K` 才在标题下展开搜索框，`Esc` 收起并清空（服务端 `thread/list searchTerm`）
- 「视图选项」菜单：排序方式（最近更新 / 按名称，本地化排序、按标题比较）、筛选会话（隐藏已归档 / 仅显示已归档）、添加工作目录…、刷新会话；当前排序与归档状态在菜单里打勾，排序选择记在 `localStorage.sort`
- 会话列表支持「加载更多」
- 会话标题会跟着轮次走：新会话用第一条提问命名，之后每轮开始自动更新为这一轮提问的首行（本地截取，不调用模型、不额外花 token）；手动重命名过的会话保持原名
- 输入框上方的分支行右侧显示「x 轮」；新会话还没有轮次时不显示
- 左下角底栏显示本机 Codex CLI 版本（`codex --version`）：页面加载时读一次，不轮询，刷新页面才更新
- 分支行的用量胶囊是三选一：本次会话累计 `tok`、缓存命中率、上下文占比；点胶囊弹出菜单（每项一行，带当前数值）切换，选择记在本机、刷新与切会话都保持。默认显示上下文占比，只有一项有数据时胶囊不可点。输入框下方仍显示团队、本轮估算花费、会话累计花费；都带悬停说明，花费两项默认隐藏，可在设置里打开
- 上下文 = 本轮请求的输入 tokens / 上下文窗口（不含生成输出）；胶囊里只显示 `15.8%` 这类百分比，悬停可看 x / 窗口的绝对 token 数。按会话缓存，刷新后仍能显示
- 缓存命中率 = 本轮累计 `cachedInputTokens / inputTokens`，悬停可看缓存与未缓存的绝对 token 数
- 会话累计 tok / 缓存命中 / 上下文在刷新后仍能显示：优先用本机缓存，本地没有（换端口、换浏览器、清过站点数据）时服务端从 Codex 自己的会话 rollout 还原，历史轮次不会只剩「x 轮」
- 花费按整轮所有模型调用的 token、模型单价、忙闲时和缓存命中估算；「本轮」「累计」保留 3 位小数（`¥0.123`，不足 0.001 显示 `<¥0.001`），悬停和面板保留更多小数
- 每个会话行右侧「⋯」菜单：重命名、分叉、压缩上下文、导出 Markdown / JSON、复制 `codex resume …` 命令、归档、删除
- 会话行会显示运行中/未读状态；后台会话完成时会标记未读
- 恢复会话时通过分页接口（`thread/turns/list`）加载完整历史，兼容新版 app-server

### 优化

- 右上角右栏开关左侧的齿轮按钮打开「设置」，内含「常规」「优化」两个 Tab（面板高度固定，切换不跳）；在输入框执行 `/cost` 会直接跳到「优化」Tab
- 优化 Tab 显示本轮、会话累计、缓存命中与「缓存已省」估算；常规 Tab 可打开/关闭输入框下方的「本轮 ¥」「累计 ¥」指标（默认关闭），偏好写入本机 `localStorage`，同端口所有标签页共享
- 常规 Tab 的「隐藏 .gitignore 忽略的文件」默认开启，覆盖整个工作区的右栏文件树；该开关由服务端保存在状态目录 `settings.json`（`GET/POST /api/settings`），不是 `localStorage`，因此换浏览器、开多个标签页也只有一个值
- 常规 Tab 的「右侧栏显示『变更』」默认关闭，覆盖整个工作区：关闭时右侧栏只有「文件」标签，也不会轮询 Git 状态；开关同样存在 `settings.json`，所有标签页和浏览器共享
- 配置体检对比 5 个推荐项：`tool_output_token_limit`、`model_auto_compact_token_limit`、`project_doc_max_bytes`、`model_reasoning_effort`、`model_verbosity`
- 勾选后一键写入 `~/.codex/config.toml`：走 app-server `config/batchWrite` 并带版本校验，写前备份到 `~/.codex-web/backups/`
- 写入后不热加载，避免当前会话缓存失效；提示「新会话生效」
- 会话中途换模型、改推理强度或压缩上下文时，按需提醒缓存会全量失效；可在面板里关闭「缓存破坏提醒」
- 价格表内置百炼 `deepseek-v4.1-flash-1017` 忙闲时单价；其他模型或价格变动可在 `~/.codex-web/pricing.json` 覆盖
- 覆盖格式：`{"currency":"CNY","timezone":"Asia/Shanghai","peakStart":8,"peakEnd":22,"models":{"<model>":{"label":"…","peak":{"input":2,"cachedInput":0.04,"output":8},"offPeak":{"input":1,"cachedInput":0.02,"output":4}}}}`
- 实测 0.174 的 `PostToolUse` hook 只能追加 `additionalContext` 或修改 MCP 工具输出，不能替换 Bash 输出；因此不内置工具输出压缩 hook，统一依赖 `tool_output_token_limit`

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
- 输入框下方显示本会话上下文占比与生成速度；账号配额以徽章形式显示（接口返回时）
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
浏览器  ──HTTP/SSE──▶  cdx（Go）  ──stdio JSONL──▶  codex app-server  ──▶  模型
```

- `cdx` 启动 `codex app-server` 子进程，做四件事：
  1. 把 app-server 的通知（流式文本、命令输出、审批请求、token 用量）通过 SSE 推给浏览器
  2. 把浏览器操作（新建会话、发消息、停止、审批结果、会话管理）转成 JSON-RPC 请求
  3. 没配置 `CODEX_API_KEY` 时，自动从 `~/.zshrc` 读 `export CODEX_API_KEY=...` 传给它
  4. 子进程崩溃后按指数退避自动重启；SSE 断线重连后前端会重新同步会话状态和待审批请求
- Go 侧模块：`cmd/cdx`（CLI/守护进程）、`internal/appserver`（JSONL 协议客户端）、
  `internal/web`（HTTP/SSE/安全/文件与工作区）、`internal/version`
- 前端是纯静态文件，没有构建步骤：`public/index.html`、`style.css`、`app.js`，加上纯函数模块
  `md.js`（Markdown/diff/ANSI）、`changes.js`（变更汇总）、`permissions.js`（权限预设）、
  `sse-worker.js`（多标签共享一条 SSE）
- 访问令牌每次启动随机生成；API 请求校验 `X-Auth-Token`、会话 Cookie，并校验 Host / Origin / `X-Codex-Web` 头

## 安全模型

这是本机单用户工具，但仍然做了几层防护：

- 只绑定 `127.0.0.1`，默认随机 token；token 只用于换取 7 天有效的 HttpOnly Cookie，文档页会 302 清洗地址栏
- 所有 `/api/*` 需要认证；写操作要求 `Content-Type: application/json`、同源 Origin 和 `X-Codex-Web: 1`（挡住跨站表单/CSRF）
- 校验 Host 必须是 `127.0.0.1/localhost/[::1]` + 当前端口（挡住 DNS rebinding）
- 响应带 CSP、`X-Frame-Options: DENY`、`nosniff`、`Referrer-Policy: no-referrer`
- `/api/rpc` 只允许白名单里的 app-server 方法
- 审批决定落审计日志；「完全放行」需确认且重启后不保留

### 挂载在子路径 / dsh-auth

前端已支持任意路径前缀，例如 `https://dsh.yujinping.top/yujinping/codex/`。Codex 仍只监听 `127.0.0.1:5299`，由 dsh-auth 做登录和反向代理：

```bash
dsh-auth user instance add yujinping codex \
  -name Codex -port 5299 \
  -dsh-home /var/lib/codex \
  -token-log /var/lib/codex/.codex-web/dsh-token.log
systemctl restart dsh-auth
```

Codex 侧需要两个环境变量（systemd 或启动脚本）：

```ini
Environment=CDX_REQUIRE_AUTH=1
Environment=CDX_DSH_TOKEN_LOG=/var/lib/codex/.codex-web/dsh-token.log
```

`CDX_REQUIRE_AUTH=1` 让未登录的页面导航返回 401，dsh-auth 会用实例的启动令牌 302 到 `?token=…`；Codex 换取自己的 HttpOnly Cookie 后用相对地址 `./` 回跳，路径前缀不会丢。之后浏览器同时持有 dsh-auth 的 `dsh_portal_session` 和 Codex 的 `codex_web_session`，SSE 与审批都正常。

## 环境变量

| 变量 | 作用 |
| --- | --- |
| `CDX_PORT` / `PORT` | 起始端口，默认 5299，占用时自动往后试 |
| `CDX_BIND` / `CODEX_WEB_HOST` | 绑定地址，默认 `127.0.0.1`（不建议改） |
| `CDX_STATE_DIR` / `CODEX_WEB_STATE_DIR` | 状态目录，默认 `~/.codex-web` |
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

## 开发与测试

```bash
go vet ./...
go test ./...   # 安全、CSRF、Cookie、Host/Origin、RPC 白名单、审批闭环、工作区、上传、SSE 首帧
```

测试会用临时目录里的假 `codex app-server`（Python 脚本）跑完整 HTTP 流程，不需要真实模型。

Git 仓库从 0.2.1 基线起步，提交按 `feat/fix/perf/docs` 分组，便于回溯。
当前 `master` 就是 Go 重写版；旧 Node 实现已从工作树移除，但仍保留在 git 历史里，需要时可以从历史中取回。

## 已知限制

- 单用户、单 app-server 子进程；多标签页共享同一个会话进程，仍不建议两个标签同时操作同一会话
- 只做了中文界面，没有 i18n；浅色主题已支持，但没有独立的主题编辑器
- MCP elicitation 只支持拒绝/取消，复杂的表单请求建议到 CLI 里处理
- 历史一次最多加载 3000 个 turn（30 页 × 100），足够日常使用
- Linux 下自动打开浏览器依赖 `xdg-open`；Windows 通过 WSL2 使用，见 [docs/wsl.md](docs/wsl.md)

## 设计来源

配色、圆角、阴影与字体栈参考 [microsoft/FreeHand](https://github.com/microsoft/FreeHand) 的 Web 主题
（MIT License）。只沿用设计语言与 token 取值，未拷贝其前端代码；深色映射写在 `public/style.css` 顶部注释里。

右栏代码高亮使用 [CodeMirror 5](https://codemirror.net/5/)（MIT License），源码与许可证随二进制内嵌在
`public/vendor/codemirror/`，不依赖 CDN，离线也能用。

## 目录

```
codex-web/
├── cmd/cdx/main.go         # CLI：start / stop / restart / status / run，守护进程与状态文件
├── internal/appserver/     # codex app-server JSONL 客户端：RPC、通知、审批、重启
├── internal/web/           # HTTP/SSE、安全校验、文件/工作区、上传、审计
├── internal/version/       # 版本号（可用 -ldflags 覆盖）
├── assets.go               # go:embed public/
├── install.sh              # 一键安装（curl | bash）
├── docs/wsl.md             # Windows / WSL2 使用说明
├── public/
│   ├── index.html
│   ├── style.css
│   ├── app.js              # 前端状态 / SSE / 渲染 / 审批 / 会话管理
│   ├── md.js               # Markdown / diff / ANSI 纯函数渲染器
│   ├── filecm.js           # 右栏代码预览：按需加载本地 CodeMirror 5
│   ├── vendor/codemirror/  # CodeMirror 5.65.16（MIT），仅内嵌所用语言 mode
│   ├── changes.js          # 会话文件变更汇总（纯函数）
│   ├── permissions.js      # 权限三档预设与 sandbox/approval 映射
│   └── sse-worker.js       # 多标签共享一条 EventSource
├── go.mod
├── CHANGELOG.md
└── README.md
```
