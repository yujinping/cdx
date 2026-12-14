# v0.15.15 — 主屏 PWA 的顶栏不糊了

iPhone 主屏 App 打开新会话，顶栏「新对话」与图标总是上半截发糊，点一下左上角 ☰ 又好了；同一地址在 Safari 标签页里完全正常。这一版把这条糊带彻底压掉，顺带修掉首屏自动弹键盘的问题。

## 问题

- 现象只出现在**安装到主屏的 PWA**：冷启动后顶栏首行（标题、☰、右上角图标）上半截模糊，其余部分清晰；点 ☰ 打开左栏后立刻恢复，下次冷启动再来。
- 同一份 CSS / JS，Safari 标签页打开就是清晰的 —— 说明不是网页画错了。
- 逐轮排除：
  1. 顶栏原本挂着 `backdrop-filter: blur(8px)`，但顶栏在正常文档流里，背后只有纯色，这个滤镜没有可模糊的对象；删掉后仍糊。
  2. 让出 `env(safe-area-inset-top)` 后糊带「面积变小」但仍存在 —— 糊带比安全区更深十几个像素。
- 结论：iOS 26/27 会给安装态 PWA 的顶边自绘一层渐进模糊（progressive blur / Liquid Glass），网页侧没有开关可以关它。Safari 标签页不画这一层，所以那里正常。

## 现在怎么修

- 页面顶端放了一条真实元素压边条 `#top-strip`（不是伪元素，iOS 只认真实节点）：`position: fixed` 贴顶、高 `env(safe-area-inset-top) + 12px`、宽度满屏、**实色** `var(--bg)`、`pointer-events: none`。顶边采样到纯色，iOS 就不再叠加模糊。
- 只对 `@media (display-mode: standalone)` 生效：Safari 标签页、桌面浏览器、Android 上这条规则不参与布局与绘制，外观逐像素不变。
- `#app` 与全屏右栏在安装态内部再让 12px，顶栏首行不会被压边条盖住；抽屉原本的 `14px + 安全区` 内边距已经够。
- 顺带清掉三处 `backdrop-filter: blur(8px)`（顶栏与两处补块），启动遮罩淡出后直接 `remove()` 出 DOM，并让 `#app` / 抽屉 / 全屏右栏让出顶部安全区。
- 首屏不再自动聚焦输入框：以前没上次会话时冷启动会立刻弹软键盘、把页面顶偏；用户主动点「新对话」、⌘N 或 `/new` 仍然聚焦。

## 测试

- 新增 `public/pwa-topbar.test.mjs`（15 例）：顶栏与补块不得有 blur、遮罩必须 `remove()`、首屏不聚焦、三处顶部安全区、压边条贴顶 / 实色 / 高度 ≥6px / z-index 低于启动遮罩。
- `node --test public/*.test.mjs` 189 通过；`go build`、`go vet ./...`、`go test ./...` 全绿。
- iPhone 17 / iOS 27 主屏 App 真机验证：冷启动、重开、开关抽屉、切深浅色均不再出现糊带。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）；主屏 App 要彻底划掉再打开，才会取到新的 HTML / CSS。
- 服务器：替换 `/usr/local/bin/cdx` 后 `systemctl restart cdx`。
