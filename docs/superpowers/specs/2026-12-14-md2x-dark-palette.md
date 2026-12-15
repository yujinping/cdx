# 规格：md2x 预览的暗色调色板对齐 cdx（A 方案）

> 状态：**已实现（0.15.16 发版）**；md2x v1.8.12 落地 B 后由 `2026-12-14-md2x-host-palette-vars.md` 接管，注入降级为旧版兜底 · 2026-12-14 · 只改 `internal/web/md2x.go`、`internal/web/md2x_test.go`
> 批准：2026-12-14 — 用户「A+Spect实现，B 交接给md2x自己做」
> 上游：同一天把 B 方案（md2x 暴露宿主调色板变量）以交接文档写到 md2x 仓库 `docs/spec/2026-12-14-embed-host-palette.md`
> 范围：`GET /api/md2x/preview` 返回的 HTML 在暗色下注入一小段调色板 `<style>`；亮色零改动

**一句话：** md2x 的 embed 暗色主题按 GitHub 深色画布 `#0d1117` 调色，而 cdx 的 iframe 背景透明、实际画布是面板色 `#33333b`，于是暗色下"抬升面"变成更暗的洞、边框几乎消失；在服务端把 md2x 暴露的 5 个调色板变量覆盖成 cdx 的 token 即可，亮色不动。

---

## 0. 现象与量化

用户：「md2x 的渲染，亮色主题不错，但是暗色主题就很难看。」

用 md2x 1.8.11 实际渲染样本、垫在 cdx 面板色上实测（`--embed`，`background: transparent` 交给宿主）：

| 元素 | md2x 暗色值 | 对 `#0d1117`（它假设的画布） | 对 cdx 实际画布 `#33333b` |
| --- | --- | --- | --- |
| 代码块 / 表头 / kbd（`canvas-subtle`） | `#161b22` | 比画布**亮** 1.09:1（浮起）✅ | 比画布**暗** 1.38:1（挖洞）❌ |
| 边框 / hr / 表格线 / 引用竖线（`border-default`） | `#30363d` | 1.55:1 可见 ✅ | **1.03:1，等于消失** ❌ |
| 次要文字（引用 / 脚注） | `#9198a1` | 6.5:1 ✅ | 4.3:1（低于 AA 4.5）❌ |

亮色为什么好：宿主白底 `#fff` 与 md2x 亮色 `#f6f8fa` / `#d0d7de` / `#59636e` 正好是设计好的一对（1.06 / 1.45 / 6.11），层次方向一致。

根因两条：

1. md2x embed 模板 `html, body { background: transparent }`，画布由宿主决定；模板的暗色值写死为 GitHub 深色（`templates/embed/template.html` 的 `html[data-theme="dark"]`）。
2. 模板只暴露 `--var accent` / `--var doc_font_size` 两个可覆盖变量，`fg / fg-dim / border / code-bg` 无法从 cdx 传入 —— 所以 cdx 侧只能拿到 md2x 的输出后自己补一段覆盖。

## 1. 目标 / 非目标

**目标**

1. 暗色下 md2x 预览的代码块、表头、kbd 变成"比面板略亮的浮层"（≈1.1:1），边框 / hr / 表格线 / 引用竖线可见（≈1.5:1），引用与脚注文字对比度 ≥ 4.5:1。
2. 亮色完全不动（响应字节与 md2x 输出一致）。
3. 与 `postMessage` 主题切换兼容：覆盖只挂在 `html[data-theme="dark"]` 上，切到 light 自动失效，不需要重渲染。
4. 覆盖值与 `public/style.css` 的暗色 token 一致，用测试锁住，避免两处漂移。

**非目标**

- 不 fork / patch md2x 源码（B 方案另写交接文档交回 md2x）。
- 不改 `--color-neutral-muted`（行内 code 底色）与 GitHub prettylights 语法色：前者在 `#33333b` 上是 `#3f3f47`，已可接受；后者的浅色 pastel 在深底上都够亮。
- 不改 CSP / sandbox / 缓存策略 / `--var` 传参（md2x 不暴露这 5 个变量）。
- 不改亮色主题、不改前端 `md2xframes.js`。
- 不发版：不动 `internal/version/version.go`、`CHANGELOG.md`、`RELEASE_NOTES.md`（发版另行确认）。

## 2. 设计

### 2.1 调色板映射（cdx token → md2x 变量）

| md2x 变量 | cdx token | 值 | 用途 |
| --- | --- | --- | --- |
| `--fg` | `--text` | `#ededef` | 正文 |
| `--fg-dim` | `--text-dim` | `#c9c9cf` | 引用 / 脚注 |
| `--border` | `--border` | `#4d4d58` | hr / 表格线 / 引用竖线 / h2 下划线（对面板 1.5:1，对标 GitHub 的 1.55） |
| `--accent` | `--accent` | `#4f8cff` | 链接 / 强调 |
| `--code-bg` | `--panel-2` | `#393942` | `canvas-subtle`：代码块 / 表头 / kbd / 斑马行（对面板 1.10:1，对标 GitHub 的 1.09） |

`--code-bg` 选 `--panel-2` 而不是 `--code-bg`（`#35353d`）：md2x 把它当"抬升面"，必须比面板**亮**；cdx 自己的 `--code-bg` 是"下沉面"，方向相反。

### 2.2 注入点与实现

- 常量 `md2xDarkPalette`（有序切片，避免 map 顺序导致输出抖动）+ 由它生成的 `md2xDarkPaletteCSS`：

```html
<style data-cdx-palette>
/* cdx 暗色调色板：覆盖 md2x embed 的 GitHub 深色默认值（宿主画布是 #33333b，不是 #0d1117） */
html[data-theme="dark"]{--fg:#ededef;--fg-dim:#c9c9cf;--border:#4d4d58;--accent:#4f8cff;--code-bg:#393942}
</style>
```

- `injectMd2xPalette(html []byte, theme string) []byte`：
  - `theme != "dark"` → 原样返回（亮色字节级不变）；
  - 找最后一个 `</head>`，插在它之前（在 md2x 自带 `<style>` 之后，保证覆盖）；
  - 找不到 `</head>`（畸形输出）→ 原样返回，不 panic、不追加到 `</body>`。
- `handleMd2xPreview` 在 `parseMd2xMeta` 之后、`md2xCachePut` 之前调用，**缓存存注入后的字节**，缓存命中与首次请求完全一致。缓存 key 已含 theme，不需要额外字段。
- `ETag` 仍是 md2x 元数据里的 `sha256`（源文件渲染结果的哈希）：注入是展示层行为，且响应 `Cache-Control: no-store`，浏览器不会据此复用旧字节。

## 3. 回归测试（先红后绿）

`internal/web/md2x_test.go` 追加：

1. 暗色响应含 `<style data-cdx-palette>` 且恰好一次、5 个变量齐全，位置在第 1 个 `</style>` 之后、`</head>` 之前。
2. 亮色响应与 md2x 原始输出**完全相等**（不注入）。
3. `injectMd2xPalette` 单测：无 `</head>` 原样返回；`light` 原样返回；`dark` 只插一次且在 `<head>` 内。
4. 缓存命中仍带注入：同一文件暗色请求两次，md2x 只执行一次（计数文件），第二次响应仍含 `data-cdx-palette`。
5. 漂移防护：`md2xDarkPalette` 的每个 `token: value;` 都能在 `public/style.css` 里找到（读 `../../public/style.css`）。

## 4. Rulings

1. **选 A（服务端注入）而不是给 iframe 铺 `#0d1117` 底色**：铺底会让预览在 `#33333b` 面板里变成一块近黑矩形，与亮色"融进面板"的观感不一致。
2. **只覆盖 5 个变量**：模板把它们映射到 `--color-fg-default / fg-muted / border-* / canvas-subtle / accent-fg`，其余 GitHub 变量由这些派生或本就是深色值；截图逐项验证过，不需要更多。
3. **只暗色注入**：亮色与 md2x 默认完全一致，改动面最小；也避免给亮色引入未来 md2x 升级后的配色冲突。
4. **用 cdx 现有 token、不新造颜色**：`--panel-2` 为抬升面、`--border` 为分隔线，语义与亮色主题同构；测试 5 防止脱离 `style.css`。
5. **缓存存注入后字节**：避免"首次带调色板、命中缓存变回 md2x 原色"这种只在第二次出现的诡异 bug。

## 5. 验收标准

1. `go test ./internal/web` 先红后绿；`go vet ./...`、`go test ./...` 全绿。
2. 用真实 md2x 渲染一份含标题 / 引用 / 代码块 / 表格 / 任务列表 / 脚注的文档，暗色下与 2026-12-14 的对照截图一致（面板 `#33333b`）：代码块略亮、边框可见、引用不发灰。
3. 亮色响应与 md2x 直出逐字节相同。
4. 安装新二进制后手动重启 cdx，在 App 里切深浅主题各看一次；`postMessage` 切主题不需要重新拉接口。

## 6. 风险与回退

- 风险：md2x 以后改了 embed 模板的变量名 → 覆盖失效（只是回到今天的样子，不会更糟）；B 方案落地后 cdx 改为传 `--var`，本注入可整体删除。
- 风险：`html[data-theme="dark"]` 选择器在 md2x 换用别的主题挂载方式后失效 → 同上，静默降级。
- 回退：删掉 `injectMd2xPalette` 调用与常量即可，其余逻辑零依赖。
