# 规格：右栏图片预览补全 MIME 白名单（SVG / AVIF / ICO / BMP）

> 状态：**已批准并实现** · 2026-12-14 · 只改后端 `internal/web/attach.go` + 测试
> 验收记录：`TestLocalImage` / `TestWorkspaceImages` 先红后绿；全量 `go test ./...`、`go vet`、`node --test public/*.test.mjs`（162）通过；真实服务 GET 返回 `200 + 正确 Content-Type + CSP: sandbox`，Chrome 实测 `<img>` 渲染正常、直接打开 SVG 不执行脚本（对照普通静态服务器会执行）。
> 现象：文件树点击图片无法预览（用户报告）

**一句话：** `/api/image` 只认 png/jpg/jpeg/gif/webp 五种，前端 `IMAGE_EXTS` 认九种；把服务端白名单对齐前端，并给图片响应加 `CSP: sandbox` 防止 SVG 被直接打开时执行脚本。不做 iframe HTML 模板。

---

## 0. 证据

本机（cdx 0.15.10 运行中）实测：

```
a.png  -> 200 image/png
b.svg  -> 415 application/json; charset=utf-8
c.avif -> 415 application/json; charset=utf-8
```

- 前端 `public/app.js:2123` `IMAGE_EXTS = png jpg jpeg gif webp svg ico bmp avif`；`isImageFile()` 命中后走 `<img src="/api/image?...">`，`error` 时显示「图片无法预览」并标记不可预览。
- 服务端 `internal/web/attach.go` `imageContentTypes` 只有 `.png .jpg .jpeg .gif .webp`；`serveImageFile` 对未知扩展名直接 415。
- 同一张表还用于「工作区图片选择器」（`handleWorkspaceImages` 的 `images` 列表），所以 svg/avif/ico/bmp 在选择器里也不出现。
- 结论：不是文件树点击链路坏了，也不是 `/api/md2x/preview` 改动引起；是 MIME 白名单与前端不一致。PNG 正常，SVG/AVIF/ICO/BMP 必现。

## 1. 目标 / 非目标

**目标**

1. `imageContentTypes` 与前端 `IMAGE_EXTS` 一一对应：
   `.svg → image/svg+xml`、`.ico → image/x-icon`、`.bmp → image/bmp`、`.avif → image/avif`。
2. SVG 是**可执行文档**：直接访问 `/api/image?path=evil.svg` 会在 cdx 源上跑脚本。所有图片响应加
   `Content-Security-Policy: sandbox`（无 `allow-scripts`），保证即使被直接打开也不能执行脚本、不能读同源资源。
   `<img>` 渲染不受影响（浏览器不会在 img 里跑 SVG 脚本，这一头只防直接导航）。
3. 保持现有 20 MB 上限、`nosniff`、`private, max-age=60` 行为不变。
4. 测试覆盖：png 仍 200；svg/avif/ico/bmp 200 + 正确 Content-Type + 带 `CSP: sandbox`；`.txt` 仍 415；工作区图片选择器能把 `icon.svg` 列出来。

**非目标**

- **不做「HTML 模板 + iframe」图片预览**：iframe 不解决 415（服务端仍得给正确 MIME）；位图在 `<img>` 里已能显示，现有 lightbox 已提供点击放大与双指缩放；再加一层 iframe 只会引入高度/滚动/resize 同步问题。`<img>` + 响应级 CSP 已是更小的攻击面。
- 不支持浏览器本身不能解码的格式（tiff/heic/psd）；`.jfif` 暂不加（前端也没当成图片，会走源码视图）。
- 不收紧 `/api/image` 的工作区边界（它服务 app-server 的 imageView 绝对路径，语义是「本机任意图片」）；要收紧另开 spec。
- 不改前端任何代码。

## 2. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `internal/web/attach.go` | `imageContentTypes` 补 4 项；`serveImageFile` 统一加 `Content-Security-Policy: sandbox` |
| `internal/web/server_test.go` | `TestLocalImage` 补 svg/avif/ico/bmp 用例与 CSP 断言；`TestWorkspaceImages` 断言 svg 出现在列表里 |

## 3. 验收

```bash
go test ./internal/web/ -run 'TestLocalImage|TestWorkspaceImages' -count=1
go test ./... && go vet ./... && node --test public/*.test.mjs
```

手工：文件树点 `favicon.svg`、任意 `.avif`/`.bmp`/`.ico` → 右栏显示图片，点击进全屏可缩放；直接打开
`http://127.0.0.1:<port>/api/image?path=<workspace>/evil.svg`（内含 `<script>alert(1)</script>`）→ 不执行脚本。
