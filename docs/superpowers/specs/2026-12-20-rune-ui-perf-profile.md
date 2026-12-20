# CDX Rune UI 性能：消除本机 CPU 渲染下的交互卡顿

> 状态：**已批准（2026-12-20 用户「批准」）** · 分支 `feat/cdx-rune-ui`
> 关联：`docs/superpowers/specs/2026-12-20-cdx-rune-native.md`

## 1. 现象与定位（2026-12-20 实测）

- 本机：macOS 12.7.6 / x86_64。Rune 的 Metal 后端最低要求 macOS 13，`CpuFirst::Auto` 在真窗口自动回退
  `CpuPainter`（stderr：`using the CPU renderer`）。
- 测量命令（`RUNE_CPU_FIRST=only --frames 5 --scene main --size 1280x800`，含 PNG 回读开销）：

  | 构建 | 首帧 | 稳态 p50 |
  |---|---|---|
  | debug（`cargo run`） | ~920 ms | ~349 ms |
  | release（`cargo build --release`） | ~105 ms | ~8.5 ms |

- `RUNE_COMMIT_BUDGET_MS=16` 跑真实窗口（debug）：首帧 commit 298.7 ms
  （view 59.7 / layout 128.0 / text 255.3）。
- 结论：卡顿来自**未优化代码 + CPU 栅格器**，不是轮询/常驻定时器（空闲帧 0 重绘）、不是内存泄漏。
  同一份 UI 代码在 release 下已低于 16.7 ms/帧。

## 2. 方案

### 2.1 新增 `fast-dev` Cargo profile（`desktop-rune/Cargo.toml`）

```toml
[profile.fast-dev]
inherits = "dev"
opt-level = 2
debug = 0
debug-assertions = false
incremental = true
```

- 日常使用/演示：`cargo run --release -p cdx-ui` 或直接跑 `target/release/cdx-ui`。
- 本地改代码迭代：`cargo run --profile fast-dev -p cdx-ui`。
- `cdx-ui` 增加 `tooling = ["rune/tooling"]` feature：`fast-dev` 关闭了 `debug_assertions`，
  跑 `--snap` / `--tree` / `--window-script` 需 `--features tooling`（或用 release + tooling 构建）。

### 2.2 主题缓存（`crates/cdx-ui/src/theme.rs`）

- `tokens(dark)` / `kit(dark)` 用 `OnceLock` 缓存，返回 `&'static Tokens` / `&'static Kit`。
- 每帧不再重建 `Kit`（6 个 `Vec<Shadow>` 分配 + 大结构体拷贝）；`view/shell.rs` 改为借用。
- 单测：同一 `dark` 两次调用返回同一地址。

### 2.3 文档（`desktop-rune/README.md`、`crates/cdx-ui/src/main.rs` 头注释）

- 运行命令按场景区分：release（日常）、fast-dev（迭代）、`RUNE_CPU_FIRST=only`（macOS 12 的截图/树）。

## 3. 验收标准

1. `cargo test --workspace` 通过（现有 28 项 + 主题缓存断言）。
2. `cargo build --profile fast-dev -p cdx-ui --features tooling` 后：
   `RUNE_CPU_FIRST=only ./target/fast-dev/cdx-ui --out /tmp/f --frames 5 --scene main --size 1280x800`
   p50 ≤ 20 ms（对比 debug 349 ms，≥10×）。
3. release 走查：hover / 输入 / 滚动不卡顿，p50 不回退（≤ 12 ms）。
4. README 中的命令可照抄运行；视觉与布局零变化。

## 4. 非目标

- 不改 UI 布局、视觉与交互逻辑；不升级 Rune pin。
- 不做按帧增量渲染改造（release 已达标）。
