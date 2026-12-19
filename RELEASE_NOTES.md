# v0.16.16

## 新增

- **macOS 桌面应用 cdx-desktop.app**：基于 mygo（WKWebView）的独立窗口，无地址栏；启动时自动确认 `cdx` 服务在跑并带令牌打开页面；单实例、窗口尺寸/位置记忆、启动失败有提示页。
- **cdx-desktop.dmg 发行包**：Release 附件提供 `cdx-desktop.dmg`（universal amd64 + arm64，内嵌 `cdx`，拖进「应用程序」即用）；push `master`、tag 或相关 PR 时由 `desktop` workflow 自动构建并上传 artifact。
- **macOS 应用图标**：按 Apple 规范生成 `public/icon-macos-1024.png`（824 内容区居中、185.4 圆角透明），打包时自动转成 `AppIcon.icns`。

## 改进

- **窗口缩放自适应**：并排三栏只在窗口宽度 ≥ 1100px 时启用，并排时会话区至少保留 480px；更窄时右栏改为覆盖层。
- **WKWebView 高度修复**：修复 macOS 12 下窗口缩放后 `100vh` / `100dvh` 卡在旧值导致的布局塌陷。
- **软键盘逻辑**：只在触摸设备启用，改用内联高度，桌面窗口缩放不再误判键盘弹出。

## 验证

- `node --test public/*.test.mjs`（471 项）、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- `cd desktop && go vet ./... && go test ./...` 通过；`VERSION=0.16.16 ./desktop/package-dmg.sh` 实测：`cdx-app` 与内嵌 `cdx` 均为 universal、minos 12.0、`codesign --verify --strict` 通过。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）；桌面应用直接下载 `cdx-desktop.dmg` 拖进「应用程序」（ad-hoc 签名未公证，首次打开请右键 → 打开，或 `xattr -dr com.apple.quarantine /Applications/cdx-desktop.app`）。
- 服务器：替换 `/usr/local/bin/cdx` 后重启 `cdx` 进程。
