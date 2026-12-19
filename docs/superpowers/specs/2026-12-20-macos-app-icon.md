# cdx-desktop.app 图标改成 macOS 标准圆角与留白

> 状态：**已实现（本地验收通过）** · 2026-12-20
>
> 范围：`internal/brandicon/`、`public/icon-macos-1024.png`（新建）、`desktop/build-app.sh`、`docs/usage.md`

## 1. 问题

`cdx-desktop.app` 的 `AppIcon.icns` 直接由 `public/icon-512.png` 缩放生成。那是给 PWA / 浏览器用的**满幅直角方图**（512×512、无透明、无留白），交给浏览器 / iOS 时由系统遮罩切圆角。

放进 Dock / Finder / Cmd-Tab 时它没有系统圆角、四周也没有留白，视觉上比其他 macOS 应用图标大一圈、边是直角：

- 实测 `AppIcon.icns` 1024×1024，`hasAlpha: no`（应圆角外透明）。
- macOS Big Sur 及以后的应用图标规范：1024×1024 画布，内容方块 824×824 居中（四周留 100px），圆角半径约 185.4px（内容边约 22.5%），圆角外透明。

（PWA 图标 `icon-192` / `icon-512` / `apple-touch-icon-180` / `icon-maskable-512` 保持现状——那些就该满幅不透明，由系统遮罩切角。）

## 2. 方案

1. **`internal/brandicon` 增加 macOS 图标渲染**：`RenderMacOS(size int) *image.RGBA`（及 `EncodeMacOS`）。
   - 画布 `size×size`；内容方块 `824/1024 · size` 居中，圆角半径 `185.4/1024 · size`。
   - 圆角方块用 SDF 抗锯齿（1px 平滑），**圆角外 alpha = 0**；内部沿用现有渐变底 + 渐变 `>_` 图形 + 辉光。
   - 图形尺寸按内容方块算 `FillAny`（0.60 相对 824，而不是相对整张 1024）——视觉上图案的占比与其它图标一致。
   - 不加投影（保持简单，避免底部包围盒超出内容方块）。
2. **生成器多出一张**：`go run ./internal/brandicon/gen -out public` 额外写 `public/icon-macos-1024.png`（1024×1024）。
3. **打包脚本换图标源**：`desktop/build-app.sh` 的 `src_icon` 从 `../public/icon-512.png` 改为 `../public/icon-macos-1024.png`；`sips` 各档尺寸与 `iconutil` 流程不变（透明通道会保留）。
4. **文档**：`docs/usage.md` 里「由 `public/icon-512.png` 生成的 AppIcon.icns」改为新来源。

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `internal/brandicon/icon.go` | 新增 `RenderMacOS` / `EncodeMacOS`（圆角 SDF + 透明角 + 内容 824/1024） |
| `internal/brandicon/gen/main.go` | 多写 `public/icon-macos-1024.png` |
| `internal/brandicon/icon_test.go` | 新增 macOS 图标测试：尺寸、四角透明、中心不透明、内容方块 824±2 居中、图形仍在 |
| `public/icon-macos-1024.png`（新建） | 生成产物 |
| `desktop/build-app.sh` | `src_icon` 改为 `../public/icon-macos-1024.png` |
| `docs/usage.md` | 图标来源说明同步 |

不动：PWA 四张图标、manifest、`index.html`、`internal/web/pwaicon_test.go`、`desktop/main.go`、根 `go.mod` / `go.sum`。

## 4. 验收

自动化：

1. `go test ./internal/brandicon/ ./internal/web/` 通过（旧 PWA 图标断言不受影响）。
2. 生成后检查 `public/icon-macos-1024.png`：1024×1024、四角 alpha=0、不透明区域包围盒 = 824×824（±2px）且居中。
3. `cd desktop && VERSION=0.16.15 ./build-app.sh` 通过（脚本内 plutil / vtool / codesign 自检）；`sips -g hasAlpha AppIcon.icns` 为 yes。

手工：

1. 重新打开 `cdx-desktop.app`，在 Dock / Finder / Cmd-Tab 里看：圆角、四周留白，与旁边系统应用图标大小一致。

## 5. 验收记录（2026-12-20）

- `go test ./internal/brandicon/ ./internal/web/`、`node --test public/*.test.mjs`：全部通过。
- `public/icon-macos-1024.png`：1024×1024，`hasAlpha: yes`；四角 `(0,0) (100,100) (512,100)` 等 alpha 实测符合预期（圆角外 0、边中点 255）；不透明区域包围盒 `(100,100)-(924,924)` = 824×824 居中；PWA 四张图标重新生成后无字节差异。
- `cd desktop && VERSION=0.16.15 ./build-app.sh` 通过；产物 `AppIcon.icns` 1024×1024、`hasAlpha: yes`，已安装 `/Applications/cdx-desktop.app`（codesign 校验通过）。
- `/usr/local/bin/cdx` 已随 `public/` 内嵌资源重装（0.16.15），需手动重启 cdx。

待手工看：Dock / Finder / Cmd-Tab 里与系统应用图标大小一致（若 Dock 缓存旧图，重启 Dock 或重新打开应用）。
