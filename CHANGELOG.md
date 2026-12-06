# Changelog

## 0.2.1 — 2026-12-06

### 新增

- `cdx.sh` 管理脚本：`start` / `stop` / `restart` / `status`，后台启动、就绪后自动打开浏览器
- 运行状态集中到 `~/.codex-web/`（`cdx.pid`、`cdx.log`、`token`）

### 改进

- 访问令牌持久化到 `~/.codex-web/token`，会话密钥持久化到 `~/.codex-web/session-id`：
  `restart` 之后令牌、7 天 Cookie 都保持不变，浏览器刷新即可，不用重新登录
- README 启动与排障章节改为 `cdx.sh` 用法
## 0.2.0 — 2026-12-06

### 修复

- 切换/新建会话不再丢失待审批请求；审批按会话分组，多个请求会同时列出
- 审批按卡片 ID 精确回应，支持“拒绝”不支持的请求，不再挂死回合
- SSE 重连后重新同步会话状态、待审批队列和分页历史，不再永久停在“思考中”
- 服务端重启导致令牌失效时直接提示重新打开，而不是无限重连
- `codex` 启动失败后正确清理子进程并指数退避重启
- ChatGPT 登录用户不再被误报“缺少 CODEX_API_KEY”
- 已有会话切换模型/强度/沙箱/审批后，下一条消息真正生效
- 兼容 app-server 0.174+：用 `thread/turns/list` 分页加载历史，`thread/resume` 使用 `excludeTurns`
- `CODEX_HOME` 不存在时自动创建
- 修复工作区路径未规范化导致的重复分组
- 修复 `X-Codex-Web`/Origin/Host 缺失时的安全问题
- 修复 Cookie 含畸形百分号编码时返回 500

### 新增

- 会话搜索、分页加载、归档视图、重命名、分叉、压缩上下文、删除、导出 Markdown、复制 resume 命令
- 工作区记住上次会话；点击工作区直接回到上次对话
- 图片粘贴/拖拽/选择上传，最多 6 张，10MB/张
- 回合运行中排队下一条消息，结束后自动发送
- 推理强度选择；模型支持时动态展示 `max` / `ultra`
- slash 命令：`/new`、`/stop`、`/compact`、`/model`、`/status`、`/export`、`/help`
- token 用量与上下文窗口、账号配额展示
- 后台会话运行中/未读标记，标题与 tab 状态提示
- 代码块/消息/命令卡片复制按钮
- ANSI 命令输出、带行号的 diff、表格/列表/引用等 Markdown 支持
- 审批风险标签（`rm -rf`、`sudo`、`curl | sh` 等）
- 审批审计日志 `~/.codex-web/audit.jsonl`
- CSP、Host/Origin 校验、CSRF 头、RPC 方法白名单、SSE 背压保护
- 移动端侧栏遮罩、焦点样式、`prefers-reduced-motion`、可访问性标签
- `package.json`、`LICENSE`、`CHANGELOG.md`、单元测试与假 app-server 集成测试

### 变更

- 版本号从 `0.1.0` 升到 `0.2.0`，界面显示实际版本
- 新对话默认目录改为 `$HOME`（可用 `CODEX_WEB_CWD` 覆盖），不再默认是项目自身
- `start.sh` 只负责环境检查，密钥读取统一由 `server.mjs` 完成
