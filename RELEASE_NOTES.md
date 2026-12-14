# v0.15.13 — PWA 图标重做：主屏图标不再是坏图

装到 iPhone 主屏后图标难看，根因不是审美 —— **它当时确实是一张坏图**。这一版重画整套应用图标，并把"图标有没有画歪、是不是不透明"变成测试。

## 问题

- `public/index.html` 的 `apple-touch-icon` 指向 `icon-192.png`，而这张文件整张透明、只剩右侧 38px 一条有内容（非背景像素重心横偏 40%）。iOS「添加到主屏幕」只读 `apple-touch-icon`、不读 manifest，于是桌面上拿到的就是一张残缺图。
- 旧图形是「圆角方框 + 细描边 `< >`」，缩到 40px 只剩一个模糊绿方框。
- `any` 图标带透明圆角：iOS 把透明处渲染成黑块，Chrome 安装对话框会露出白底。

## 新图标

- 深色渐变底（`#0e1013 → #07080a`）+ 蒜绿渐变粗 `>_`（`#d2fc7c → #98e034`），下划线就是命令提示符光标；辉光亮度取模糊覆盖率的平方，贴边亮、外缘快速衰减，512 尺寸下没有明显光晕。
- 一次出齐五种形态，全部同源于 `internal/brandicon/icon.go` 的一组几何常量：

| 文件 | 尺寸 | 图形占比 | 用途 |
| --- | --- | --- | --- |
| `icon-192.png` | 192 | 60% | manifest `any` |
| `icon-512.png` | 512 | 60% | manifest `any`、安装对话框 |
| `apple-touch-icon-180.png` | 180 | 60% | iOS 主屏（新增） |
| `icon-maskable-512.png` | 512 | 48% | manifest `maskable`，进 Android 80% 安全圆 |
| `favicon.svg` | 64 viewBox | 60% | 浏览器标签页 |

- `any` 与 `apple-touch` 一律满幅不透明、直角，圆角交给系统遮罩。
- 新增生成器 `internal/brandicon`（纯标准库，无新依赖）：线段并集的符号距离场做 1px 抗锯齿，三点盒式模糊近似高斯辉光。改色改比例只动常量，然后：

```bash
go run ./internal/brandicon/gen -out public
```

## 测试

- `internal/web/pwaicon_test.go`（走真实 httptest 链路）：尺寸对、整张 alpha 全 255、覆盖率 4–40%、**图案重心偏离 ≤ 6%**（原来那张坏图横偏 40%，正是被这条挡住）、maskable 亮像素全在半径 0.40×边长 内、`index.html` 与 manifest 的每个图标引用都能取到且尺寸自洽。
- `internal/brandicon/icon_test.go`：光栅化内存断言（不透明 / 覆盖率 / 居中 / 安全区 / fill 比例 / PNG 编码）。
- `go test ./...`、`go vet ./...` 全绿；`node --test public/*.test.mjs` 174 通过。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 服务器：替换 `/usr/local/bin/cdx` 后 `systemctl restart cdx`。
- **iOS 上先前加过主屏图标的话，先删掉再重新「添加到主屏幕」**：iOS 会缓存旧的 `apple-touch-icon`，不删会继续显示那张坏图。
