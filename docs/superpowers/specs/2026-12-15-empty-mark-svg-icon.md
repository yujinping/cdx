# 新会话欢迎页星形图标改用内联 SVG

## 1. 现状与原因

- 新会话欢迎页 `.empty .mark` 是一个 42×42 圆角方框，里面用 Unicode 字符 `✦`（`font-size: 18px`）作为四角星图标。
- 和启动图标 `◈` 一样，`✦` 的字形比例由平台字体决定：桌面浏览器比例正常，手机浏览器回退字体里星形偏小。

## 2. 需求

1. 新会话欢迎页的星形图标在手机与电脑上比例一致，不再随平台字体变化。
2. 保留 42×42 圆角方框、`--panel-2` 背景、`--text-dim` 颜色与四角星造型。
3. 桌面端视觉大小与现在基本一致。

## 3. 方案

- `public/app.js` 的 `EMPTY_HTML` 中，`.empty .mark` 的 `✦` 换成内联 SVG：
  - `viewBox="0 0 24 24"`，`aria-hidden="true"`，`fill="currentColor"`；
  - 四角星路径 `M12 2Q13 11 22 12Q13 13 12 22Q11 13 2 12Q11 11 12 2Z`（四边内凹的星芒，顶点在 2/22，约满 viewBox）。
- `public/style.css`：`.empty .mark` 去掉 `font-size: 18px`；新增 `.empty .mark svg { display: block; width: 18px; height: 18px; }`，其余外框样式不变。
- 不改思考块等其它位置的 `✦` 字符。

## 4. 文件级改动

- `public/app.js`：`EMPTY_HTML` 的 `.empty .mark` 改用内联 SVG。
- `public/style.css`：`.empty .mark` 移除 `font-size`，新增 `.empty .mark svg` 固定尺寸。
- `public/empty-mark.test.mjs`（新增）：断言 `EMPTY_HTML` 的 `.mark` 使用内联 SVG 且不含 `✦`；路径为当前色填充的四角星；CSS 用固定像素尺寸且 `.empty .mark` 不再依赖 `font-size`。
- 本 spec。

## 5. 验收标准

1. 手机与桌面新会话欢迎页的星形图标比例一致，手机上不再偏小。
2. 外框 42×42、圆角 12px、背景/颜色不变；星形为当前色四角星。
3. 桌面端视觉大小与当前接近。
4. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 6. Ruling

- 与启动图标 `◈` 的处理保持一致：用固定几何 SVG 代替字体字符，不采用手机端单独放大 `font-size` 的补丁。
