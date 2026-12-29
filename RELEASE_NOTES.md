# v0.16.18

## 新增

- **公共内核 `internal/kernel`**：Store、git、文件预览与渲染、会话搜索与变更、用量与花费体检、技能、诊断、系统集成、审批与事件总线全部收口成进程内 Go 库；`internal/web` 变成薄 HTTP 适配器，`api/` 提供 Web 与桌面共享的 wire DTO 与 golden 契约测试。
- **Viva 原生桌面应用（完整重写）**：`cdx-desktop` 用 [Viva](https://github.com/vivaui/viva) 自绘界面（无 WebView），与 Web UI 共用同一个 `cdx` 守护进程，完整等价 Web UI 的 18 组功能：会话区（Markdown / 代码高亮 / diff 卡片 / 过程折叠）、输入框（@ 文件补全、/ 技能、排队与停止、权限、分支、图片附件、用量胶囊）、右侧面板（文件树懒加载、变更分组与版本切换、预览、拖宽）、浮层（设置、审批、会话内搜索、Cmd+K 快速切换、图片预览、诊断、右键菜单）、侧栏（工作区树、会话列表、搜索、视图选项、无限滚动、胶囊收起与双击恢复宽度、连接/登录/配额徽章）。
- **桌面 OS 集成**：单实例、原生菜单、窗口位置尺寸记忆、Dock 未读徽标、系统通知、剪贴板图片与文件拖入。
- **界面自动化测试体系**：Web E2E（Playwright，18 个 P0 用例）、Desktop E2E（Viva headless，用例与 Web 一一对应）、等价矩阵 `e2e/parity.md` 与发版前人工验收清单 `docs/uat.md`。

## 修复

- 审批应答请求体包裹 `result` 字段，与 app-server 契约一致。
- 切换分支时 `cwd` 改走 query 参数。

## 验证

- 根模块：`node --test public/*.test.mjs`（499 项）、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 桌面模块：`cd desktop && go vet ./... && go test ./...`、`go tool viva vet` 通过（含 `desktop/e2e`）。
- Web E2E：`bash e2e/run-web.sh` 18/18 通过。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）；静态资源带内容哈希 ETag，升级后自动拿到新版本，无需清缓存。
- 服务器：替换 `/usr/local/bin/cdx` 后重启 `cdx` 进程。
- 桌面应用：直接下载 `cdx-desktop.dmg` 拖进「应用程序」（ad-hoc 签名未公证，首次打开请右键 → 打开，或 `xattr -dr com.apple.quarantine /Applications/cdx-desktop.app`）。
