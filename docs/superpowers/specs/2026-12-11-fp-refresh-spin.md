# 规格：文件栏刷新按钮加旋转反馈

> 状态：**已实现** · 2026-12-11 · 依据用户反馈「点一下好像没反应」
> 范围：`#fp-refresh`

**一句话：** 刷新本身是异步的，成功后界面不一定有可见变化；点击期间让图标旋转，并保证最短 0.5s，给出明确反馈。

---

## 0. 现状

- `#fp-refresh` 内容是一个 `↻` 文本字形，点击直接 `refreshActiveFpTab()`，无 loading 状态。
- 文件页走 `refreshFileTree(..., { force: true })`，本机很快返回；内容没变时用户看不到任何变化。
- `↻` 是字形，旋转只能转整个按钮，会把 hover 底色块一起转。

## 1. 目标 / 非目标

**目标**

1. `#fp-refresh` 改用 16px 线条 SVG（与同排全屏 / 关闭一致），沿 viewBox 中心旋转。
2. 点击时加 `.spinning`：图标 0.7s/圈 匀速旋转；请求结束即停，但至少转够 0.5s。
3. 旋转期间重复点击直接忽略；失败仍 toast 提示。
4. `prefers-reduced-motion: reduce` 时不旋转（仍保留最短等待，避免重复触发）。

**非目标**

- 不改 `refreshActiveFpTab` 的刷新逻辑与各 tab 行为。
- 不换全屏 / 关闭图标。

## 2. 方案

`public/index.html`：`↻` 换成 rotate-cw 线条 SVG。

`public/style.css`：

```css
@keyframes fpSpin { to { transform: rotate(360deg); } }
#fp-refresh.spinning svg { animation: fpSpin 0.7s linear infinite; }
@media (prefers-reduced-motion: reduce) { #fp-refresh.spinning svg { animation: none; } }
```

`public/app.js`：点击处理器包成 async，加/去 `.spinning`，记录 `Date.now()`，`finally` 里补足 500ms。

## 3. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/index.html` | `#fp-refresh` 字形改 SVG |
| `public/style.css` | `fpSpin` 关键帧 + `.spinning` 规则 + 减弱动效覆盖 |
| `public/app.js` | 点击处理器加旋转状态与最短 0.5s |

## 4. 验收标准

1. 点击刷新后图标立即开始旋转，请求结束后停止；本地快速返回也至少可见半秒。
2. 旋转期间再点不会叠加请求；失败照常 toast。
3. 图标尺寸 16px、与全屏 / 关闭图标视觉一致；hover 底色块不跟着旋转。
4. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 5. 我自己定的点（不认同可推翻）

1. **最短 0.5s**：低于约 200ms 的旋转人眼几乎看不到，等于没有反馈。
2. **旋转 SVG 而不是按钮**：按钮有 26×26 的 hover 底色块，整体旋转会把方块转起来。
3. **忽略旋转期间的点击**：避免排队触发多次刷新。

---

## 6. 验收记录（2026-12-11）

- `#fp-refresh` 改为 rotate-cw SVG（16px、stroke 1.7）；`.spinning` 时 `fpSpin 0.7s linear infinite`，减弱动效下关闭。
- 点击处理器加旋转、最短 500ms、旋转中忽略重复点击。
- `node --test public/*.test.mjs` 130/130；`go build -o cdx ./cmd/cdx` 通过；已安装 `/usr/local/bin/cdx`（`cdx 0.15.6`）。
- 旋转反馈待人工确认。

- 修正记录：本机 macOS 开启了「减少动态效果」（`reduceMotion=1`），原先 `prefers-reduced-motion: reduce` 会把旋转关掉，正是「点了没动效」的原因；刷新属必要反馈，已删除该降级，任何设置下都旋转。`node --test` 130/130、`go build` + `install` 通过；运行中的 cdx 需手动重启才会加载新资源。

- 修正记录（二）：真正的屏蔽来自 `style.css:2342` 的全局 `@media (prefers-reduced-motion: reduce) { * { animation: none !important } }`，它连特异性更高的 `#fp-refresh.spinning svg` 也压掉（运行中的 `.spin` 之前就是靠 `!important` 例外放行的）。现按同样方式加例外：`#fp-refresh.spinning svg { animation: fpSpin 1.2s linear infinite !important }`，减弱动效下放慢到 1.2s/圈。
