# v0.15.11 — 2026-12-14

## 图片预览补全格式支持

修复文件树里点开 SVG / AVIF / ICO / BMP 图片显示「图片无法预览」的问题：

- `/api/image` 的 MIME 白名单从 5 种补齐到与前端一致的 9 种（png / jpg / jpeg / gif / webp / svg / ico / bmp / avif），右栏预览、点击全屏与双指缩放都恢复正常。
- 工作区图片选择器（附件 / 图片入口）同步能浏览到这几类文件。
- 图片响应统一加 `Content-Security-Policy: sandbox`：SVG 本质是可执行文档，直接打开 `/api/image?path=x.svg` 时脚本不会在 cdx 源上执行；`<img>` 渲染不受影响。

## 验证

- `go test -count=1 ./...`：`TestLocalImage` 覆盖 png / svg / avif / ico / bmp 的 Content-Type 与 CSP 断言，非图片仍 415；`TestWorkspaceImages` 断言 svg 会出现在选择器列表。
- `go vet ./...`、`node --test public/*.test.mjs`（162）通过。
- 浏览器实测：`<img>` 正常渲染 10×10 SVG；同一 SVG 用普通静态服务器直接打开会执行脚本（title 变 `pwned`），走 cdx 的 `CSP: sandbox` 则不执行。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 服务器：替换 `/usr/local/bin/cdx` 后 `systemctl restart cdx`。
