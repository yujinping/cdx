# README 视觉重构：从说明书改成项目官网式首页

> 状态：**已批准 · 已实现** · 2026-12-12
> 范围：`README.md`、`docs/**`、`docs/assets/readme/**`；不改产品代码与安装逻辑
> 用户原话：「当前项目缺少 github 上类似官网一样的 README.md 图文结合，而不是干巴巴的文字描述」

**一句话：** 把现在 406 行、1706 词、零截图的文字说明书，重构为「首屏品牌 + 真实界面截图 + 功能卡片 + 快速开始 + 架构图」的 GitHub 项目首页；完整操作手册迁到 `docs/`，README 只保留决策所需信息。

---

## 0. 现状

| 项目 | 现状 |
| --- | --- |
| README 体量 | 406 行 / 约 1.7k 英文词，连续长段落为主 |
| 图片 | 只有 `public/` 里的 4 个应用图标，README 无任何截图或示意图 |
| 首屏 | 标题后立刻是 7 行项目背景，再进入一长串功能罗列 |
| 信息组织 | 安装、用法、安全、FAQ、开发、目录全部堆在同一页，手机阅读很长 |
| 视觉资产 | 无品牌 wordmark、无 hero、无界面截图、无架构图 |

产品本身界面完成度已经足够撑起截图：三栏工作台、文件树 / 变更面板、审批卡片、多智能体团队卡片、PWA、深色 / 浅色主题。

## 1. 目标 / 非目标

**目标**

1. GitHub 首屏 5 秒内说清：这是什么、给谁用、为什么值得装、怎么装。
2. 至少 4 张**真实 UI 截图**，覆盖主对话、右侧文件面板、审批、团队 / 移动端；配上短说明，而不是装饰性图片。
3. 增加一张架构图和一组功能卡片，形成「官网首页」的扫描节奏。
4. README 压到约 120–160 行；完整用法、安全、FAQ、开发说明迁移到 `docs/`，原信息不丢。
5. 所有截图使用合成演示数据，绝不出现真实会话、邮箱、令牌、私有路径或 API Key。
6. 继续保持中文，安装命令、版本、平台支持、许可证等事实与当前实现一致。

**非目标**

- 不改 Go / 前端产品代码，不改 `install.sh`、Release 流程或二进制行为。
- 不新增英文 README、不接 VitePress / Docusaurus 等文档站。
- 不做视频、GIF 或需要外部 CDN 的交互式演示。
- 不夸大能力：不写「替代官方桌面版」「跨平台原生」等超出实际范围的文案。
- 不为了截图改动 UI 布局；截图必须反映用户真实会看到的界面。

## 2. 方案比较

### 方案 A：真实截图 + 官网式首屏 + 长文拆分（推荐）

- 首屏用 wordmark + 一句话定位 + 3 个 CTA + 一张 16:10 主界面截图。
- 中部 4–6 张真实截图 / 功能卡片，底部快速开始、架构、安全、文档索引。
- 现 README 的详细操作拆到 `docs/usage.md`、`docs/operations.md`、`docs/security.md`、`docs/development.md`、`docs/faq.md`。
- 优点：可信、可直接用于 GitHub / 分享；维护成本低；不引入前端依赖。
- 代价：需要一次性制作并脱敏截图；README 会有多处站内链接。

### 方案 B：纯 SVG 手绘界面示意

- 用 SVG 画浏览器窗口和功能示意，不截真实界面。
- 优点：完全可控、体积小、不会泄露数据。
- 缺点：像宣传稿，不像真实产品；用户无法提前判断界面质感；后续 UI 改了图也不会过期提醒。

### 方案 C：只往现 README 插几张图

- 保留 406 行结构，在功能段落间插入截图。
- 优点：改动最小。
- 缺点：首屏仍然干、长文仍然难扫，无法达到「官网一样」的目标。

**结论：采用 A。** B 只作为架构图 / 小图标的补充形式，不替代真实截图；C 不解决根本问题。

## 3. README 信息架构

```text
┌──────────────────────────────────────────────────────┐
│  ◈ Codex Web                          [MIT] [Go]     │
│                                                      │
│         把 Codex CLI 装进浏览器                       │
│    本地网页工作台：聊天、跑命令、看 diff、审批         │
│                                                      │
│      [ 一键安装 ]   [ 查看功能 ]   [ 快速开始 ]       │
│                                                      │
│   ┌──────────────────────────────────────────────┐   │
│   │           真实主界面截图（hero）              │   │
│   └──────────────────────────────────────────────┘   │
└──────────────────────────────────────────────────────┘

  为什么是 cdx        三个短点：本地 / 真实 Codex 会话 / 单二进制

  一眼看懂           2×2 截图：对话与过程折叠 / 右侧文件面板 /
                     审批卡片 / 多智能体团队

  功能亮点           6–8 个卡片，每卡 1 图标 + 1 标题 + 1–2 行

  快速开始           安装命令 + start/status + 前置条件 + 平台表

  工作方式           浏览器 → cdx → app-server → 模型 架构图

  安全与边界         4 条要点，详情链接

  文档               用法 / WSL / 安全 / 开发 / FAQ / CHANGELOG

  设计来源与许可     保留 FreeHand、CodeMirror、MIT 声明
```

### 3.1 首屏细节

- 顶部不放巨大 logo 图；用 `◈ Codex Web` 文本 wordmark 加一行小字 `Codex CLI · local web GUI`，避免 GitHub 暗色 / 浅色下位图发灰。
- 徽章只保留 4 个：Release 版本（shields.io 动态）、平台 `macOS · Linux · WSL2`、`Go 1.21+`、`MIT`。不堆十几个徽章。
- 标题固定为「把 Codex CLI 装进浏览器」；副标题说明「本地网页工作台，会话仍存在 `~/.codex`」。
- 三个 CTA 用 GitHub 链接语法：
  - `一键安装` → `#一键安装`
  - `功能截图` → `#一眼看懂`
  - `快速开始` → `#快速开始`
- hero 截图使用 `docs/assets/readme/hero-workbench.webp`，桌面深色主题，1440×900，展示完整三栏和一段有代表性的对话。
- 首屏文字控制在 25 行以内；更长的背景说明移到「为什么是 cdx」。

### 3.2 截图清单

| 文件 | 内容 | 视口 / 主题 | 用途 |
| --- | --- | --- | --- |
| `hero-workbench.webp` | 三栏主界面：会话列表、对话与过程折叠、右侧文件预览 | 1440×900 深色 | 首屏 hero |
| `chat-process.webp` | 桌面端对话：折叠过程、最终答复、输入区 | 1440×900 深色 | 「过程折叠」 |
| `chat-approval.webp` | 命令审批卡片，含风险标签与会话归属 | 1440×900 深色 | 「审批可控」 |
| `file-panel.webp` | 文件树 + Markdown/代码预览 + 打开方式菜单 | 1440×900 深色 | 「右侧面板」 |
| `team-agents.webp` | 多智能体「团队」块与子智能体 tab | 1440×900 深色 | 「多智能体」 |
| `mobile-pwa.webp` | 手机宽度下的对话 / 侧栏抽屉 | 390×844 浅色或深色 | 「手机 / PWA」 |
| `architecture.svg` | 浏览器 → cdx → codex app-server → 模型 | 矢量 | 「工作方式」 |

- 截图统一用无浏览器地址栏的页面内容，不出现本机用户名、真实 token、邮箱、私有仓库路径。
- 截图内演示工作区固定为 `/Users/demo/weather-dashboard` 或 `~/projects/weather-dashboard`，会话标题、模型名、金额均为演示数据。
- 桌面截图输出 WebP（质量 88–92），单张控制在 300KB 内；手机截图可 PNG。
- 截图下方加一句说明；图片使用固定 `width`，避免 GitHub 上过大：
  - hero：`<img src="..." width="100%" alt="...">`
  - 2×2 截图：`<img src="..." width="49%" alt="...">`
- 所有图片必须有中文 `alt`，不能只写「截图」。

### 3.3 功能卡片

首屏之后用 8 个卡片，按用户价值排序，不按实现模块排序：

1. **真实 Codex 会话**：共用 `~/.codex`，可与 CLI `codex resume` 互相接续。
2. **过程默认折叠**：思考、命令、工具、子智能体合并成一行，最终答复始终完整。
3. **右侧文件与变更**：文件树、Markdown / 代码预览、Git diff，不必离开对话。
4. **审批不失控**：高风险命令标记、允许一次 / 本会话 / 拒绝，审计落盘。
5. **多智能体可见**：团队块、子智能体 tab、派生 / 等待 / 中断状态。
6. **本地优先安全**：只听 `127.0.0.1`、随机令牌、HttpOnly Cookie、Host/Origin 校验。
7. **单二进制**：`start / stop / restart / status` 全在一个 Go 二进制里。
8. **手机与 PWA**：窄屏抽屉、图片粘贴、安装为桌面应用。

卡片图标复用现有内联 SVG 风格（24 viewBox、1.7 描边），不引入图标库，也不用 emoji（不同平台风格不一致）。实现时做 8 个小型 SVG 图标，放在 `docs/assets/readme/icons/`，每张功能卡一个。

### 3.4 快速开始

保留最小三步，不把完整排障塞回首屏：

```bash
# 1. 安装 Codex CLI 并确认可用
codex --version && codex exec "你好"

# 2. 安装 cdx
curl -fsSL https://raw.githubusercontent.com/yujinping/cdx/master/install.sh | bash

# 3. 启动
cdx start
```

后面接平台支持表和「前置条件 / 编译 / 常见问题」链接。所有命令与当前 README 完全一致。

### 3.5 文档拆分

| 新文件 | 承接现 README 内容 |
| --- | --- |
| `docs/usage.md` | 对话、模型与权限、编辑与文件跳转、右侧面板、Git 分支、侧栏、主题、多标签、PWA、图片、会话管理、优化、审批、输出、快捷键 |
| `docs/operations.md` | 编译与启动、状态文件、Windows/WSL2 摘要、环境变量、数据位置、常见问题、已知限制 |
| `docs/security.md` | 安全模型、子路径 / dsh-auth、审计与权限说明 |
| `docs/development.md` | 开发与测试、目录结构、设计来源与第三方许可 |
| `docs/faq.md` | 常见问题；若 `operations.md` 已很长再拆，否则合并进 operations |
| `docs/wsl.md` | 保留原文件，补一个返回 README 的链接即可 |

拆分原则：

- 原文事实不改写，只做标题层级、段落与表格整理；命令、路径、环境变量逐字保留。
- 每个 docs 页顶部加一行「返回 README」。
- README 的文档索引用表格，不重复正文。
- 不删除「已知限制」「安全模型」「设计来源」，它们影响用户决策，README 保留摘要 + 链接。

## 4. 截图生产方式

**原则：真实 UI + 合成数据。**

1. 用当前 `cdx` 构建启动一个隔离实例：`CDX_STATE_DIR=/tmp/cdx-readme-state`、独立端口、独立演示工作区。
2. 通过仓库现有 fake app-server 测试脚本扩展一个演示 fixture，返回固定的会话、轮次、工具调用、审批和团队数据；不连接真实模型、不读取 `~/.codex`。
3. 用本机 Chrome 以 1440×900 / 390×844 无头截图；需要打开右栏、审批、团队 tab 的，使用 Chrome DevTools Protocol 或临时 Playwright 脚本交互后截图。
4. 生成后逐张检查：无邮箱、无 token、无真实用户名、无私有路径、无 API Key、无未公开项目名。
5. 只提交最终图片和 `docs/assets/readme/SOURCES.md`（记录截图日期、版本、视口、主题、演示数据说明、脱敏检查项）；截图脚本与 fake fixture 可留在 `.superpowers/` 或临时目录，不进入产品依赖。
6. 若某些状态难以真实复现，才允许用同风格 SVG 示意图替代，并在 `SOURCES.md` 标注「示意图」，不得伪装成截图。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `README.md` | 重写为官网式首页，约 120–160 行；保留安装、启动、平台、架构、安全摘要、文档索引、许可 |
| `docs/usage.md` | 新增：现 README「用法」全量迁移并整理 |
| `docs/operations.md` | 新增：编译启动、状态文件、环境变量、数据位置、FAQ、限制 |
| `docs/security.md` | 新增：安全模型与 dsh-auth / 子路径部署 |
| `docs/development.md` | 新增：开发测试、目录结构、设计来源 |
| `docs/assets/readme/hero-workbench.webp` | 新增：首屏主截图 |
| `docs/assets/readme/chat-process.webp` | 新增：对话与过程折叠截图 |
| `docs/assets/readme/chat-approval.webp` | 新增：审批截图 |
| `docs/assets/readme/file-panel.webp` | 新增：右侧面板截图 |
| `docs/assets/readme/team-agents.webp` | 新增：多智能体截图 |
| `docs/assets/readme/mobile-pwa.webp` | 新增：手机 / PWA 截图 |
| `docs/assets/readme/architecture.svg` | 新增：架构图 |
| `docs/assets/readme/icons/*.svg` | 新增：8 个功能卡片图标 |
| `docs/assets/readme/SOURCES.md` | 新增：截图来源、版本、视口、脱敏清单 |

不修改：`AGENTS.md`、`go.mod`、`go.sum`、`CHANGELOG.md`、`RELEASE_NOTES.md`、`internal/version/version.go`、`.github/**`、`public/**`、`cmd/**`、`internal/**`、`install.sh`。

## 6. 验收标准

1. README 首屏（约 900px 高）内同时出现：项目名、一句话定位、安装 CTA、至少一张主截图。
2. README 含 ≥4 张真实界面截图，均有中文 `alt` 与一句说明；图片路径均为相对路径，GitHub 可直接渲染。
3. README 含架构图、功能卡片、平台支持表、快速开始三步命令、文档索引。
4. README 行数 ≤ 180 行；任一连续文字段落 ≤ 8 行；不出现大段重复功能清单。
5. 原 README 的安装、命令、环境变量、路径、安全说明、限制、许可信息在 `docs/` 中可检索到，无事实丢失。
6. 所有截图不含真实邮箱、用户名、token、API Key、私有仓库路径或未公开项目名；`SOURCES.md` 勾选脱敏项。
7. 图片总大小 ≤ 2.5MB；单张 ≤ 500KB；hero 在 1280px 宽 GitHub 布局下清晰、不模糊。
8. README 与 docs 内所有相对链接、锚点有效；`curl` 安装命令、`cdx start/status` 命令与现版本一致。
9. 不改产品代码；`go test ./...`、`go vet ./...`、`node --test public/*.test.mjs` 仍通过（仅回归验证）。
10. 用 GitHub 暗色 / 浅色两种主题预览，图片与文字都可读；首屏不依赖外部图片服务（徽章除外）。

## 7. 我自己定的点（不认同可推翻）

1. **真实截图优先**：这是开发者工具，界面质感就是卖点；纯 SVG 示意图说服力不够。
2. **README 控制在 180 行内**：官网式首页要能扫完；长文不是删掉，而是迁到 `docs/`。
3. **保留中文**：现有用户与文档都是中文，暂不做英文版。
4. **徽章只留 4 个**：版本、平台、Go、MIT；徽章墙会显得像模板项目。
5. **功能卡片用 SVG 线条图标而不是 emoji**：避免 macOS / Windows / GitHub 渲染差异。
6. **截图用合成数据而不是真实会话**：隐私优先；真实 UI + 假数据已经足够可信。
7. **不新增前端构建链**：README 图片是静态资产，截图脚本不进入运行时和 npm 依赖。
8. **不改 `public/` 图标**：应用图标已有品牌色，README 只在必要时引用 `public/icon-192.png`。

## 8. 执行顺序（批准后）

1. 先搭隔离演示实例与合成会话，产出 5 张截图和架构图。
2. 按本 spec 重写 README 骨架，接入图片与 CTA。
3. 拆出 `docs/usage.md`、`docs/operations.md`、`docs/security.md`、`docs/development.md`，逐段核对事实。
4. 检查链接、锚点、图片大小与 GitHub 渲染；跑回归测试。
5. 提交前用 `git diff --stat` 确认没有误改产品文件；把截图来源写入 `SOURCES.md`。

## 9. 待确认

批准本 spec 即可按方案 A 执行。若更希望「不拆 docs、只改 README 插图」或「全部用 SVG 示意图」，请在批准时直接说明；否则默认按上面的文件级改动执行。

## 10. 验收记录（2026-12-12）

- README 从 406 行压缩到 143 行，含首屏定位、4 个徽章、3 个 CTA、hero、2×2 截图、手机 / PWA 段、8 张功能卡、快速开始、平台表、架构图、安全摘要和文档索引。
- 6 张真实界面截图已放入 `docs/assets/readme/`：`hero-workbench.webp`、`chat-process.webp`、`chat-approval.webp`、`file-panel.webp`、`team-agents.webp`、`mobile-pwa.webp`；单张 35–68KB，均小于 500KB。
- `architecture.svg`、8 个功能图标、`SOURCES.md`（截图日期 / 版本 / 视口 / 合成数据 / 脱敏清单）已完成。
- 原 README 的用法、安装、状态文件、环境变量、WSL2、安全、FAQ、限制、开发与目录说明已迁移到 `docs/usage.md`、`docs/operations.md`、`docs/security.md`、`docs/development.md`；`docs/wsl.md` 增加返回 README 链接。
- `node --test docs/readme.test.mjs` 通过；截图与文档相对链接、图片体积、alt、安装命令、`cdx start`、SOURCES 隐私说明均有断言覆盖。
- 未修改产品代码、`AGENTS.md`、`go.mod`、`go.sum`、`CHANGELOG.md`、`RELEASE_NOTES.md`、`internal/version/version.go`、`.github/**`、`public/**`、`cmd/**`、`internal/**` 或 `install.sh`。
