# Desktop 白底圆形 LOGO 图标

> 状态：**已批准 · 已实现 · 待本地目视确认** · 2026-12-31
>
> 一句话：只重做 macOS Desktop 应用图标，保持白底圆角应用底板，在中心放一个
> 重新设计的圆形 LOGO；先给四个方案选择，批准前不改生产图标。

## 1. 现状与目标

- 当前 Desktop 图标来源为 `public/icon-macos-1024.png`，由
  `internal/brandicon` 生成；`desktop/build-app.sh` 将该 PNG 转成
  `Contents/Resources/AppIcon.icns`。
- 当前 macOS 图标是深色圆角方块内放蒜绿色 `>_` 提示符。用户希望改成：
  **白底、中间为圆形 LOGO、视觉重新设计**，并先提供多个可选择方向。
- 候选对比稿：
  `docs/superpowers/specs/assets/2026-12-31-desktop-icon-whitecircle-candidates.png`
- A 非黑圆章配色稿（已否决，仅保留决策记录）：
  `docs/superpowers/specs/assets/2026-12-31-desktop-icon-whitecircle-a-colors.png`

## 2. 共同约束

- 仅改 macOS Desktop 图标；`icon-192.png`、`icon-512.png`、
  `apple-touch-icon-180.png`、`icon-maskable-512.png` 等 PWA / Web 图标保持原样。
- 继续使用 Apple macOS 图标画布：1024×1024，内容区 824×824 居中，圆角外透明；
  不改 `desktop/build-app.sh` 的 iconset / icns 流程。
- 白色圆角应用底板为 `#FFFFFF`，用极浅中性描边与透明外缘区分白底环境；不烘焙
  大面积阴影，避免与 macOS 自带投影叠加。
- 中心圆形 LOGO 必须同时在小尺寸下清楚；保留 CDX 的终端 / 提示符品牌血缘，
  但不要求只能使用原 `>_` 图形。
- 图标不能包含文字、细线、纹理或仅在 256px 以上可辨识的细节。

## 3. 候选方案

### A · 墨圆青柠（已选）

白底圆角底板中央放黑色圆形徽章，圆内保留经重新设计、加粗的蒜绿色 `>_`，
并加一圈低对比度深绿内环。它延续现有品牌识别，黑白轮廓清楚，16/32px 下最稳。

用户看过松绿、靛蓝、陶棕三个非黑圆章后，明确认为不如原 A 好看，最终选择
原始黑色圆章的 A。该选择覆盖“圆章不要黑色”的试改意见。

### B · 青柠圆章

白底底板中央放蒜绿色圆形徽章，圆内是黑色 `>_`。品牌色面积最大、最醒目，
整体更轻快；小尺寸下弱于 A 的黑白边界。

### C · 墨环留白

白底底板中央是粗黑色圆环，环内保持白底，放黑色 `>` 与青柠色 `_`。视觉最克制，
与白底融合最自然，但缩小后圆环会占用部分笔画空间。

### D · C 光标

白底底板中央是黑色圆形徽章，圆内用白色开口圆环做出字母 `C`，右侧放一颗青柠色
方形终端光标。它更像独立字母 LOGO，但与现有 `>_` 的连续性较弱。

四个方案统一采用候选稿中的白底圆角底板、相同 824 内容区与相同视觉占比。

## 4. 选择规则（Ruling）

- **Ruling 1：最终视觉方向为 A，批准后才实现。** 用户先要求试非黑圆章，比较后
  明确选择原始黑色圆章的 A；非黑版本 A1/A2/A3 不再考虑。在用户明确批准本 spec
  前，不改
  `internal/brandicon` 与 `public/icon-macos-1024.png`。
- **Ruling 2：只改 macOS 生成路径。** `brandicon.Render` 继续服务 PWA，
  `brandicon.RenderMacOS` 改为新白底圆形构图；不得顺带改 PWA 图标。
- **Ruling 3：macOS 图标仍是可复现生成物。** 不只手改 PNG；必须修改
  `internal/brandicon` 的 macOS 渲染逻辑，再用
  `go run ./internal/brandicon/gen -out public` 重新生成
  `public/icon-macos-1024.png`。
- **Ruling 4：候选稿的底板阴影只用于对比展示。** 正式图保留白底、浅描边和
  透明圆角，不复制对比稿卡片中的投影。

## 5. 文件级改动（批准后）

| 文件 | 改动 |
| --- | --- |
| `internal/brandicon/icon.go` | 重写 `RenderMacOS` 的白底、圆形中心徽章与选中 LOGO 几何；`Render` 不动 |
| `internal/brandicon/icon_test.go` | 保留 Apple 画布与透明圆角断言，新增白底、中心圆形和选中配色断言 |
| `public/icon-macos-1024.png` | 由生成器重新产出 |
| `docs/superpowers/specs/assets/2026-12-31-desktop-icon-whitecircle-candidates.{svg,png}` | spec 决策证据，不进入应用包 |

## 6. TDD 与验收

1. 先更新 `TestRenderMacOS`，使其对选中方案先失败：内容区内部为白底；中心存在
   指定颜色的圆形区域；圆内存在指定前景色的 LOGO 像素；圆外仍为白底。
2. 保留并跑通现有断言：1024×1024、824×824 居中内容区、圆角外 alpha=0、边中点
   不透明。
3. 运行 `go test ./internal/brandicon ./desktop`、根模块测试与 Desktop 回归：
   `cd desktop && go vet ./... && go test ./... && go tool viva vet`。
4. 重新生成 `public/icon-macos-1024.png` 与 `desktop/dist/cdx-desktop.app`，
   检查 `AppIcon.icns` 的 16/32/128/256/512/1024 档均可辨识，并在 Finder、Dock、
   应用切换器与浅色 / 深色桌面各看一次。
5. 用户确认本地图标效果后，才按仓库规则提交、推送、打 tag 和发版。

## 7. 不做的事

- 不改 Web / PWA 图标、Web UI、CLI 图标或服务端。
- 不改 Bundle ID、应用名、启动画面、窗口标题和侧栏品牌图形。
- 不引入图标字体、外部图片或新的构建依赖。
