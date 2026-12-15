# v0.15.17 — Safari PWA 的滚动条回到右侧栏里

在 macOS Safari 安装态 PWA 中打开文件树或 Markdown 预览，长内容的滚动条会变成整个页面的滚动条，甚至把对话输入框挤到屏幕外。这一版把右侧栏重新约束在应用可视区内，长内容只在自己的区域里滚动。

## 问题

- 右侧栏已经不再按整个视口计算高度，但作为 Grid 子项仍保留 `min-height: auto`。
- `#app` 没有显式行轨道，右侧栏所在的隐式 `auto` 行会参考内容的最小高度；文件树或文档越长，整行越高。
- 行高一旦超过 `#app` 的固定高度，右栏、主区和底部输入框会被一起推到视口外，根滚动条因此出现。
- 这不是缓存或安装未生效：服务端返回的是新 CSS，Service Worker 也不缓存静态资源。

## 修复

- 桌面普通右侧栏增加 `min-height: 0`，内容不再能反向撑大 Grid 行。右栏仍用 `align-self: stretch` 贴合 `#app`，底部与输入区一起停在可视区底边。
- 文件树、变更列表和 Markdown / 源码预览继续由各自的滚动容器处理长内容，滚动条留在侧栏内部。
- 不给右栏设置 `overflow: hidden`，避免裁掉伸出左缘的拖拽手柄。
- 规则仍排除全屏右栏和手机横屏；这两套布局的高度模型不变。

## 测试

- `public/right-panel-layout.test.mjs` 新增回归断言：桌面普通右栏必须有 `min-height: 0`，且不能用 `overflow: hidden` 掩盖问题。
- 长文件树可控复现中，Grid 行高从 8281.64px 收回到 788px，右栏与输入区底边从 8293.64px 回到 800px，文件树内部滚动正常。
- `node --test public/*.test.mjs` 193 通过；`go vet ./...`、`go test ./...`、`go build` 通过；macOS Safari PWA 已人工复测通过。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己），再刷新或重开 Safari PWA。
- 服务器：替换 `/usr/local/bin/cdx` 后执行 `systemctl restart cdx`。
