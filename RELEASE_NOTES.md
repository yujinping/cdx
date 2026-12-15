# v0.15.19 — 约定文件图标与 md2x 高度抖动修复

这一版让仓库约定文件在文件树中更容易辨认，并修复 Safari / WebKit 右栏预览 Markdown 时反复出现白色间隙和高度抖动的问题。

## 新功能

- **约定文件图标**：`AGENTS.md`、`CLAUDE.md`、`GEMINI.md`、README、LICENSE、CHANGELOG、CONTRIBUTING、SECURITY、CODE_OF_CONDUCT 和 CODEOWNERS 会按用途显示专属图标。
- **严格白名单**：支持常见文档扩展名和多语言 README，也支持大小写混写；`README.js`、`license-parser.go` 等相似名称仍使用原有文件类型图标。

## 修复

- **md2x 预览不再抖动**：WebKit 中原生纵向滚动条会占用 12px 宽度，触发表格、代码块和 Mermaid 重新换行，高度变化又让滚动条消失，形成反复循环。
- iframe 不再创建自己的纵向滚动条，而是按全文高度展开，由 cdx 右栏负责纵向滚动；内容块自身的横向滚动保持可用。
- 亮色、暗色、旧版 md2x 和缓存命中采用相同处理，不修改 md2x 上游或 iframe 高度协议。

## 验证

- `node --test public/*.test.mjs` 240 通过；`go test ./...`、`go vet ./...`、`go build ./...` 通过。
- 真实文档在 `WKWebView` 中由持续交替高度恢复稳定；Chrome 冒烟确认整篇文档仍可由右栏正常滚动。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 服务器：替换 `/usr/local/bin/cdx` 后执行 `systemctl restart cdx`。
