# v0.16.19

桌面端（Viva）界面按 Web 版逐屏对齐的修正版；Web 与内核行为无变化。

## 修复（桌面端 UI 对齐 Web）

- **右栏与顶栏对齐**：右栏从会话标签行起步（右侧标签行与「会话」标签行同高），不再整体压在顶栏之下。
- **文件树**：行高 27px、目录 / 文件分色（`--text-dim` / `--muted-2`）、13px 字号、头部内边距与分隔线对齐 Web。
- **设置弹窗**：700×600；tab 上边距与分隔线对齐；说明文字按宽度换行（原来被截断）；副标题与说明配色对齐。
- **Cmd+K 快速切换**：改为无标题浮层（12vh 顶部、620px 宽、14px 圆角、32% 遮罩），点遮罩或 Esc 关闭；输入框高 42px，行距与 Web 一致。
- **文件预览标签页**：页面底色 `--bg`；头部标题 mono 13px、路径两行换行、`源码` 与「文件操作」按钮对齐 Web。
- **审批卡片**：边框与主题无关的统一琥珀色 32%，标题 / 命令行 / 按钮行间距对齐 Web。
- **强度选择器**：未手选时显示模型的默认强度（如「高」），显式选择「默认」后不再回落。

## 已知差异（未追）

- Markdown 预览用内置渲染（Web 用 md2x iframe）：标题字号比 Web 小，且不画 `hr`。
- 文件树图标不按扩展名着色（统一单色）。
- 空态说明的 `text-wrap: balance` 无法在 Viva 复刻，两行字数略不均。

## 验证

- 根模块：`node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 桌面模块：`cd desktop && go vet ./... && go test ./...`（含 `desktop/e2e`）、`go tool viva vet` 通过。
- 截图对比：`CDX_SHOTS_DIR=… go test -tags vivahead ./e2e -run TestShots`，与 Web 端 8 张状态图并排检查。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 桌面应用：重新生成 `desktop/dist/cdx-desktop.dmg` 并覆盖 `/Applications/cdx-desktop.app`（ad-hoc 签名未公证，首次打开请右键 → 打开）。
