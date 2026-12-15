# 启动加载图标改用内联 SVG，固定小星星比例

## 1. 现状与原因

- 启动遮罩 `.boot-mark` 是一个 44×44 的圆角方框，里面用 Unicode 字符 `◈`（`font-size: 20px`）当作图形，外层是菱形轮廓、中间是小菱形（视觉上像小星星）。
- `◈` 的绘制比例由各平台字体回退决定：桌面浏览器的字体把图形画得较满，比例正常；手机浏览器回退到的字体里图形本身占 em 更小、内层图形更小，于是看起来「小星星相对于图标本身太小」。
- 图标尺寸、内层图形比例都不应依赖字体。

## 2. 需求

1. 启动加载界面的图标图形在手机与电脑上比例一致，不再随平台字体变化。
2. 保留当前「外菱形轮廓 + 内层实心小菱形」的造型与强调色，保留 44×44 圆角方框、脉冲动画、进度条与文字。
3. 桌面端视觉大小与现在基本一致，不把图标明显放大或缩小。

## 3. 方案

- `public/index.html` 的 `.boot-mark` 中，用内联 SVG 替换字符 `◈`：
  - `viewBox="0 0 24 24"`，`aria-hidden="true"`；
  - 外层菱形用 `fill="none"` + `stroke="currentColor"`（线宽约 1.6）描出，顶点约为 `2.5,12 / 12,2.5 / 21.5,12 / 12,21.5`；
  - 内层菱形用 `fill="currentColor"` 实心，顶点约为 `12,7 / 17,12 / 12,17 / 7,12`（直径约为外层的 45%），保证手机上小星星清晰可辨；
  - 颜色沿用 `.boot-mark` 的 `color: var(--accent)` 与 `currentColor`。
- `public/style.css`：`.boot-mark` 去掉 `font-size: 20px`；新增 `.boot-mark svg { display: block; width: 18px; height: 18px; }`（外菱形可见直径约 15px，与当前桌面端字符视觉大小接近）；`bootPulse` 动画与其余布局不变。
- 本次只针对启动加载界面 `.boot-mark`，不改新会话欢迎页 `.empty .mark` 的 `✦`。

## 4. 文件级改动

- `public/index.html`：`.boot-mark` 内 `◈` 改为内联 SVG。
- `public/style.css`：`.boot-mark` 移除 `font-size`，新增 `.boot-mark svg` 固定尺寸。
- `public/boot-mark.test.mjs`（新增）：断言 `.boot-mark` 使用内联 SVG、不再含 `◈` 字符；SVG 同时包含描边外菱形与实心内菱形；CSS 用固定像素尺寸且 `.boot-mark` 不再依赖 `font-size`。
- 本 spec。

## 5. 验收标准

1. 手机浏览器与桌面浏览器启动加载界面的图标图形比例一致，小星星不再偏小。
2. 图标仍为强调色菱形轮廓 + 内层实心小菱形，外框 44×44、圆角 12px、脉冲动画不变。
3. 桌面端图标视觉大小与当前接近（外菱形约 15px）。
4. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 6. Ruling

- 用固定几何的 SVG 代替字体字符，从根上消除平台字体差异；不采用「只给手机加 font-size」的补丁，因为那仍依赖字体且无法控制内层比例。
