# Desktop JSON 语法高亮补齐并对齐 Web UI 配色

> 状态：**已批准 · 已实现** · 2026-12-31 · 分支 `refactor/kernel-viva`
> 验收记录：`cd desktop && go vet ./...` 通过，`go test ./...` 全绿（既有无关失败 `TestFILES01`）；
> 根 `go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`（499 项）通过；
> 已安装 `/usr/local/bin/cdx`（0.16.19）、`/Applications/cdx-desktop.app`（0.16.19）并生成
> `desktop/dist/cdx-desktop.dmg`。等待手动重启后看 `package.json` 高亮确认。
>
> 一句话：Desktop 的轻量高亮器没有 JSON 规则（key 与字符串 value 是同一个绿，
> `true/false/null` 完全没着色），而且调色板是从 Viva 主题 token 推的、和 Web 不同；
> 按 Web 的 CodeMirror JSON token 补规则，并把语法调色板换成 Web `.cm-s-cdx` 的色值。

## 1. 现状与证据

用同一份 `package.json`、同一守护进程，对比 Chrome Web UI 与 `/Applications/cdx-desktop.app`：

- **Desktop**（`desktop/ui/syntax/lexer.go`）：`normalizeLanguage` 把 `.json` 归成 `json`，
  但 `keywords` 里没有 json 规则，也没有 `json` 分支，直接走通用 `codeLine`：
  - key 与字符串 value 都是 `scanQuoted` → 同一个 `String` token（`t.Success`：深 #4ade80 / 浅 #15803d）；
  - `true` / `false` / `null` 不是任何语言的 keyword → 没有 run → 正文默认色；
  - 数字 `Number`（`t.Chart[1]`：两套主题都是 #2b7fff 蓝）；`-` 是 `Punctuation`；
  - 标点 `Punctuation`（`t.MutedForeground`：#9b9ba4 / #71717a）。
- **Web**（`public/filecm.js` `json: { mode: 'javascript', mime: 'application/json' }`，
  vendored `mode/javascript.js` 以 `json: true` 运行）。用 vendored mode 实跑
  `{"key": "value", "n": -12.5e3, "b": true, "z": null, "arr": [1, 2]}` 的 token：
  - key → `string property`
  - 字符串 value → `string`
  - 数字 → `number`
  - `true` / `false` / `null` → `atom`
  - `-` → `operator`
  - `{ } [ ] , :` → 无 class（默认正文色）
- **Web CSS**（`public/style.css` 3476–3514 `.cm-s-cdx`，深 / 浅）：

  | token 规则 | 深色 | 浅色 |
  | --- | --- | --- |
  | `.cm-keyword` | `#c792ea` | `#8250df` |
  | `.cm-string` | `#8bd17c` | `#1a7f37` |
  | `.cm-number` / `.cm-atom` | `#f0b429` | `#b35900` |
  | `.cm-variable` / `.cm-property`（`--text-dim`） | `#c9c9cf` | `#3f3f46` |
  | `.cm-operator` / `.cm-punctuation` | `#9ba1ab` | `#57606a` |
  | `.cm-comment`（深色取 `--muted-2`，浅色由 light 规则覆盖） | `#6b6b75` | `#8b949e` |
  | `.cm-def` / `.cm-variable-3` / `.cm-type` | `#6aa8ff` | `#0969da` |

- **真实截图**：Web（浅色）`package.json` 的字符串是 `#1a7f37` 绿、`true` 是 `#b35900` 橙；
  Desktop（深色）字符串是 `#4ade80`、`true` 是正文白 —— 与上表一致。
- **补充事实**：CodeMirror 5 把 token style 的空格换成 class，JSON key 的 span 同时是
  `cm-string cm-property`。`.cm-s-cdx .cm-property` 与 `.cm-s-cdx .cm-string` 权重相同、
  `.cm-string` 写在后面，所以 **Web 当前实际渲染里 key 是字符串绿**（截图像素取样：key 与
  value 都是 `rgb(63,123,66)`）。

## 2. 决策（Ruling）

- **Ruling 1：Desktop 的语法调色板整体换成 Web `.cm-s-cdx` 的色值**（深 / 浅两套），
  不再从 Viva 主题 token（`Success` / `Chart` / `Info`）推导。`Palette` 增加 `Property`
  与 `Atom` 两个字段；`PaletteFor(dark bool)`（沿用 `model.go` 里 `webTheme(dark bool)` 的约定）。

  | Palette 字段 | 深色 | 浅色 | 对应 Web 规则 |
  | --- | --- | --- | --- |
  | `Keyword` | `#c792ea` | `#8250df` | `.cm-keyword` |
  | `String` | `#8bd17c` | `#1a7f37` | `.cm-string` |
  | `Comment` | `#6b6b75` | `#8b949e` | `.cm-comment` |
  | `Number` | `#f0b429` | `#b35900` | `.cm-number` |
  | `Atom` | `#f0b429` | `#b35900` | `.cm-atom` |
  | `Type` | `#6aa8ff` | `#0969da` | `.cm-type` |
  | `Function` | `#6aa8ff` | `#0969da` | `.cm-def` |
  | `Punctuation` | `#9ba1ab` | `#57606a` | `.cm-operator` / `.cm-punctuation` |
  | `Property` | `#c9c9cf` | `#3f3f46` | `.cm-property`（`--text-dim`） |

  Palette 是所有语言共用的，所以改完后 Desktop 的 Go / Rust / JS / JSON… 高亮色都等于 Web 的色值。
- **Ruling 2：JSON key 取 `.cm-property` 的规则值 `--text-dim`（灰），不取 Web 已被 CSS
  顺序覆盖后的字符串绿。** 用户要的是不同 token 颜色不同，而 `.cm-property` 正是 Web 对
  JSON key 的语义。本轮**不改 Web CSS**；若之后要两端像素完全一致，另开 spec 把 Web 的
  `.cm-property` 规则放到 `.cm-string` 之后（浅色还要补一条 `--text-dim` 的覆盖规则）。
- **Ruling 3：JSON 只补词法，不做完整 JS 语法**：
  - 字符串扫完整段后，看后面第一个非空白字符是不是 `:` → 是则 key（`Property`），否则
    value（`String`）；逐行判定即可（JSON 字符串不跨行）；
  - `-` 单独算 `Punctuation`（对齐 Web 的 `operator`），随后的数字算 `Number`；
  - 标识符只有整词 `true` / `false` / `null` 才着色为 `Atom`，其余不着色；
  - `{ } [ ] , :` 是 `Punctuation`；
  - 数字扫描支持小数与指数（`-12.5e3` 里的 `12.5e3` 是一个 `Number` run）。
- **Ruling 4：Markdown 里的 JSON 代码围栏同样生效**：`mdCodeClass` 把 `Property` 映射成
  `components.CodeKey`，`mdLookFor` 设置 `look.Code[CodeKey] = p.Property`；`Atom` 与
  `Number` 同色，继续走 `CodeNumber`。
- **Ruling 5：不动编辑器主题的其它颜色**（背景、行号、正文默认色、选区、diff 行底色）。
  本轮只改语法 token 的颜色。
- **Ruling 6：不改 Web UI（含 Web CSS）、不改服务端 API、不改 diff 逻辑。**

## 3. 对齐后的行为

1. JSON key 灰（`--text-dim`：#c9c9cf / #3f3f46），字符串 value 绿（#8bd17c / #1a7f37）。
2. `true` / `false` / `null` 与数字一样是橙（#f0b429 / #b35900）。
3. 数字（含负数、小数、指数）是橙；负号是标点灰。
4. `{ } [ ] , :` 是标点灰（#9ba1ab / #57606a）。
5. 其它语言的高亮色同步换成 Web 的色值（keyword 紫、type/function 蓝、comment 灰斜体、
   string 绿、number 橙、punctuation 灰）。
6. 深 / 浅主题各用一套值；切换主题后高亮随现有 `themeKey` 缓存自动重建。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/syntax/lexer.go` | `Palette` 增加 `Property` / `Atom`；`PaletteFor(dark bool)` 返回 Web `.cm-s-cdx` 色值；`line()` 增加 `json` 分支；新增 `jsonLine` 与 JSON 数字扫描 |
| `desktop/ui/syntax/lexer_test.go` | JSON token 与调色板色值测试（先写失败） |
| `desktop/ui/chat.go` | `syntax.PaletteFor(m.theme)` → `syntax.PaletteFor(m.Dark())` |
| `desktop/ui/rightpanel_view.go` | 3 处 `syntax.PaletteFor(m.theme)` → `syntax.PaletteFor(m.Dark())` |
| `desktop/ui/message.go` | `mdCodeClass` 增加 `Property → CodeKey`、`Atom → CodeNumber`；`mdLookFor` 设置 `look.Code[CodeKey] = p.Property` |
| `desktop/ui/message_test.go` | `mdCodeClass` / `mdLookFor` 映射测试（先写失败） |

## 5. 测试计划（TDD：先写失败测试，再实现）

**`desktop/ui/syntax`（新增，先红）**

1. `TestHighlightJSONTokens`：`{"key": "value", "n": -12.5e3, "b": true, "z": null, "arr": [1, 2]}`
   - `"key"` → `Property`，`"value"` → `String`；
   - `-` → `Punctuation`，`12.5e3` → `Number`；
   - `true`、`null` → `Atom`；`1`、`2` → `Number`；
   - `{ } [ ] , :` → `Punctuation`。
2. `TestHighlightJSONKeyEdgeCases`：`"a\"b": 1` 的整段 key 是 `Property`；`"a" : 1`
   中间带空格的也是 `Property`；`"a": "x: y"` 的 value 仍是 `String`；`truex` 不算 `Atom`。
3. `TestPaletteForMatchesWebUI`：深 / 浅两套的 9 个字段逐一等于 Ruling 1 表里的 hex。
4. 既有 `TestHighlightJSONNumbersAndStrings` 按新契约改写（key → `Property`）。

**`desktop/ui`（新增，先红）**

5. `TestMdCodeClassJSONRoles`：`p.Property → CodeKey`、`p.Atom → CodeNumber`、`p.String → CodeString`。
6. `TestMdLookForUsesPropertyColor`：`mdLookFor` 之后 `look.Code[components.CodeKey] == p.Property`。

**回归**

- `cd desktop && go vet ./... && go test ./...`（既有无关失败 `TestFILES01`）
- 根：`go vet ./... && go test ./...`、`node --test public/*.test.mjs`
- 构建安装 CLI + Desktop + DMG；真实窗口截图对比 Web / Desktop 同一份 `package.json`（深、浅两套）。

## 6. 验收标准

1. Desktop 打开 `package.json`：key 灰、字符串 value 绿、`true/false/null` 与数字橙、标点灰，
   色值与 Web `.cm-s-cdx` 同一套。
2. 切换浅 / 深主题后色值跟着换（深 #8bd17c / #f0b429 / #c9c9cf…，浅 #1a7f37 / #b35900 / #3f3f46…）。
3. Markdown 里的 ```` ```json ```` 围栏同样区分 key / value / atom。
4. 新增 / 更新测试全绿，上面列出的命令通过。
5. 构建安装后在真实窗口截图复核（本轮不提交推送，等确认）。

## 7. 不做的事

- 不改 Web UI / Web CSS / 服务端 / diff 逻辑（Ruling 2、6）。
- 不做完整 JSON / JSONC 语法（注释、报错恢复）。
- 不对齐编辑器正文默认色、行号、选区、diff 配色（Ruling 5）。
- 不把 JS / Go 里的属性访问、方法调用重新分类成 `Property` / `Function`（沿用现有词法）。
