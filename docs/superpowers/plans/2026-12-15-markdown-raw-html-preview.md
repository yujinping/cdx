# Markdown Raw HTML Fallback Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让右栏 Markdown 文件在 md2x 不可用时，仍能安全显示受控的展示 HTML 和相对工作区图片，同时保持聊天与模型 Markdown 继续转义原始 HTML。

**Architecture:** 新增无 DOM 依赖的 `mdpreview.js`，用白名单和上下文扫描直接生成固定标签、转义文本与受校验属性；`app.js` 只在文件回退分支接入它。md2x iframe、既有 `renderMarkdown` 和所有后端接口均不变。

**Tech Stack:** 浏览器 ES modules、现有 `md.js` Markdown 能力、`node --test`、Go 静态资源与全量测试。

**Spec:** `docs/superpowers/specs/2026-12-15-cdx-markdown-raw-html-preview.md`

## Global Constraints

- 只在 `renderFileViewBody` 的 Markdown 文件同步回退分支启用安全 HTML；聊天、思考、最终答复和产物不得改用新入口。
- 不引入第三方依赖、构建步骤、iframe 或后端改动；md2x 成功路径保持现状。
- 只有 spec 第 3.2、3.3 节列出的标签和属性可输出；不生成 `style`、事件属性、表单、SVG、脚本或自定义元素。
- 原始 HTML 必须由安全构建流程直接生成，不能先插入 `innerHTML` 再清洗，也不能对已生成的 HTML 做后置替换。
- 图片只能来自登记工作区内的受支持图片文件，并通过带应用前缀的 `/api/image?path=...` 请求。
- 按 TDD 先运行失败测试；遵守用户约束，不自动提交 commit。

## Review Focus

- 代码块和行内代码中的 `<img>` 必须保持代码文字，不能被当成图片或生成节点。
- 原始 HTML 位于 Markdown 链接标签、属性值或错误闭合结构中时，不能让引号和尖括号逃出固定属性。
- 被拒绝容器（如 `script`、`svg`、`form`）内部即使夹有允许标签，整个片段也不能激活任何节点。
- 相对图片路径经过 `./`、`../`、编码路径或跨工作区边界时，请求必须指向正确的绝对图片，或完全不调用图片 URL 生成器。
- 原始 HTML 表格、图片和安全容器不能破坏既有 Markdown 段落，也不能让宽内容撑破右栏。

---

### Task 1: 安全 Markdown/HTML 回退渲染器

**Files:**
- Create: `public/mdpreview.js`
- Test: `public/mdpreview.test.mjs`

**Interfaces:**
- Consumes: `escapeHtml` and the existing supported Markdown subset from `public/md.js`; workspace root strings and current file path supplied by the caller.
- Produces: `previewImagePath(src, { fromPath, roots }) -> string | null`; `renderMarkdownPreview(source, { fromPath, roots, imageURL }) -> string`. `imageURL` is called only for an already-validated absolute image path.

- [ ] **Step 1: Write the failing renderer tests**

Add `public/mdpreview.test.mjs` using `node:test` and `node:assert/strict`. Include named cases with these assertions:

```text
preserves README image/table markup
  - `<img src="docs/assets/example.webp" width="100%">` produces an img whose src is the injected imageURL(abs path)
  - `<table><tr><td width="50%">A</td></tr></table>` keeps table/tr/td structure and allowed width
  - a top-level table is wrapped once in `.table-wrap`

renders Markdown inside an aligned safe container
  - `<div align="center">` followed by `# Title`, `**bold**`, and `</div>` keeps the div and renders heading/strong normally
  - an unsupported align value is absent while the safe tag remains

never activates unsafe markup or its contents
  - `<script><img src="x" onerror="pwn()"></script>` contains no generated script or img node
  - svg/form/iframe/custom-tag examples containing an allowed img also produce no img node
  - code fences and inline code containing `<img src=x>` keep the markup escaped as code

validates attributes and links
  - mixed-case img/onerror/style/class/id/data-* input keeps img but drops all unsafe attributes
  - quoted values containing `>` or quotes remain escaped and do not create extra attributes
  - only http/https/mailto raw anchors remain links; javascript/data/file and relative raw anchors do not

resolves only workspace images
  - `./img/a.png` and `../img/a.png` resolve from the Markdown directory when the result stays under a root
  - an absolute supported image under any root is accepted
  - `../outside.png`, a second-root escape, protocol-relative URLs, all schemes, queries/fragments, unsupported extensions, and missing src return null
  - invalid images do not call imageURL, and non-empty alt remains visible as escaped text

keeps existing Markdown security unchanged
  - `renderMarkdown('<img src=x onerror=pwn()><script>x</script>')` still escapes both tags
```

- [ ] **Step 2: Run the new test and verify it fails**

Run: `node --test public/mdpreview.test.mjs`

Expected: FAIL because `public/mdpreview.js` and the exported functions do not exist yet.

- [ ] **Step 3: Implement the tokenizer and safe renderer**

In `public/mdpreview.js`, implement the two exported signatures above. Parse the source with Markdown-aware contexts so fenced and inline code bypass HTML recognition. Recognize only the spec allowlist; parse quoted/unquoted attributes without using the browser DOM. Treat a disallowed element with its matching contents as escaped source text. Build output exclusively from normalized fixed tags, validated/escaped attributes, escaped text, and the existing safe Markdown subset. Reject paths before calling `imageURL`, and use the existing image extension set and workspace containment rules.

- [ ] **Step 4: Run focused tests and verify they pass**

Run: `node --test public/mdpreview.test.mjs`

Expected: all new assertions pass, including the unchanged `renderMarkdown` security regression.

---

### Task 2: 接入右栏文件回退视图并完成浏览器验收

**Files:**
- Modify: `public/app.js` in `renderFileViewBody`'s Markdown fallback branch
- Modify: `public/style.css` for `.fp-file-md` image/table constraints
- Test: `public/mdpreview.test.mjs` plus browser verification in the real right pane

**Interfaces:**
- Consumes: `renderMarkdownPreview(source, { fromPath, roots, imageURL })` from Task 1.
- Produces: the file fallback's safe HTML string; `imageURL` adds the existing application base and `/api/image?path=<encoded absolute path>`. No other `renderMarkdown` call site changes.

- [ ] **Step 1: Add a regression assertion for the app's intended image URL shape**

Extend the renderer test with an assertion that a validated path can be passed to an injected URL builder shaped like `withBase('/api/image?path=' + encodeURIComponent(abs))`; the resulting `src` is encoded once and contains the application base. This test fails until the renderer callback contract is wired as specified.

- [ ] **Step 2: Wire only the Markdown file fallback branch**

Import `renderMarkdownPreview` in `public/app.js`. Replace only the `body.innerHTML = ... renderMarkdown(text)` assignment inside the `if (md && !tab.raw)` branch with the new Renderer call, passing `tab.path`, `workspaceRoots()`, and the existing base-aware `/api/image` URL builder. Leave the initial `renderMarkdown` import and every chat/agent call site unchanged. Keep `highlightRenderedCode` and the asynchronous `upgradeToMd2x` flow in place.

- [ ] **Step 3: Add scoped fallback styles**

In `public/style.css`, constrain images under `.fp-file-md` to the available width while preserving aspect ratio, and ensure raw tables do not expand the panel beyond the existing `.table-wrap` scrolling behavior. Do not add selectors that affect chat Markdown.

- [ ] **Step 4: Run frontend and backend regression suites**

Run:

```bash
node --test public/*.test.mjs
go test ./...
go vet ./...
go build -o /tmp/cdx ./cmd/cdx
```

Expected: all commands exit 0; every existing md2x and Markdown-using agent test remains green.

- [ ] **Step 5: Verify both fallback and md2x paths in a browser**

Force fallback with `MD2X_BIN` pointing to a nonexistent file, restart the temporary app, and verify in the real right pane: README local images load with `naturalWidth > 0`, raw tables render and scroll inside their container, a dangerous script/onerror fixture creates no dangerous DOM or execution marker, and the same fixture in chat remains literal text. Resize the pane and switch theme without breaking layout. Then restore md2x and confirm the same file still upgrades to the existing sandbox iframe. If no browser session is available, record the exact commands and fixture paths needed for the user to perform this check; do not claim it passed.

- [ ] **Step 6: Self-review against the approved spec**

Compare the diff with every item in spec sections 1, 3, 4, and 5. Confirm no unrelated call site, backend file, md2x path, dependency, or formatting-only change was introduced. Record browser evidence or the remaining manual checks in the final response.
