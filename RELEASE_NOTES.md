# v0.15.12 — 手机横屏输入区进右栏「对话」Tab

手机横屏时宽度过了 820px 断点、高度却只有 360–430px，底部输入区仍按桌面尺寸占 ~180px，消息区几乎没地方看。这一版把横屏的输入区整体挪进右栏。

## 横屏布局

- 右栏常驻，第一个 Tab 固定为**「对话」**（不可关闭、无 ✕），文件 / 变更 / 预览排在它后面。
- 底部输入区（分支栏、附件、队列、模型 / 强度 / 权限、发送、toast）整体搬进「对话」Tab 并纵向撑满；切到文件 Tab 时随 Tab 隐藏，草稿不丢，切回「对话」继续打字。
- 右栏宽 `clamp(300px, 38vw, 340px)`；左栏改 ☰ 抽屉（不改你的侧栏收起偏好）；顶栏压成一行并隐藏会话副标题。
- 横屏期间右栏不能关：右栏 ✕、折叠按钮、拖拽把手、顶栏「右侧栏」开关全部隐藏，Esc 也关不掉——否则输入区会跟着消失。
- 审批卡片仍留在左栏消息列底部，不搬进 Tab；不自动跳 Tab、不加未读点。

## 横竖屏切换

- 判定：`orientation: landscape` + `any-pointer: coarse` + `max-height: 500px`，由 JS 写 `html[data-layout="phone-landscape"]`，CSS 只认这一个开关。
- `matchMedia change` + `orientationchange`（rAF / 250ms / 600ms）+ resize / visualViewport 120ms 防抖，重复触发是幂等的。
- 转屏保持贴底状态、阅读位置和输入焦点；搬运 DOM 前先关掉右键菜单与所有下拉，浮层不会挂在被搬走的节点上。
- 退出横屏：输入区回到底部、删掉「对话」Tab、回到进入前的 Tab。进入前右栏是关的、且此刻停在「对话」→ 重新关闭；正在看文件 → 面板留着，不会从脚下被抽走。
- 「对话」Tab 和横屏强制开面板都不写 `fp-tab` / `fp-open`，下次竖屏启动仍按你自己的开合与选中 Tab 来。

## 验证

- `node --test public/*.test.mjs` 169 通过（新增 `phone-landscape.test.mjs` 6 例、`fptabs` 对话 Tab 用例）；`go test -count=1 ./...`、`go vet ./...`、`go build ./...` 全绿。
- CDP 真实 Chrome 冒烟 `docs/superpowers/smoke/landscape-chat-tab-smoke.mjs`：21/21 PASS。
  - 844×390 消息区 349px、输入框 195px；932×430 消息区 389px；667×375 消息区 334px；三档均无横向溢出。
  - 切文件再切回对话草稿保留；横→竖输入区回底部、面板恢复、消息区 606px；横屏看文件再转竖屏面板保留在「文件」；快速横↔竖只有一份对话 Tab；转屏后焦点回输入框；无脚本错误。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 服务器：替换 `/usr/local/bin/cdx` 后 `systemctl restart cdx`。
