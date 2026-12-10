# v0.15.2 — 2026-12-10

## 修复

- **顶栏右上角「设置 / 右侧栏」按钮与标题行不齐**。两个按钮是 `position: fixed; top: 15px`，而手机（≤820px）顶栏第一行的中心是 25px，按钮比标题低 5px；副标题为空时桌面也偏 7px。改成由 `syncTopbarHeight()` 量 `.title-wrap` 并写入 `--topbar-row1-center`，按钮 `top: calc(该值 - 15px)`：桌面有/无副标题、手机、侧栏收起、右栏展开五种状态实测中心差均为 0。按钮仍固定在窗口右上角、不随右栏开合移动；CSS 默认值（29.5px / 25px）与实测一致，首帧不跳动。
- **「会话 / 产物」tab 的底部指示条像胶囊而不是长方形**。`border-radius: 3px 3px 0 0` 与 3px 的高度相等，左右上角各成了一个 1/4 圆，DPR 2/3 的手机上放大后非常明显。改为 `border-radius: 0`：390 @3x 逐行量蓝色像素宽度全部为 87 device px（改前顶行 73、底行 87）。

## 验证

- `node --test public/*.test.mjs` 100 通过（新增 `topbar.test.mjs` 5 例）；`go vet ./...`、`go test ./...` 通过。
- 无头 Chrome 实测：1440×900（有/无副标题）、800×900、`side-collapsed`、`fp-open` 五种状态下「标题行 / 设置 / 右栏」中心离散度均为 0；指示条 375 / 390 / 480 @3x 逐行等宽。
- 本机与服务器安装后 `cdx --version` 均为 `0.15.2`。

## 升级

```
cdx stop && cdx start
```

服务器（systemd）：替换 `/usr/local/bin/cdx` 后 `systemctl restart cdx`。本次只改前端资源与版本号，无数据格式变化。
