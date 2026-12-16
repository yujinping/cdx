# v0.16.9 — 品牌统一为 CDX，助手标签改为 AI

## 改进

- **产品展示名统一为全大写 CDX**：浏览器标题、启动遮罩、左栏品牌名、错误页、会话页动态标签页标题、PWA 名称与短名称、终端启动横幅、app-server 客户端标题、CLI 版本与状态文案全部改为 `CDX`。
- **文档与资源同步**：README、WSL 文档、许可证署名、当前架构图中的产品名以及图片替代文本统一为 `CDX`。
- **会话角色标签改为 AI**：助手消息上方的角色标签由 `CODEX` 改为 `AI`；用户消息仍显示 `YOU`，字号、颜色、位置以及复制 / 编辑行为不变。
- **技术标识不变**：`Codex CLI`、`codex app-server`、`codex login`、`CODEX_API_KEY`、`~/.codex`、`X-Codex-Web`、`codex-web` 等底层工具名称、配置目录和兼容标识保持原样。

## 验证

- `node --test public/*.test.mjs`（379 项）、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 新增品牌展示与助手角色标签的回归测试；当前非历史源码与文档中不再残留旧产品名。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 服务器：替换 `/usr/local/bin/cdx` 后重启 `cdx.service`。
