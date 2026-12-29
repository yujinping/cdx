# Rust / Dockerfile 源码预览高亮修复

> 状态：**已批准并实现** · 2026-12-29
> 验收记录：`node --test public/*.test.mjs` 483 项通过；`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过；已安装 `/usr/local/bin/cdx` 并校验 `cdx 0.16.16 (CDX)`。等待手动重启 cdx 后确认 Rust / Dockerfile 高亮。

## 问题与根因

打开 `.rs` 等 Rust 源码预览时没有语法着色，退化成带行号的纯文本。`public/vendor/codemirror/mode/rust.js` 与 `public/vendor/codemirror/mode/dockerfile.js` 是 CodeMirror simple mode，执行时调用 `CodeMirror.defineSimpleMode(...)`，该函数由 addon `addon/mode/simple.js` 提供。

当前 `public/vendor/codemirror/` 只内嵌了 `mode/`，缺少 `addon/mode/simple.js`，`public/filecm.js` 也没有插件加载逻辑。加载 rust.js 时抛出 `CodeMirror.defineSimpleMode is not a function`，被 `showCodeView` 的 `catch` 吞掉并返回 `null`，调用方按既有兜底渲染纯文本。Dockerfile 同样受影响；Markdown 中标注为 rust / dockerfile 的代码围栏走同一 `loadMode` 路径，也一样不高亮。

复现：在只提供 `CodeMirror.defineMode` 的上下文执行 `mode/rust.js` 或 `mode/dockerfile.js`，均抛出 `CodeMirror.defineSimpleMode is not a function`。

## 方案

- 从 CodeMirror 5.65.16 官方仓库加入 `addon/mode/simple.js` 到 `public/vendor/codemirror/addon/mode/simple.js`（MIT，沿用现有 `LICENSE`）。
- `public/filecm.js` 增加插件按需加载：`MODE_ADDONS = { rust: ['simple'], dockerfile: ['simple'] }`；新增 `loadAddon(name)` 加载 `addon/mode/${name}.js`，与 `loadMode` 一样做 promise 缓存、失败时清缓存。`loadMode` 执行顺序：先加载 `MODE_DEPS` 里的依赖 mode，再加载该 mode 需要的插件，最后加载 mode 文件（保证 simple.js 先于 rust.js / dockerfile.js 执行）。
- 不改现有语言映射、大文件纯文本回退阈值与配色样式；插件或 mode 加载失败时仍回退纯文本。

## 验收标准

1. 先写失败测试：用最小 CodeMirror 桩加载 vendored `mode/rust.js`、`mode/dockerfile.js`，未加载 addon 时复现 `defineSimpleMode is not a function`；加载官方 `simple.js` 后能成功注册对应 mode。
2. token 行为测试：用注册后的 rust mode 对含关键字、字符串、注释的样例分词，断言产出 `keyword`、`string`、`comment` 等 token；dockerfile 同理断言指令关键字与字符串 token，证明真实着色而非只检查文件存在。
3. `filecm.js` 生命周期测试：`rust`、`dockerfile` 的插件在 mode 文件之前加载；`loadAddon` 失败会清掉缓存以便下次重试；不需要插件的 mode 不加载该 addon。
4. 在预览中打开 `.rs` 与 `Dockerfile` 有语法着色，Markdown 的 rust / dockerfile 代码围栏也高亮；现有前端测试与 `go test ./...` 通过。
5. 重新构建并安装后，由用户手动重启 cdx 做实际界面确认。

## 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/vendor/codemirror/addon/mode/simple.js`（新） | 加入与 vendored CodeMirror 同版本（5.65.16）的官方 `addon/mode/simple.js` |
| `public/filecm.js` | 增加 `addon` 按需加载与 `loadMode` 依赖顺序，修复 rust / dockerfile mode 加载 |
| `public/filecm*.test.mjs`（新增或扩展） | 覆盖失败复现、注册成功、token 产出与加载顺序/重试逻辑 |
| `docs/development.md` | 更新 vendor 目录说明：除语言 mode 外也内嵌所需的 CodeMirror addon |
