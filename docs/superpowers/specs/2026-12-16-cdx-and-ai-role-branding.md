# 产品展示名改为 CDX，会话助手标签改为 AI

> 状态：已批准并实现
> 范围：当前产品展示名与会话消息角色标签；不改 Codex CLI、app-server、配置和安全标识。

## 1. 目标

界面上当前以 **Codex Web** 展示的产品名统一改成全大写 **CDX**。会话区里助手消息上方的角色标签当前显示为 `CODEX`，改成 `AI`；用户消息仍显示 `YOU`，字号、颜色、位置、复制和编辑按钮行为不变。

这里改的是 cdx 自己的产品称呼和对话角色标签，不代表底层工具改名。页面仍连接本机的 Codex CLI / app-server，相关命令、配置目录和协议名称继续保留 `codex`。

## 2. 名称边界

### 改为 CDX

当前代码、页面和文档中把 cdx 本身称作 `Codex Web` 或使用其产品短名的展示文案改成 `CDX`，包括：

- 浏览器标题、启动遮罩、左栏品牌名、错误页标题、会话页动态标签页标题；
- PWA manifest 的完整名称和 `short_name`、启动时终端横幅；
- 传给 app-server 的客户端标题；
- README、WSL 文档、许可证署名、当前 SVG 图中的产品名、图片替代文本及维护者注释中的同一产品名。

`CDX` 在所有展示位置均保持大写，不写成 `Cdx` 或 `Code Web`。

### 不改

- `Codex` 单独出现且指真实工具、模型后端或 CLI 时保持原样，例如 `Codex CLI`、`codex app-server`、`codex login`、`CODEX_API_KEY`、`~/.codex` 和 Codex 配置说明。
- 协议和兼容标识保持不变，例如 `X-Codex-Web`、`codex-web` localStorage / BroadcastChannel 前缀、`~/.codex-web`、Cookie 名、环境变量和包名。
- 会话正文中的助手角色标签只把可见的 `Codex` 改为 `AI`。审批提示、状态提示、导出标题等普通句子里的 `Codex` 不因此改成 `AI`。
- 历史 `CHANGELOG.md`、旧规格和旧批次文档保留当时的产品名，不回写历史记录。
- 已发布截图中的旧品牌不通过代码替换处理；可以随下次截图更新，不在本任务重绘位图。

## 3. 实现落点

- `public/index.html`：静态标题、启动文案和左栏品牌名改为 `CDX`。
- `public/app.js`：错误页标题、动态 `document.title`、拒绝消息里的产品名改为 `CDX`；两类助手消息模板中的 `msg-role` 文案由 `Codex` 改为 `AI`，并更新对应注释和测试。
- `public/style.css`：继续使用现有 `text-transform: uppercase`，不新增仅为了显示 `AI` 的样式。
- `internal/web/server.go`：PWA manifest 的 `name` 与 `short_name`、终端启动横幅改为 `CDX`；description 中单独出现且指底层工具的 `Codex` 不改。
- `internal/appserver/client.go`：客户端展示标题改为 `CDX`，协议与字段不变。
- `cmd/cdx/main.go`：`--version` 括号中的产品名及面向用户的启动/停止/状态文案改为 `CDX`；命令名、环境变量和错误中的技术标识保持不变。
- 当前文档、许可证、SVG 与注释中的产品名改为 `CDX`；历史发布记录不改。
- 本规格及对应测试。

## 4. 验收标准

1. 页面标题、启动遮罩、左栏品牌、错误页、动态标签页标题、PWA 完整名称与短名称、终端启动横幅和 app-server 客户端标题都显示全大写 `CDX`，当前非历史文件中不再把 cdx 产品写成 `Codex Web` 或 `Code Web`。
2. 普通助手消息和带最终回答/思考过程的助手消息，其消息角色在 DOM 中为 `AI`，经 CSS 大写后仍显示 `AI`；用户消息继续为 `You` / `YOU`。两类消息的复制按钮及布局不变。
3. 搜索 `msg-role` 不会再出现助手标签 `Codex`；但 `Codex CLI`、`codex login`、`CODEX_API_KEY`、`~/.codex`、`X-Codex-Web`、`codex-web` 等技术名称和标识保持原值。
4. 更新并运行前端与文档测试、`node --test public/*.test.mjs`、`go test ./...`、`go vet ./...` 和 `go build ./cmd/cdx`；现有功能与历史数据兼容性不受影响。

## 5. 验收记录

- `node --test public/branding.test.mjs public/msgactions.test.mjs docs/readme.test.mjs`：6 项通过。
- `node --test public/*.test.mjs`：379 项通过。
- `go test ./internal/web -run '^TestManifest$'`：通过。
- `go vet ./...`、`go test ./...`：通过。
- `go build -o cdx ./cmd/cdx`：通过；`./cdx --version` 输出 `cdx 0.16.8 (CDX)`。
- 当前非历史源码与文档检索 `Codex Web|Code Web` 无遗留；技术标识 `codex-web`、`X-Codex-Web`、`CODEX_API_KEY` 等保持不变。
