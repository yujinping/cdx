# 规格：右栏设置 / 抽屉开关补 hover 底色，左栏收起换成镜像面板图标

> 状态：**已实现** · 2026-12-11 · 依据用户反馈
> 范围：`#btn-settings`、`#btn-files`、`#btn-collapse`

**一句话：** 左栏主题 / 收起 hover 有 `--panel-2` 底色块，右栏设置 / 抽屉开关 hover 是透明的；另把左栏收起的「«」换成右栏面板图标的镜像（左边窄、右边宽的方形）。

---

## 0. 现状

1. 左栏 `.mini:hover` 给 `--panel-2` 底色；右栏 `#btn-files` / `.settings-btn` 的 hover 规则显式写了 `background: transparent`，两边交互反馈不一致。
2. 两个抽屉开关图案不同：左栏是「«」双箭头，右栏是 24 viewBox 的「面板」矩形（分隔线在 x=15.5，左宽右窄）。体量与语义都不对应。

## 1. 目标 / 非目标

**目标**

1. `#btn-files:hover`、`.settings-btn:hover` 的 `background` 由 `transparent` 改为 `var(--panel-2)`，与左栏一致；边框仍透明。
2. 左栏 `#btn-collapse` 的「«」换成右栏 `#btn-files` 图标的水平镜像：

   ```html
   <svg viewBox="0 0 24 24" aria-hidden="true">
     <rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/>
     <path d="M8.5 4.5v15"/>
   </svg>
   ```

   即左边 5 单位窄条（窄的是侧栏一侧）、右边 12 单位宽区。
3. `active` / `aria-pressed` 状态、图标尺寸（16px / 1.7 描边）、位置与点击区不变。

**非目标**

- 不改顶部图标间距与边缘 16px 的布局。
- 不改手机端 `✕`。
- 不改两栏的开合逻辑。

## 2. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/index.html` | `#btn-collapse` 内容换成镜像面板 SVG |
| `public/style.css` | `#btn-files` 从透明分组里拆出 hover 底色；`.settings-btn:hover` 底色改 `--panel-2` |

## 3. 验收标准

1. 鼠标悬停右栏设置 / 抽屉开关时出现与左栏一致的 26/30px 圆角底色块，移开消失。
2. 左栏收起图标与右栏抽屉图标左右镜像，视觉大小一致。
3. 抽屉开关的 active 状态仍用强调色，不因 hover 规则被覆盖（浅色主题 active 仍透明底）。
4. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

---

## 4. 验收记录（2026-12-11）

- `#btn-files` 的透明分组拆成「base / active」与新的 `:hover { background: var(--panel-2) }`；`.settings-btn:hover` 底色由 transparent 改 `var(--panel-2)`。
- `#btn-collapse` 换成镜像面板 SVG（分隔线 x=8.5），与 `#btn-files`（x=15.5）左右对称。
- `node --test public/*.test.mjs` 129/129；`go vet ./...`、`go build -o cdx ./cmd/cdx` 通过；已安装 `/usr/local/bin/cdx`（`cdx 0.15.5`）。
- hover 底色与镜像图标待人工确认。

- 修正记录：齿轮路径实际绘制范围约 18.2/24，面板图标 17/24，同为 16px 盒时齿轮视觉偏大；`#btn-settings svg` 改为 15×15（描边随之等比变细），两者绘制尺寸约 11.4px 对齐。`node --test` 129/129、`go build` + `install` 通过。

- 修正记录（二）：15px 反而比其余图标小 1px，撤销该覆盖；`#btn-settings svg` 回到与 `.icon-btn svg` 相同的 16×16。

- 修正记录（三）：按用户要求 `#btn-settings svg` 设为 14×14，观察齿轮与抽屉面板图标的视觉平衡。`node --test` 129/129、`go build` + `install` 通过。

- 修正记录（四）：五组图标原来用了两个色阶——左栏品牌行、右栏操作按钮是 `--muted-2`，顶栏设置 / 右栏开关是 `--muted`（暗色 #737b88 vs #9b9ba4，浅色 #a1a1aa vs #71717a）。现统一为 `--muted`，hover 统一升到 `--text`；右栏开关打开时的强调色仍保留。`node --test` 129/129、`go build` + `install` 通过。

- 修正记录（五）：右栏开关不再用强调色表达打开状态。新增 `panelIcon(open)`（关闭窄条在右 `M15.5`，打开窄条在左 `M8.5`，即左栏那款镜像）；`openFilePanel` / `setFilePanel` / `restoreUiShell` 统一走 `fpSyncFilesBtn()` 换图标并同步 `aria-pressed`。`#btn-files` 的 active 色由 `--accent` 改 `--muted`，hover 仍是 `--text` + `--panel-2`。`node --test` 130/130、`go build` + `install` 通过。
