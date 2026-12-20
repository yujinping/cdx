# CDX Rune UI：codex 可执行文件与用户 PATH 解析

> 状态：**已批准并实现** · 2026-12-20 · 分支：`feat/cdx-rune-ui` · 工作树：`cdx-worktrees/cdx-rune`
> 关系：修正 `2026-12-20-rune-ui-web-parity.md` 之后 Rune 桌面端的进程启动路径解析；不改变 UI 契约与 Rune 运行模型。

## 1. 背景

从 Finder / Dock 启动 `cdx-ui.app` 时，应用继承的 `PATH` 来自 launchd 用户会话（通常只有 `/usr/bin:/bin:/usr/sbin:/sbin`），不包含用户在 `~/.zshenv` / `~/.zshrc` 中配置的 PATH。本机 `codex` 安装在 `~/.local/bin/codex`，于是：

- `default_transport`（`desktop-rune/crates/cdx-core/src/actor.rs`）把 `CODEX_PATH_PREFIX`
  （`/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin`）拼在继承 PATH **前面**，仍找不到 `~/.local/bin/codex`；
- `Command::new("codex")` 报 `No such file or directory`，被包装为「连接 codex app-server 失败」；
- 同时，把硬编码前缀放在继承 PATH 之前，也违背了用户 PATH 的优先级（用户 `.zshrc` 约定用户目录排在 `/usr/local/bin` 之前）。

因此需要：**尊重用户 PATH**（继承的 PATH 原样优先；Finder 启动时向登录 shell 查询用户 PATH；最后才用常见目录兜底）。

## 2. 方案

新增 `desktop-rune/crates/cdx-core/src/codex_locator.rs`，负责解析 `codex` 可执行文件路径与传给子进程的 `PATH`；`actor::default_transport` 改用它。

### 2.1 解析优先级

1. **显式指定**：`Config.codex_bin`，其次 `CDX_CODEX_BIN` 环境变量（非空）。直接使用，不搜索。
2. **继承的 PATH**：按原顺序逐目录查找名为 `codex` 的可执行文件（`is_file` 且 unix 可执行位）。找到即用，**不改变用户 PATH 顺序**（只在其后补充兜底目录）。
3. **登录 shell PATH**：仅当上面找不到时，执行 `$SHELL -lc 'printf "%s\n" "$PATH"'`（fish 用 `string join : $PATH`），总超时 2s；若无结果再尝试 `-lic`（覆盖只写在 `.zshrc` 的 PATH），仍受同一总超时约束。找到即用，子进程 PATH 以登录 shell PATH 为先，再拼接继承 PATH 与兜底目录。
4. **常见目录兜底**：`$HOME/.local/bin`、`$HOME/.cargo/bin`、`$HOME/.npm-global/bin`、`/opt/homebrew/bin`、`/usr/local/bin`、`/usr/bin`、`/bin`。兜底目录只做追加去重，不前置覆盖继承 PATH。
5. **均未找到**：返回错误，包含已尝试的目录以及「请安装 codex 或设置 `CDX_CODEX_BIN`」提示。

### 2.2 子进程环境

- 传给 `codex app-server` 的 `PATH` 由解析结果给出，保证用户 PATH 优先、保留顺序、去重，并在末尾补充兜底目录（保证 `#!/usr/bin/env node` 能找到 `node`）。
- 移除 `actor.rs` 中的 `CODEX_PATH_PREFIX` 前置逻辑。
- `Config::codex_bin_path()` 保留公开签名与现有语义（显式覆盖或 `codex`），不再作为启动解析的唯一来源。

### 2.3 可测试性

`resolve_codex_launch(explicit, inherited_path, home, login_shell_path)` 以参数注入环境与登录 shell PATH 查询闭包；`query_shell_path_with(shell, timeout)` 接受可执行 shell 路径与超时，便于用临时脚本测试输出解析与超时。

## 3. 数据流

```
default_transport(config)
  ├─ explicit = config.codex_bin ?? env CDX_CODEX_BIN
  ├─ inherited = env PATH
  ├─ resolve_codex_launch(explicit, inherited, home, login_shell_path)
  │    1) explicit → 用之
  │    2) inherited 按序查 codex → 找到即用
  │    3) login_shell_path() → 按序查 codex
  │    4) 常见目录兜底
  │    5) 均失败 → Err(含已尝试目录 + CDX_CODEX_BIN 提示)
  └─ transport::stdio_pair(binary, [CODEX_HOME, PATH, CODEX_API_KEY?])
```

## 4. 文件级改动

- 新增 `desktop-rune/crates/cdx-core/src/codex_locator.rs`
- 修改 `desktop-rune/crates/cdx-core/src/lib.rs`：声明 `pub mod codex_locator;`
- 修改 `desktop-rune/crates/cdx-core/src/actor.rs`：`default_transport` 使用解析结果；删除 `CODEX_PATH_PREFIX` 及其前置拼接。

## 5. 测试

单元测试（位于 `codex_locator.rs` 内）：

1. 显式路径（config / `CDX_CODEX_BIN`）优先于 PATH 中的 codex。
2. 继承 PATH 中多个 codex 时按 PATH 顺序取第一个，且不触发登录 shell 查询。
3. 继承 PATH 无 codex 时使用登录 shell PATH，并保持登录 shell PATH 的顺序。
4. 登录 shell 查询失败时回退到 `$HOME/.local/bin` 等常见目录。
5. 非可执行 `codex` 文件被跳过。
6. 全部失败时返回含已尝试目录与 `CDX_CODEX_BIN` 提示的错误。
7. 子进程 PATH 中不会出现硬编码前缀覆盖用户 PATH 顺序。
8. 假 shell 脚本输出 PATH 可被解析；超时脚本在给定超时内返回 `None`。

回归验证：

- `cargo test -p cdx-core`
- `cargo test --workspace`
- `git diff --check`

## 6. 验收标准

1. 从 Finder / Dock 启动 `cdx-ui.app`（PATH 最小）时，`~/.local/bin/codex` 能被找到并成功连接 `codex app-server`。
2. 从终端启动且用户 PATH 有多个 codex 时，优先使用用户 PATH 顺序中的第一个。
3. `Config.codex_bin` 与 `CDX_CODEX_BIN` 仍最高优先。
4. 找不到 codex 时错误信息明确列出已尝试目录并提示 `CDX_CODEX_BIN`。
5. 上述单元测试与工作区测试全部通过。
6. 用户人工验收：安装新 DMG 后确认不再出现「连接 codex app-server 失败」。

## 7. 风险

- 登录 shell 查询依赖用户 shell rc 可正常执行；通过 2s 总超时、丢弃 stderr/stdout 噪声、失败回退常见目录控制风险。
- `-lic` 可能触发交互式 rc 的副作用（提示/插件）；仅在 `-lc` 无结果时尝试，并始终带超时与 `stdin=null`。
