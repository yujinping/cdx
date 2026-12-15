# v0.15.22 — 文件页工作区根行选区修复

这一版修复右侧文件页顶部「当前工作区」根行在右键时错误选中路径片段的问题。

## 修复

- **右键不再选中路径**：根行及其子节点现在和文件树行一样禁用浏览器与 WebKit 文本选择，在路径、标记或留白处右键只打开文件夹菜单。
- **原有操作不变**：左键复制完整路径、Enter / Space 复制、右键菜单和键盘菜单入口均保持原有行为；其他文本区域的选择不受影响。

## 验证

- 新增 `public/workspace-head-selection.test.mjs` 2 例；`node --test public/*.test.mjs` 274 通过。
- `go test ./...`、`go vet ./...`、`go build ./...`、`git diff --check` 通过。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 服务器：替换 `/usr/local/bin/cdx` 后执行 `systemctl restart cdx`。
