# 规格：重做 PWA / 主屏图标（深底 `>_` 提示符）

> 状态：**已批准并实现** · 2026-12-14 · 只改前端静态资源 + 图标生成器 + 测试
> 批准：2026-12-14 — 用户「批准」，按本 spec 实现
> 范围：`public/` 下的图标资源、`index.html` 的 `apple-touch-icon`、manifest 图标条目、新增图标生成器与 Go 测试
> 来源：用户「用 pwa 的方式可以，就是图标太差了，能设计一个好看的 pwa 适配的图标吗」；三个候选（A 深底 `>_` / D 字母 C / E 亮绿底）中用户选定 **A**

**一句话：** 现有 192 图标是坏文件（整张透明、只剩右边一条），而 iOS 主屏正好读这张；同时旧图形缩到 40px 只剩一个绿方框。重画一套「深色底 + 蒜绿粗 `>_`」的图标，按平台要求导出 any / maskable / apple-touch 三种形态，并用 Go 测试把「尺寸对、不透明、安全区、manifest 与 HTML 里的引用都能落地」钉死。

---

## 0. 现状与问题

### 0.1 硬 bug：`icon-192.png` 内容错位

用 `PIL` 逐像素统计（`fg` = 与左上角像素差 > 30 的像素）：

| 文件 | 尺寸 | 非背景像素 bbox | 结论 |
| --- | --- | --- | --- |
| `public/icon-192.png` | 192×192 | `(154, 0, 192, 192)` | **只有右侧 38px 一条竖边有内容，其余全透明** |
| `public/icon-512.png` | 512×512 | `(0, 0, 512, 512)` | 正常，但四角是透明圆角 |
| `public/icon-maskable-512.png` | 512×512 | `(0, 0, 512, 512)` | 正常，但图形只占约 45%，Android 圆形遮罩下显得很小 |

`public/index.html:19` 把 `apple-touch-icon` 指向这张坏图：

```html
<link rel="apple-touch-icon" href="./icon-192.png" />
```

iOS「添加到主屏幕」优先用 `apple-touch-icon`（不读 manifest icons），所以手机上拿到的就是一张残缺图 —— 这是"图标太差"的直接原因，不只是审美问题。

### 0.2 视觉问题

- 旧图形是「圆角方框 + 描边 `< >`」：4px 描边在 64 viewBox 下太细，缩到 40px 后只剩一个模糊的绿色方框。
- 三张 any 图标带透明圆角：iOS 会把透明处渲染成黑块，Chrome 安装对话框也会露出底下的白色。

## 1. 目标 / 非目标

**目标**

1. 用一套几何参数生成全部图标：深色渐变底 + 蒜绿渐变粗 `>_`（下划线为命令提示符光标），风格延续 `#b8f24b` / `#0b0c0e` 品牌色。
2. 导出符合平台要求的资产：
   - `icon-192.png` / `icon-512.png`：`any`，**满幅不透明、不自己切圆角**（交给系统遮罩）；
   - `apple-touch-icon-180.png`：iOS 官方 180×180，不透明，供主屏使用；
   - `icon-maskable-512.png`：图形收进直径 80% 的安全圆内；
   - `favicon.svg`：同一图形的矢量版，浏览器标签页与桌面书签一致。
3. 提供可复现的生成器（纯 Go 标准库，无新依赖），改一处几何参数即可重出全部尺寸。
4. Go 测试覆盖：PNG 尺寸、全不透明、图案覆盖率与居中、maskable 安全区、manifest 图标可解析且尺寸自洽、`index.html` 的两个 icon 引用指向真实文件。
5. 修掉 0.1 的坏图：`apple-touch-icon` 改指 180 那张。

**非目标**

- 不改 manifest 的 `name` / `display` / `theme_color` 等字段，图标条目数量与用途不变（仍是 3 条）。
- 不改 `internal/web/server.go` 的静态服务与缓存策略。
- 不改 `theme-color`（`#2d2d34`）与顶栏配色。
- 不做暗色/亮色双套图标，不做 iOS 18 tinted 图标变体，不做启动图（splash）。
- 不改左栏品牌行、`.boot-mark` 等处的小图标。

## 2. 设计（A 方案）

### 2.1 几何（1024 基准单位，按比例缩放）

| 元素 | 参数 |
| --- | --- |
| 尖括号 `>` | 折线 `(0.205, 0.205) → (0.595, 0.420) → (0.205, 0.635)`，线宽 `0.122`，圆角端 + 圆角连接 |
| 光标 `_` | 线段 `(0.410, 0.745) → (0.700, 0.745)`，线宽 `0.115`，圆角端 |
| 图形占比 | `any` / apple-touch：最长边 = 画布 `60%`；`maskable`：`48%` |
| 居中 | 按图形 bbox 几何居中（非字面居中） |

### 2.2 配色

| 用途 | 值 |
| --- | --- |
| 背景渐变 | 上 `#0e1013` → 下 `#07080a`（垂直线性） |
| 图形渐变 | 上 `#d2fc7c` → 下 `#98e034`（垂直线性） |
| 辉光 | 图形 alpha 做 `σ = 2.8%×边长` 高斯模糊，亮度取 `0.30 × 模糊值²`（贴边亮、外缘快速衰减，避免 512 尺寸下出现一圈可见光晕） |

### 2.3 各尺寸产出

| 文件 | 尺寸 | 图形占比 | 用途 |
| --- | --- | --- | --- |
| `public/icon-192.png` | 192 | 0.60 | manifest `any` |
| `public/icon-512.png` | 512 | 0.60 | manifest `any`、安装对话框 |
| `public/apple-touch-icon-180.png` | 180 | 0.60 | iOS 主屏（`<link rel="apple-touch-icon">`） |
| `public/icon-maskable-512.png` | 512 | 0.48 | manifest `maskable` |
| `public/favicon.svg` | 64 viewBox | 0.60 | 浏览器标签页 |

设计稿预览（含 iOS 圆角与 Android 圆形安全区）：`docs/superpowers/specs/assets/2026-12-14-pwa-icon-candidates.png`

### 2.4 备选方案与取舍

| 方案 | 内容 | 取舍 |
| --- | --- | --- |
| **A（采用）** | 深底 + 蒜绿粗 `>_` | 与"本机 Codex 控制台"定位最贴；深浅壁纸都稳；40px 仍可辨认 |
| D | 字母 `C` + 方块光标 | 更"品牌"，但 40px 下读成 `C·`，辨识偏弱 |
| E | 亮绿整块底 + 深色 `>_` | 主屏最跳，但整块亮绿与 App 深色界面割裂，且小尺寸下绿色块过重 |

用户已选定 A。

## 3. 生成器（新增，纯标准库）

实现方式：不做 SVG 渲染，直接用 Go 写一个**距离场光栅化**：

- 每个像素点到折线/线段的距离 `d ≤ 线宽/2` 即覆盖；用 4×4 子采样做抗锯齿；
- 背景与图形都用逐像素线性渐变换算；
- 辉光用分离式盒式模糊近似高斯（三次盒式模糊，等价于二项式近似）；
- 输出 `image/png`。

目录：

```
internal/brandicon/icon.go        // 几何常量 + Render(size, Opts) *image.RGBA + 编码 PNG
internal/brandicon/gen/main.go    // go run ./internal/brandicon/gen —— 写出 public/ 下 4 张 PNG
internal/brandicon/icon_test.go   // 单元：安全区、覆盖率、居中、不透明（对内存图直接断言）
```

生成命令（写进 spec 与 `icon.go` 顶部注释）：

```bash
go run ./internal/brandicon/gen
```

`favicon.svg` 由同一组几何常量手写（4 个数字），不再由脚本生成 —— SVG 只有一处，改动时同步校验：测试断言 SVG 里的 `viewBox="0 0 64 64"` 与 `stroke-width` 存在即可，不做像素级对比。

## 4. 文件级改动

| 文件 | 动作 | 说明 |
| --- | --- | --- |
| `internal/brandicon/icon.go` | 新增 | 几何 / 渐变 / 辉光 / 抗锯齿光栅化，导出 `Render`、`EncodePNG` |
| `internal/brandicon/gen/main.go` | 新增 | 生成 4 张 PNG 到 `public/` |
| `internal/brandicon/icon_test.go` | 新增 | 光栅化单元测试（内存断言，不依赖磁盘产物） |
| `public/icon-192.png` | 重写 | 192×192，满幅不透明 |
| `public/icon-512.png` | 重写 | 512×512，满幅不透明（不再带透明圆角） |
| `public/apple-touch-icon-180.png` | 新增 | 180×180，满幅不透明 |
| `public/icon-maskable-512.png` | 重写 | 图形 48%，进 80% 安全圆 |
| `public/favicon.svg` | 重写 | 同图形的 64 viewBox 矢量版 |
| `public/index.html` | 改 1 行 | `apple-touch-icon` → `./apple-touch-icon-180.png` |
| `internal/web/pwaicon_test.go` | 新增 3 个测试 | 见 §5（独立文件，避免与其它在改的测试冲突） |

`internal/web/server.go` 的 manifest 不改（仍是 `icon-192` / `icon-512` / `icon-maskable-512` 三条），因此 `TestManifest` 里 `len(icons) != 3` 的断言原样通过。

## 5. 测试（先失败，后实现）

全部放在 `internal/web/pwaicon_test.go`，走 `httptest` 真实链路（`os.DirFS("../../public")`）；生成器自身另有 `internal/brandicon/icon_test.go` 做内存断言（不透明 / 覆盖率 / 居中 / 安全区 / fill 比例 / PNG 编码）：

1. **`TestAppIcons`** —— 对 `/icon-192.png`、`/icon-512.png`、`/apple-touch-icon-180.png`、`/icon-maskable-512.png`：
   - `Content-Type` 为 `image/png`，状态 200；
   - `png.Decode` 成功且宽高等于声明尺寸；
   - **整张 alpha 全 255**（无透明像素）—— 这条直接钉死当前的坏 192；
   - 「非背景像素」占比在 `[4%, 40%]`（挡"整张空/整张黑"；新图形实测约 13.5%，maskable 约 8.6%）；
   - 非背景像素的重心与画布中心的偏差 ≤ 边长 6%（挡内容跑偏，即本次 bug 的形态）。
2. **`TestMaskableSafeZone`** —— 对 `/icon-maskable-512.png`：
   - 所有亮像素（相对亮度 > 100）到中心的距离 ≤ `0.40 × 512`；
   - 四角像素是背景色（暗），保证满幅铺底。
3. **`TestIndexIconLinks`** —— 读 `public/index.html`：
   - `rel="icon"` 的 href 文件存在；
   - `rel="apple-touch-icon"` 的 href 文件存在，解码后为 180×180 且不透明；
   - manifest 里每个 `src` 都能在 `public/` 下读到，且解码尺寸与声明的 `sizes` 一致。

当前状态：`TestAppIcons` 在实现前必然失败 —— 现有 `icon-192.png` 的非背景像素重心在 `(173.6, 95.4)`，画布中心 `(96, 96)`，**横向偏 77.6px = 边长的 40%**，远超 6% 阈值（覆盖率 17.8% 反而在区间内，所以只靠覆盖率抓不到这个 bug，重心断言是必要的）。符合"先写失败测试"。

## 6. 验收标准

1. `go test ./...` 全绿；`node --test public/*.test.mjs` 不受影响（本次不动 JS）。
2. `go vet ./...` 通过（新增包里没有未使用导出）。
3. 手工核验：`open http://127.0.0.1:<port>/` 后浏览器标签页 favicon 为新图形；iOS Safari「添加到主屏幕」抓取 `apple-touch-icon-180.png`（可用 `qlmanage`/预览打开确认满幅、无透明）。
4. 视觉核验尺寸：192 / 512 / 180 / maskable 四张在同屏预览里颜色、比例一致，无描边毛刺或渐变断层。
5. 仓库不增加任何依赖（`go.mod` / `go.sum` 不变）。

## 7. 风险 / 备注

- 距离场光栅化与浏览器渲染（SVG）可能存在 1px 级差异；`favicon.svg` 只求"同一图形"，不追求像素一致，已在 §3 说明。
- iOS 对 `apple-touch-icon` 会自行加 22.37% 圆角遮罩，因此 PNG 必须是直角满幅、不透明；测试的"alpha 全 255"就是这条约束。
- 已有的 `icon-512.png` 曾被外部引用（README / 文档截图）？实现时 `grep` 一遍引用，只保留必要引用，不做全局改名。
