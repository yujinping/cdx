# 规格：改用 md2x 官方宿主调色板（B 方案落地后回收 A）

> 状态：**已批准并实现（0.15.16 发版）** · 2026-12-14 · 只改 `internal/web/md2x.go`、`internal/web/md2x_test.go`
> 前置：md2x v1.8.12 已实现 B（`feat(embed): support host palette via theme-scoped --var`），
> 本机 `md2x version --json` = 1.8.12；cdx 侧 A 方案（服务端注入）已安装未发版
> 批准依据：用户「B 在 md2x 端已经实现，那接下来呢？」——本 spec 即下一步方案，待确认后实现

**一句话：** 渲染时直接给 md2x 传 `--var dark.fg / dark.fg_dim / dark.border / dark.code_bg / dark.accent`，删除对 1.8.12+ 的 HTML 注入；旧版 md2x（< 1.8.12 静默忽略未知 var）继续走注入兜底，不出现"升级 cdx 反而变丑"。

---

## 0. md2x 1.8.12 提供的接口（已实测）

```bash
md2x render x.md -o - --embed --theme dark \
  --var dark.fg=#ededef --var dark.fg_dim=#c9c9cf --var dark.border=#4d4d58 \
  --var dark.code_bg=#393942 --var dark.accent=#4f8cff --meta=stderr
```

输出（实测，`warnings: []`）：

```html
<style>
/* 用户自定义变量 */
html[data-theme="dark"] {
  --accent: #4f8cff;
  --border: #4d4d58;
  --code-bg: #393942;
  --fg: #ededef;
  --fg-dim: #c9c9cf;
}
</style>
```

- `dark.key=value` 只写进暗色块，`:root`（亮色）不受影响；`light.key=...` 只写 `:root`。
- embed 模板新声明了 `fg / fg_dim / border / code_bg`，默认值不变（不带 `--var` 时与 1.8.11 逐字节一致）。
- 桥的 `md2x:theme` 消息可带 `vars` 运行时应用，但**本场景不需要**：`--var dark.*` 已烘焙进文档，`postMessage` 切 light/dark 时靠 `data-theme` 选择器自然生效，前端零改动。
- 1.8.11 的 `varsCSS()` 只遍历模板已声明的变量名，未知 key（`dark.fg`）静默忽略、不报错 —— 所以给旧版传新参数也是安全的，只是没效果。

## 1. 目标 / 非目标

**目标**

1. md2x ≥ 1.8.12：不再往 HTML 里注入 `<style data-cdx-palette>`，改由 `--var dark.*` 生成；暗色观感与 A 方案逐项一致（代码块 `#393942`、边框 `#4d4d58`、次要文字 `#c9c9cf`）。
2. md2x < 1.8.12：继续注入，暗色不退化。
3. 亮色：md2x 输出逐字节不变（仍不注入），但参数里带上 `dark.*`，保证"亮色渲染 → 切暗色"时调色板已经就位。
4. 值仍取自 `public/style.css` 的暗色 token，测试锁死。

**非目标**

- 不改前端（`public/*.js`）、不改桥消息、不引入运行时 `vars` 推送。
- 不删 `injectMd2xPalette`：它是旧版兜底，保留并继续被测试覆盖。
- 不改缓存 key / ETag / CSP。
- 不发版：版本号、CHANGELOG、RELEASE_NOTES 留到发版时一起处理（本轮与 A 合并进同一个版本，即 0.15.16）。

## 2. 设计

### 2.1 参数

`handleMd2xPreview` 的 argv 追加（每次渲染都带，含亮色）：

```go
--var dark.fg=#ededef
--var dark.fg_dim=#c9c9cf
--var dark.border=#4d4d58
--var dark.code_bg=#393942
--var dark.accent=#4f8cff
```

来源仍是 `md2xDarkPalette`（扩一个 `Name` 字段：`fg` / `fg_dim` / `border` / `code_bg` / `accent`），CSS 变量名 `--fg-dim` 等只用于旧版注入。

### 2.2 版本门限

```go
// 1.8.12 起支持 dark.key=value；更早的版本静默忽略，需要继续注入。
func md2xSupportsPaletteVars(version string) bool // 解析前 3 段数字，>= 1.8.12
```

- 解析失败（空串 / `dev` / 非数字）→ 保守返回 false → 走注入。
- 渲染完成、解析 meta 之后：

```go
html := append([]byte(nil), out.buf.Bytes()...)
if theme == "dark" && !md2xSupportsPaletteVars(meta.Version) {
    html = injectMd2xPalette(html, theme)
}
```

- 缓存仍在注入决策之后写入，命中缓存与首次一致（`md2xCachePut(key, html, meta)` 不变）。

### 2.3 为什么不用运行时 `vars`

`--var dark.*` 已经写进 `html[data-theme="dark"]` 块。父页 `postMessage({type:'md2x:theme', theme})` 只改 `data-theme`，暗块随选择器生效、切 light 自动失效。运行时 `vars` 是留给"不重渲染还要换配色"的宿主，cdx 不需要。

## 3. 回归测试（先红后绿）

`internal/web/md2x_test.go` 追加 / 调整：

1. `TestMd2xPreviewPassesPaletteVars`：meta `version=1.8.12` + 暗色 → argv 里 5 个 `--var dark.*` 齐全，响应**不含** `data-cdx-palette`。
2. `TestMd2xPreviewLightKeepsVarsAndStaysByteIdentical`：meta 1.8.12 + 亮色 → argv 仍带 `dark.*`，响应与 md2x 原文逐字节相同。
3. 旧版兜底：现有 `TestMd2xPreviewInjectsCdxDarkPalette`（meta 1.8.11）保持，改为显式断言"1.8.11 仍注入"。
4. `TestMd2xSupportsPaletteVars`：`1.8.11` false、`1.8.12` true、`1.8.13` true、`1.10.0` true、`2.0.0` true、`` / `dev` / `1.8` false。
5. `TestMd2xPaletteMatchesCdxTheme` 保留：五个值仍必须出现在 `public/style.css`。

## 4. Rulings

1. **始终传 `dark.*`，包括亮色渲染**：iframe 不重渲染就切主题，暗块必须已经在文档里；多 10 个字节的参数换取"切主题即可用"。
2. **按 meta.Version 而不是 `md2x version` 探测**：meta 已经在每次渲染里返回，零额外进程；`md2xBinPath()` 的 memo 也不用动。
3. **保留注入函数**：删除会让旧版用户回退到今天之前的观感；保留成本是约 30 行死代码 + 现有测试。
4. **`light.*` 不传**：cdx 亮色面板 `#ffffff` 与 md2x 亮色默认本来就一致，传了只会多一份要维护的映射。
5. **缓存 key 不加 md2x 版本**：升级 md2x 后最多继续命中最长 16 条旧 HTML，而旧 HTML 要么带注入、要么带 `--var`，两种观感都正确。

## 5. 验收标准

1. `go test ./internal/web` 先红后绿；`go vet ./...`、`go test ./...` 全绿。
2. 真实 md2x 1.8.12：暗色预览与 A 方案截图逐像素一致（代码块 `#393942`、面板 `#33333b`），亮色与 md2x 直出相同。
3. 手动把 `MD2X_BIN` 指向 1.8.11 的旧二进制（`/tmp` 备份）：暗色仍带注入、观感不退化。
4. 安装新 cdx 二进制后手动重启，App 里切深浅主题各看一次，无重渲染请求。

## 6. 风险与回退

- 风险：md2x 未来重命名模板变量 → 版本门限仍为 true，`--var` 被忽略，暗色回到默认 GitHub 调色（不会更糟）；届时随 md2x 改动跟进。
- 风险：meta 里版本号被下游改写 → 门限误判；最坏情况是多一层注入（新版本上注入与 `--var` 值相同，无视觉差异）。
- 回退：删掉 `--var` 参数与版本门限即可回到 A 方案的纯注入。
