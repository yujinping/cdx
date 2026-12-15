# 移除输入框「＋」附件入口与触屏自定义编辑菜单

> 状态：已批准并实现 · 2026-12-15
> 范围：前端输入框工具区、工作区图片选择器、后端工作区图片浏览接口

**一句话：** 手机长按输入框本来就有系统原生编辑菜单，不再自造「编辑」入口；出于安全考虑直接移除输入框「＋」及背后的工作区图片选择器和浏览接口，粘贴 / 拖拽图片保持不变。

## 1. 问题与现状

- `composer-tools` 里依次是 `＋`（`#btn-attach`，打开工作区图片选择器）、`#btn-edit-text`（触屏显示，点开自绘剪切 / 复制 / 粘贴菜单）和权限下拉。
- 手机浏览器没有鼠标右键，长按输入框本来就有系统原生菜单，`#btn-edit-text` 是重复入口。
- `＋` 打开自绘图片选择器（`#attach-modal`），背后是 `GET /api/workspace-images`（列出当前工作区目录与图片）和 `GET /api/workspace-image`（按路径读取工作区图片）。出于安全考虑不保留该入口与接口。
- 粘贴 / 拖拽图片走 `addFiles()` → `POST /api/upload`（MIME 白名单、内容哈希命名、`/api/uploads/<name>` 只读图片），与 `＋` 无关。

## 2. 目标 / 非目标

**目标**

1. 删除输入框的 `＋` 按钮 `#btn-attach` 与「编辑」按钮 `#btn-edit-text`，工具区左侧只保留权限下拉。
2. 删除工作区图片选择器：`#attach-modal` HTML、对应 CSS、`attachPick` / `openAttach` / `closeAttach` / `loadAttachDir` / `paintAttach` / `paintAttachError` / `attachWorkspaceImage` / `initAttachPicker` 及其 Esc / 焦点分支。
3. 删除后端 `GET /api/workspace-images`、`GET /api/workspace-image` 及仅服务它们的辅助函数与测试；保留 `/api/image`（模型图片预览）与 `/api/upload`、`/api/uploads/*`。
4. 触屏不拦截 `contextmenu`，长按走浏览器原生菜单（含剪切 / 复制 / 粘贴）；桌面细指针下输入框右键自绘菜单保持不变。
5. 文档同步：`docs/usage.md` 删除「＋ 打开工作区图片选择器」的说明，写明触屏长按使用系统菜单、粘贴 / 拖拽图片仍可用。

**非目标**

- 不新增任何上传接口或文件上传能力（前一轮「＋ 上传图片和文件」的设想取消）。
- 不改粘贴 / 拖拽图片（`POST /api/upload`、`/api/uploads/*`）的行为、限制与存储。
- 不改任何图片查看能力：右栏图片文件预览、Markdown 预览里的图片、lightbox 全屏缩放、模型输出的 `imageView` 图片、历史消息里的粘贴图片，都走 `/api/image` 或 `/api/uploads/*`，本次不动。
- 不改 `@` 文件补全、文件树、产物、工作区、会话菜单。
- 不改桌面输入框右键菜单（剪切 / 复制 / 粘贴）。

## 3. 方案

### 3.1 移除 UI 入口

- `public/index.html`：删除 `#btn-attach`、`#btn-edit-text` 与 `#attach-modal` 整块。
- `public/style.css`：删除 `#btn-edit-text` 与 `.attach-*` / `#attach-modal` 相关规则，清理媒体查询里对 `#btn-edit-text` 的引用。
- `public/app.js`：
  - 删除 `attachPick`、`openAttach`、`closeAttach`、`loadAttachDir`、`paintAttach`、`paintAttachError`、`attachWorkspaceImage`、`initAttachPicker` 及其调用。
  - 删除 `#btn-edit-text` 点击绑定与 `aria-expanded` 复位选择器中的 `#btn-edit-text`。
  - 删除 Escape / 弹层关闭分支中对 `#attach-modal` 的判断。
  - 保留 `addFiles()`（粘贴 / 拖拽图片）、`state.images`、`paintAttachments()`、`buildInput()` 的 `localImage` 逻辑。

### 3.2 触屏原生菜单

- 在 `contextmenu` 处理里判断 `e.pointerType === 'touch'` 或 `matchMedia('(pointer: coarse)').matches`：页面级捕获监听直接返回（不 `preventDefault()`），并阻止各元素的自定义右键菜单处理，让浏览器显示原生长按菜单。
- 桌面细指针下，`#input` 右键仍打开自绘「剪切 / 复制 / 粘贴」菜单，其他自定义右键菜单不变。

### 3.3 后端删除工作区图片浏览

- `internal/web/server.go`：删除 `/api/workspace-images`、`/api/workspace-image` 路由。
- `internal/web/attach.go`：删除 `handleWorkspaceImages`、`handleWorkspaceImage`、`workspaceRoot`、`withinDir` 及只被它们使用的常量；保留 `handleLocalImage` / `imagePath` / `serveImageFile` / `imageContentType` / `imageContentTypes` 供 `/api/image` 与图片预览使用。
- `internal/web/server_test.go`：删除 / 改写两个 workspace image 的测试，断言这两个路径返回 404。

### 3.4 测试与文档

- 前端测试：先写失败断言——`public/index.html` 无 `btn-attach` / `btn-edit-text` / `attach-modal`；`public/app.js` 无选择器相关函数；触屏 `contextmenu` 不 `preventDefault`；桌面右键编辑菜单仍存在。
- Go 测试：`/api/workspace-images`、`/api/workspace-image` 返回 404；`/api/upload`、`/api/uploads/*`、`/api/image` 现有测试继续通过。
- `docs/usage.md`：删除「＋」选择器说明，补充触屏长按使用系统菜单。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/index.html` | 删除 `#btn-attach`、`#btn-edit-text`、`#attach-modal` |
| `public/style.css` | 删除按钮与选择器全部样式 |
| `public/app.js` | 删除选择器与编辑按钮代码；触屏不拦截 `contextmenu` |
| `internal/web/server.go` | 删除两个 workspace image 路由 |
| `internal/web/attach.go` | 删除 workspace image handler 与辅助 |
| `public/context-menu.test.mjs` 等 | 先写失败测试，再实现 |
| `internal/web/server_test.go` | 删除 workspace image 测试，改为 404 断言 |
| `docs/usage.md` | 更新「图片」/ 触屏菜单说明 |

## 5. Ruling

1. 用户以安全为由要求砍掉「＋」功能：直接移除按钮、选择器 UI 与后端工作区图片浏览接口，不实现任何上传菜单。
2. 用户此前确认手机长按已有系统原生菜单：触屏不保留自绘编辑菜单与「编辑」按钮；桌面右键菜单不在本次改动范围内，保持原样。
3. 粘贴 / 拖拽图片（`/api/upload`、`/api/uploads/*`、`state.images`、`localImage`）不属于「＋」功能，保持不变；如后续也要收紧再单独出 spec。
4. `@` 文件补全、`/api/image` 模型图片预览等其他功能保持不变。

## 6. 验收标准

1. 先写失败的 `node --test` 断言（无 `btn-attach` / `btn-edit-text` / `attach-modal`；触屏 contextmenu 不 `preventDefault`；桌面右键编辑菜单仍存在），实现后 `node --test public/*.test.mjs` 全绿。
2. 输入框底部工具区不再有「＋」和「编辑」按钮，只剩权限下拉（右侧模型、强度、发送不变）。
3. 手机上长按输入框出现系统原生编辑菜单，页面不拦截；桌面右键输入框仍显示自绘「剪切 / 复制 / 粘贴」。
4. 页面中没有 `#attach-modal` 及 `.attach-*` 的相关节点 / 样式 / 脚本残留。
5. `GET /api/workspace-images`、`GET /api/workspace-image` 返回 404；`POST /api/upload`、`GET /api/uploads/<name>`、`GET /api/image` 行为不变（现有测试通过）。
6. 粘贴图片、拖拽图片仍可加入附件并作为 `localImage` 发送；`@` 文件补全、文件树、产物等功能不受影响。
7. `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 与 `node --test public/*.test.mjs` 全部通过。
8. `docs/usage.md` 已更新。
