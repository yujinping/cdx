# README 截图来源与脱敏记录

本目录图片均来自当前仓库的**真实前端界面**，通过隔离的演示实例和合成 Codex 会话生成；没有连接真实模型，也没有读取作者本人的 `~/.codex` 会话。

## 截图环境

| 项目 | 值 |
| --- | --- |
| 截图日期 | 2026-12-12 |
| cdx 版本 | 0.15.9 |
| app-server 演示版本 | `codex-cli 0.177.0`（fake fixture） |
| 浏览器 | 本机 Google Chrome，Playwright 无头截图 |
| 桌面视口 | 1440 × 900，深色主题 |
| 手机视口 | 390 × 844，DPR 2，浅色主题 |
| 演示工作区 | `/Users/demo/weather-dashboard`、`~/Projects/design-system`（合成） |

## 文件清单

| 文件 | 界面状态 |
| --- | --- |
| `hero-workbench.webp` | 三栏工作台：会话列表、对话与折叠过程、右侧代码预览 |
| `chat-process.webp` | 桌面端对话：折叠过程、最终答复与输入区 |
| `chat-approval.webp` | 命令审批卡片：高风险标签、命令、cwd、允许一次 / 始终允许 / 本会话 / 拒绝 |
| `file-panel.webp` | 右侧文件树、README 预览标签、「打开文件」子菜单 |
| `team-agents.webp` | 多智能体团队块、成员状态、派生任务与回报 |
| `mobile-pwa.webp` | 390px 手机布局：顶栏、对话、折叠过程、输入区 |

`architecture.svg` 为手绘矢量示意图，不是界面截图；`icons/*.svg` 为功能卡片使用的线条图标。

## 合成数据说明

- 会话标题、提问、回答、命令输出、团队子智能体与审批内容均为演示 fixture 生成。
- 审批示例命令为 `rm -rf ./dist && npm run build`，仅用于展示风险标签和审批按钮。
- 模型名、token 用量、缓存命中率、分支名与轮次数均为演示值。
- 截图时通过隔离的 `CDX_STATE_DIR` 与 `CODEX_HOME` 启动，未触碰真实会话库。

## 脱敏检查

- [x] 无真实邮箱、用户名、私有仓库路径或未公开项目名
- [x] 无真实 token、Cookie、API Key 或 `sk-` 密钥
- [x] 无浏览器地址栏、访问令牌 URL 或开发者工具
- [x] 路径统一为 `/Users/demo/...` 或 `~/Projects/...`
- [x] 会话与命令输出全部为合成内容
- [x] 图片已压缩为 WebP，单张小于 500KB，总量小于 2.5MB
