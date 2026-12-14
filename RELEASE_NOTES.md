# v0.15.14 — 手机上看得到工作区操作了

手机上左栏工作区的「置顶 / 在文件管理器中显示」一直是死路：iOS 长按不派发 `contextmenu`，行内「＋ / ✕」又只在 hover 时出现。这一版给每个工作区行加一个常驻的「⋯」，点开就是桌面右键那份菜单。

## 问题

- 工作区菜单只绑了 `contextmenu`，菜单项来自 `dirMenuItems(path, true)`（置顶 / 取消置顶、在 Finder / 资源管理器 / 文件管理器中显示）。
- iOS Safari 长按普通元素不派发 `contextmenu`；`.ws-row` 还有 `user-select: none`，连系统选择菜单也不出。
- 行内「＋ / ✕」是 `:hover` 才显示，触屏上靠 Safari 的粘滞 hover，不可靠。

结论：手机端工作区级操作实际不可达。

## 现在怎么用

- 触屏 / 窄屏（`max-width: 820px` 或 `pointer: coarse`）下，每个工作区行右侧常驻「＋ ✕ ⋯」。
- 点「⋯」按按钮位置弹出菜单，和桌面右键**同一份** `dirMenuItems()`：置顶 / 取消置顶、在文件管理器中显示。
- 点「⋯」不会展开 / 收起工作区、不会切工作区、不会收起侧栏抽屉；点菜单项、点外面、按 Esc、窗口失焦都能关闭。
- 按钮带 `aria-haspopup="menu"` / `aria-expanded`，菜单关闭时一起复位。
- 桌面鼠标交互零变化：不显示「⋯」，仍是 hover 出「＋ / ✕」+ 右键菜单。

## 测试

- 新增 `public/wsrow-menu.test.mjs`（5 例）：按钮结构与无障碍属性、点击分支的参数与 `stopPropagation`、`hideCtxMenu` 复位 `aria-expanded`、桌面隐藏 / 触屏常驻的 CSS 规则、桌面右键仍走同一个 `dirMenuItems`。
- `node --test public/*.test.mjs` 174 通过；`go test ./...`、`go vet ./...` 全绿。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 服务器：替换 `/usr/local/bin/cdx` 后 `systemctl restart cdx`。
