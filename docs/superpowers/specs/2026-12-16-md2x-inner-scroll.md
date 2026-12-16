# md2x 预览改为 iframe 内滚动，去掉数万像素的超高图层

> 状态：**已回滚** · 2026-12-16（用户反馈白边、无纵向滚动条、症状仍在；根因判断不成立） · 改 `internal/web/md2x.go`、`public/app.js`、`public/style.css` 及测试
> 一句话：不再把整篇文档高度写回 iframe；iframe 固定为右栏可视区大小、自己滚动，Safari 不再合成一个几万像素高的图层。

## 1. 现象（用户报告，macOS Safari PWA）

- 右栏全屏预览 Markdown（md2x）后，顶栏 tab 和图标（刷新 / 恢复 / 关闭）的 hover 动画卡顿；有时 hover 仍然不生效。
- 上一轮 `2026-12-16-fp-full-safari-hit-test.md` 的层级/裁切修复只压住了遮挡，没有解决卡顿和偶发失效。

## 2. 根因

- 当前 md2x 预览把整篇文档撑成一个 iframe：服务端注入 `html{overflow-y:hidden}`（`internal/web/md2x.go:104`），前端收到 `md2x:height` 后写 `frame.style.height`（`public/app.js:3836-3839`），父级 `.fp-view-body` 滚动。
- 长文档 iframe 高 3 万像素以上（`2026-12-15-md2x-webkit-height-feedback.md` 实测 33410px）。WebKit 需要合成/重绘一个远超视口的大 iframe 层，滚动和 hover 时重绘范围大，表现为卡顿、hover 偶发丢失。
- 这是 2026-12-15 方案（用父级滚动 + 注入 `overflow-y:hidden` 打断滚动条宽度反馈）的副作用：反馈环没了，但超高图层的问题留下了。

## 3. 方案

让 iframe 自己滚动，父级不再滚动它：

1. `internal/web/md2x.go`：删掉 `md2xFrameCSS` / `injectMd2xFrameCSS` 及调用，md2x 输出的 HTML 原样返回（仍保留调色板注入、CSP、超时、缓存）。
2. `public/app.js`：
   - `upgradeToMd2x` 创建的 iframe 不再由 `md2x:height` 改高度（`md2x:height` 收到后忽略；其它 `ready` / `link` 消息不变）。
   - 预览仍是「先基础 Markdown，再升级 md2x iframe」，回退路径不变。
3. `public/style.css`：
   - `.fp-view-body.has-md2x { padding: 0; overflow: hidden; }`
   - `.fp-md2x-frame { display: block; width: 100%; height: 100%; border: 0; background: transparent; }`
   - 其它预览（普通 Markdown 回退、源码、代码视图）的滚动方式不变。
4. 上一轮的 `.fp-tabs` 层级 / `.fp-pane` 裁切 / `.fp-view-body` 隔离规则保留（作防御）。

为什么不保留父级滚动、只限制高度：限制高度到某个固定值会同时出现「超出部分截断」或「有时父级滚、有时自己滚」两套滚动条；统一交给 iframe 滚动最简单，也和浏览器的原生滚动性能一致。

注意：当时注入 `html{overflow-y:hidden}` 是为了消除「iframe 高度变大 → WebKit 滚动条占宽 → 内容折行 → 高度再变」的反馈环；本方案不再回写高度，这个环不存在了，所以可以去掉注入。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `internal/web/md2x.go` | 删除 `md2xFrameCSS`、`injectMd2xFrameCSS` 及其调用；不再注入 `data-cdx-frame` 样式 |
| `internal/web/md2x_test.go` | 替换原有断言注入 `html{overflow-y:hidden}` 的测试：断言输出不含 `data-cdx-frame`，且调色板等其它注入不变 |
| `public/app.js` | `initMd2xBridge` 不再用 `md2x:height` 设置 `frame.style.height`（可删该分支）；`upgradeToMd2x` 不再给 frame 设内联高度 |
| `public/style.css` | `has-md2x` 时 `.fp-view-body` `overflow: hidden`；`.fp-md2x-frame` 高度 100% |
| `public/right-panel-layout.test.mjs` | 新增断言：`has-md2x` 规则 `overflow: hidden`、iframe 规则 `height: 100%`；保留上一轮层级断言 |
| 本 spec | — |

## 5. 验收

1. 手工（macOS Safari PWA）：右栏预览长 Markdown（md2x iframe 生效）→ 全屏 → 在文档里上下滚动并停留 → hover 顶部三个图标和标签切换，无卡顿、无失效；单击一次「恢复窗口」即恢复。
2. 滚动在 iframe 内正常：滚轮 / 触控板 / 拖滚动条能滚到文末；代码块横向滚动正常；链接点击仍走 `md2x:link`；主题切换（亮/暗）仍生效。
3. 回退路径不变：md2x 不可用 / 超时时仍显示基础 Markdown 渲染，父级 `.fp-view-body` 照常滚动。
4. 非全屏右栏、Chrome 桌面、手机窄屏 / 横屏不回归；手机横屏的「对话」Tab 使用另有规则。
5. `node --test public/*.test.mjs`、`go test ./...`、`go vet ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 6. Ruling

- 用「iframe 内滚动」取代 `2026-12-15-md2x-webkit-height-feedback.md` 的「父级滚动 + 隐藏根滚动条」方案；旧 spec 仍保留作历史记录，其注入规则改由本 spec 删除。
- 不按浏览器分支：Chrome 与 Safari 统一走 iframe 内滚动，减少两套行为。
- 不改 md2x 上游输出与协议，只改 cdx 的前端高度处理和服务端注入。

## 7. 验收记录（2026-12-16）

- 先红后绿：`internal/web/md2x_test.go` 改为断言不再注入 `data-cdx-frame`；`public/right-panel-layout.test.mjs` 新增断言（`has-md2x` `overflow: hidden`、iframe `height: 100%`、`app.js` 不再处理 `md2x:height`）。改实现前失败、改后通过。
- `node --test public/*.test.mjs`：347 pass，0 fail。
- `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 已安装 `/usr/local/bin/cdx`，`cdx --version` → `cdx 0.16.6 (codex web)`。
- 待人工：手动重启 cdx 后，在 macOS Safari PWA 里复测全屏长 MD 的滚动、hover、恢复按钮。
