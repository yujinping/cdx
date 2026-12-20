# CDX 原生桌面（Rune）

完全本地、无 web 的 CDX 桌面端，contract 先行 + UI-first。
设计依据：`docs/superpowers/specs/2026-12-20-cdx-rune-native.md`。

## 运行

```bash
cd desktop-rune
```

- **日常使用 / 演示**（优化构建，推荐）：

  ```bash
  cargo run --release -p cdx-ui
  ```

  编译完成后也可以直接运行 `./target/release/cdx-ui`。

- **本地改代码迭代**（`opt-level = 2`，比 release 重编译快、比 debug 流畅很多）：

  ```bash
  cargo run --profile fast-dev -p cdx-ui
  ```

- macOS 12 没有可用的 Metal 后端，真窗口会自动回退到 `CpuPainter`；也可强制 CPU 渲染：

  ```bash
  RUNE_CPU_FIRST=only cargo run --release -p cdx-ui
  ```

## 截图 / 元素树

`fast-dev` 关闭了 `debug-assertions`；`--snap` / `--tree` / `--window-script` 需要 `tooling` feature
（release 同理）：

```bash
# 深色主界面
RUNE_CPU_FIRST=only cargo run --profile fast-dev -p cdx-ui --features tooling -- \
  --snap out.png --scene main --size 1280x800
# 浅色
RUNE_CPU_FIRST=only cargo run --profile fast-dev -p cdx-ui --features tooling -- \
  --snap light.png --scene light --size 1280x800
# 元素树
RUNE_CPU_FIRST=only cargo run --profile fast-dev -p cdx-ui --features tooling -- \
  --tree tree.json --scene main
```

帧耗时基准（少一次 cargo 调度，便于对比 p50）：

```bash
cargo build --profile fast-dev -p cdx-ui --features tooling
RUNE_CPU_FIRST=only ./target/fast-dev/cdx-ui --out /tmp/cdx-fast \
  --frames 5 --scene main --size 1280x800
```

可用的 `--scene`：`main` `light` `dark` `loading` `empty` `error` `changes` `overview`
`dialog` `composer` `search` `pending` `new-thread` `waiting`。

> 低于 macOS 13 时 Rune 的 headless GPU 路径会拒绝启动；截图/元素树命令需加
> `RUNE_CPU_FIRST=only` 切到 CpuPainter（上面的示例已加）。

## 测试

```bash
cargo test --workspace
```

- `cdx-contract`：Command/Event/Item JSON 往返与夹具。
- `cdx-core`：MockCore 命令/事件。
- `cdx-ui`：token 表断言 + headless `Runtime` 交互（审批卡、发送/回复、添加工作区、
  ⌘K / ⌘I / Esc、1100/900/700 断点）。
