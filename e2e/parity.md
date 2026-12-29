# 等价矩阵（Web ⇄ Desktop）

依据：`docs/superpowers/specs/2026-12-29-kernel-modularization-and-viva-desktop.md` §9.1 / §9.3。

- **唯一 ID**：一条行为一个 ID（如 `CHAT-01`）。Stage 2 的 Desktop E2E（`desktop/e2e/`）用例按同名 ID 命名，
  Web 侧用例与本表一一对应。
- **Web 用例**：Stage 1 Web E2E 基线（`e2e/web/tests/*.spec.mjs`，Playwright + 真 `cdx` 守护进程 + 假 codex）。
  写法 `文件::标题` 与 Playwright 输出的用例标题一致。
- **Desktop 用例**：Stage 2 已落地，路径 `desktop/e2e/`（Viva headless，同一 ID 命名，`go test ./e2e -count=1`）。另有子进程线协议冒烟
  `desktop/e2e/headless_protocol_test.go::TestHeadlessProtocolSmoke`（`-tags vivahead` + `VIVA_HEADLESS=1`）。
- **级别**：`P0` = spec §9.3 起步集（必须先有自动化用例）；`P1` = 矩阵补充项。
- **状态**：全部 18 条 P0 在 Stage 1 基线即通过（D-01 / D-02 两个存量缺陷已修复并转为回归用例，见
  [`e2e/NOTES.md`](./NOTES.md)）。

## 1. 行为矩阵

| ID | docs/usage.md 出处 | Web 用例（文件::标题） | Desktop 用例（Stage 2） | 级别 |
| --- | --- | --- | --- | --- |
| CHAT-01 | §用法 › 对话（发送） | `e2e/web/tests/chat.spec.mjs::CHAT-01 新会话发送 → 流式回答 → 完成` | `desktop/e2e/chat_test.go::TestCHAT01` | P0 |
| CHAT-02 | §用法 › 对话（排队 / 停止）、§快捷键（`Cmd/Ctrl+.`） | `e2e/web/tests/chat.spec.mjs::CHAT-02 排队与停止（Cmd+.）` | `desktop/e2e/chat_test.go::TestCHAT02` | P0 |
| CHAT-03 | §用法 › 对话（@ 文件） | `e2e/web/tests/chat.spec.mjs::CHAT-03 @ 文件补全插入` | `desktop/e2e/chat_test.go::TestCHAT03` | P0 |
| CHAT-04 | §用法 › 编辑、文件跳转（消息编辑重发） | `e2e/web/tests/chat.spec.mjs::CHAT-04 编辑重发（分叉）` | `desktop/e2e/chat_test.go::TestCHAT04` | P0 |
| APPROVAL-01 | §用法 › 审批（允许一次 / 本会话允许 / 拒绝） | `e2e/web/tests/approval.spec.mjs::APPROVAL-01 审批卡片 → 允许一次` | `desktop/e2e/approval_test.go::TestAPPROVAL01` | P0 |
| APPROVAL-02 | §用法 › 审批（Esc 拒绝最靠前一条）、§快捷键（`Esc`） | `e2e/web/tests/approval.spec.mjs::APPROVAL-02 审批卡片 → 拒绝 / Esc 拒绝最靠前一条` | `desktop/e2e/approval_test.go::TestAPPROVAL02` | P0 |
| TABS-01 | §用法 › 右侧面板（标签栏：打开/关闭、相邻切换、中键） | `e2e/web/tests/files.spec.mjs::TABS-01 文件标签打开/关闭（相邻切换、中键）` | `desktop/e2e/panel_test.go::TestTABS01` | P0 |
| FILES-01 | §用法 › 右侧面板（文件树、预览、右键菜单、Shift+单击） | `e2e/web/tests/files.spec.mjs::FILES-01 文件树展开 + 预览 + 右键菜单` | `desktop/e2e/panel_test.go::TestFILES01` | P0 |
| CHANGES-01 | §用法 › 右侧面板（变更分组、改动标签、工作区/已暂存切换） | `e2e/web/tests/changes.spec.mjs::CHANGES-01 变更分组 + diff 标签 + 版本切换` | `desktop/e2e/panel_test.go::TestCHANGES01` | P0 |
| GIT-01 | §用法 › Git 分支（分支显示、会话开始后只读） | `e2e/web/tests/changes.spec.mjs::GIT-01 分支显示：新会话可选、会话开始后只读` | `desktop/e2e/git_test.go::TestGIT01` | P0 |
| GIT-02 | §用法 › Git 分支（新会话前切换本地分支） | `e2e/web/tests/changes.spec.mjs::GIT-02 分支切换（下拉选 feature）` | `desktop/e2e/git_test.go::TestGIT02` | P0 |
| SEARCH-01 | §用法 › 会话管理（会话内全文搜索）、§快捷键（`Cmd/Ctrl+F`） | `e2e/web/tests/search-switch.spec.mjs::SEARCH-01 会话内搜索跳转` | `desktop/e2e/search_switch_test.go::TestSEARCH01` | P0 |
| SWITCH-01 | §用法 › 会话管理（`Cmd/Ctrl+K` 快速切换浮层）、§快捷键 | `e2e/web/tests/search-switch.spec.mjs::SWITCH-01 Cmd+K 快速切换会话` | `desktop/e2e/search_switch_test.go::TestSWITCH01` | P0 |
| SETTINGS-01 | §用法 › 优化（常规 Tab 开关，`settings.json` 持久化） | `e2e/web/tests/settings-theme.spec.mjs::SETTINGS-01 设置开关持久化（服务端 settings.json）` | `desktop/e2e/settings_theme_test.go::TestSETTINGS01` | P0 |
| THEME-01 | §用法 › 主题与多标签（深/浅切换并持久化） | `e2e/web/tests/settings-theme.spec.mjs::THEME-01 深浅切换并持久化` | `desktop/e2e/settings_theme_test.go::TestTHEME01` | P0 |
| IMG-01 | §用法 › 图片（粘贴/拖入附件、去重、`localImage` 发送） | `e2e/web/tests/settings-theme.spec.mjs::IMG-01 粘贴/拖入图片附件` | `desktop/e2e/image_test.go::TestIMG01` | P0 |
| ERR-01 | §用法 › 会话管理（主区域错误条 + 重试） | `e2e/web/tests/chat.spec.mjs::ERR-01 错误条 + 重试` | `desktop/e2e/chat_test.go::TestERR01` | P0 |
| DIAG-01 | §用法 › 会话管理（`cdxDiag()` 与 `GET /api/diag`） | `e2e/web/tests/chat.spec.mjs::DIAG-01 诊断` | `desktop/e2e/chat_test.go::TestDIAG01` | P0 |

> Stage 1 Web 基线：18 条用例全部通过（`bash e2e/run-web.sh`，约 49s）。
> `e2e/NOTES.md` 记录 E2E 装置与已修复缺陷 D-01 / D-02 的证据。

## 2. spec §7.4 功能组覆盖（18 组）

§7.4 的 18 个功能域必须全部落到矩阵。下表的「Web 基线」列：
已覆盖的列 ID；**Stage 1 Web 基线未覆盖的部分统一标 `未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补）`**，
不计入 18 条 P0 用例，也不在 Desktop E2E 里假装覆盖。

| # | §7.4 功能域 | docs/usage.md 出处 | 对应矩阵 ID | Web 基线（Stage 1） |
| --- | --- | --- | --- | --- |
| 1 | 对话 | §用法 › 对话 | CHAT-01、CHAT-02、CHAT-03、CHAT-04 | 部分：已覆盖发送/流式、排队与停止、@ 补全、编辑重发；工作区管理、引用气泡、输入框右键、文件链接、技能补全、步骤条、过程折叠 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 2 | 模型与权限 | §用法 › 模型与权限 | — | 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 3 | 编辑与跳转 | §用法 › 编辑、文件跳转 | CHAT-04 | 部分：已覆盖编辑重发；`path:line` 链接跳转与高亮 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 4 | 右侧面板·文件树 | §用法 › 右侧面板（文件） | FILES-01、SETTINGS-01 | 部分：已覆盖懒加载、预览、右键菜单、Shift+单击、`.gitignore` 开关持久化；工作区切换刷新 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 5 | 右侧面板·变更 | §用法 › 右侧面板（变更） | CHANGES-01、SETTINGS-01 | 部分：已覆盖分组、增删行数、改动标签、版本切换、开关持久化；重命名原路径、二进制提示、非 Git 回退 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 6 | 文件预览 | §用法 › 右侧面板（文件预览） | FILES-01 | 部分：已覆盖 Markdown 预览/源码切换与普通文件预览；行号、语法高亮、图片缩放/平移、大文件降级、选区添加引用 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 7 | 标签栏 | §用法 › 右侧面板（标签与工具栏） | TABS-01 | 部分：已覆盖固定标签、相邻切换、中键关闭；右键菜单、刷新、铺满（Esc）、拖动调宽/双击恢复 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 8 | Git 分支 | §用法 › Git 分支 | GIT-01、GIT-02 | 部分：已覆盖分支显示与切换；AI 自行切换后回合结束刷新 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 9 | 侧栏 | §用法 › 左下角与侧栏 | — | 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 10 | 主题 | §用法 › 主题与多标签 | THEME-01 | 已覆盖深浅切换与持久化 |
| 11 | 图片 | §用法 › 图片 | IMG-01 | 部分：已覆盖粘贴/拖入、去重、附件随消息发出；图片放大预览 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 12 | 会话管理 | §用法 › 会话管理 | SEARCH-01、SWITCH-01 | 部分：已覆盖会话内搜索、Cmd+K 快速切换；搜索/视图选项、无限滚动、Alt+↑/↓、行菜单、未读/运行中、自动标题 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 13 | 用量与优化 | §用法 › 优化 | SETTINGS-01 | 部分：已覆盖设置开关持久化；用量胶囊、花费显示、配置体检与一键写入、价格覆盖 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 14 | 审批 | §用法 › 审批 | APPROVAL-01、APPROVAL-02 | 部分：已覆盖允许/拒绝/Esc；多条并列、高风险标注、始终允许、取消回合、审计 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 15 | 输出 | §用法 › 输出 | — | 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 16 | 快捷键 | §用法 › 快捷键 | CHAT-02、SEARCH-01、SWITCH-01 | 部分：已覆盖 `Cmd+.`、`Cmd+F`、`Cmd+K`；`Cmd+N`、`Alt+↑/↓`、`Cmd+Enter`、`Esc` 完整语义 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 17 | 错误与重连 | §用法 › 会话管理（错误条）、§用法 › 左下角与侧栏（连接状态） | ERR-01 | 部分：已覆盖错误条+重试；断线提示与重连、toast 边界 未覆盖（P1 缺口：Stage 1 Web 基线未覆盖，归 UAT 或后续补） |
| 18 | 诊断 | §用法 › 会话管理（内存与性能观察） | DIAG-01 | 已覆盖 `cdxDiag()` 与 `GET /api/diag` |

## 3. 只能 UAT 的部分（不进 E2E）

按 spec §9.3：中文输入法、真实窗口管理（最小化/全屏/多屏/窗口状态恢复）、系统通知、Dock 徽标、
真实 GPU 渲染观感、真实 codex 模型的回答质量 —— 归 `docs/uat.md`，不进入本矩阵的自动化用例。
