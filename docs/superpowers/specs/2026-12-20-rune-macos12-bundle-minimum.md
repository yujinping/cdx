# CDX Rune UI：macOS 12 最低系统版本声明修正

> 状态：**已批准并实现** · 2026-12-20 · 分支：`feat/cdx-rune-ui` · 工作树：`cdx-worktrees/cdx-rune`
> 关系：本 spec 覆盖 `2026-12-20-rune-ui-web-parity.md` 中「当前 Rune 桌面打包目标为 macOS 13+」的打包声明；不改其代码功能与界面契约。

## 1. 背景

本机是 macOS 12.7.6，而 `desktop-rune/crates/cdx-ui/Cargo.toml` 的 Rune bundle 元数据写着：

```toml
min_macos = "13.0"
```

`rune bundle` 会把该值写入 `Contents/Info.plist` 的 `LSMinimumSystemVersion`，导致 Finder 把构建出的 `cdx-ui.app` 标记为要求 macOS 13。

实际产物检查结果：

- Mach-O：`LC_VERSION_MIN_MACOSX version 10.12`；
- 现有 README 明确说明 macOS 12 的 Metal 不可用时，真窗口会自动回退到 `CpuPainter`；
- 使用构建参数 `--min-macos 12.0` 生成的 DMG 已通过签名与包结构校验。

因此阻塞来自 bundle 元数据声明，而不是二进制的 Mach-O 最低版本。

## 2. 方案

将 `desktop-rune/Cargo.toml` 中 Rune bundle 元数据改为：

```toml
min_macos = "12.0"
```

执行默认命令 `rune bundle -p cdx-ui --format app,dmg` 时，产出包的 `Info.plist` 必须直接得到：

```xml
<key>LSMinimumSystemVersion</key>
<string>12.0</string>
```

不再依赖每次构建手工传 `--min-macos 12.0`。

## 3. 范围与非目标

### 修改

- `desktop-rune/crates/cdx-ui/Cargo.toml`：仅把 `[package.metadata.rune.bundle].min_macos` 从 `"13.0"` 改为 `"12.0"`。

### 非目标

- 不修改 Rune 渲染策略、`CpuPainter`、Metal 后端或 UI 代码；
- 不修改 Go/Web 桌面版、现有 DMG 发布流水线、bundle id 或图标；
- 不改 Mach-O 的 deployment target；
- 不扩展其他操作系统打包范围；
- 不做新的性能优化。

## 4. 验收标准

1. `desktop-rune/crates/cdx-ui/Cargo.toml` 中 `min_macos = "12.0"`。
2. 在 `desktop-rune/` 执行默认命令 `rune bundle -p cdx-ui --format app,dmg`，无需 `--min-macos` 参数即可成功。
3. 解包后的 `cdx-ui.app/Contents/Info.plist`：`LSMinimumSystemVersion` 为 `12.0`，`CFBundleIdentifier` 保持 `top.yujinping.cdx.ui`，图标保持 `AppIcon.icns`。
4. `codesign --verify --deep --strict` 与 `hdiutil verify` 均通过。
5. 仓库现有 `cargo test --workspace` 与 `cargo build -p cdx-ui --features tooling` 继续通过。
6. 手工在 macOS 12 上安装并启动 DMG 中的应用；确认可打开，且运行路径回退到 `CpuPainter`。该项需用户人工验收。

## 5. 风险

- macOS 12 没有可用的 Metal 后端，应用将走 CPU 绘制路径；功能应可用，但动画与交互性能需要在人工验收时确认。
- 该变更是最低系统版本声明，不代表 Apple 支持的 macOS 13 以下环境全部进入正式兼容矩阵；若人工验收发现 macOS 12 上存在不可接受的问题，应回滚为 13.0。
