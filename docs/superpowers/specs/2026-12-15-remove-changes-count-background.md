# 去掉右栏「变更」标签数字的背景

## 1. 现状与原因

- 右栏「变更」标签的数字使用 `.fp-count`，当前带 `background: rgba(255, 255, 255, 0.08)`，亮色主题还有 `:root[data-theme="light"] .fp-count { background: #eef1f4 }` 的覆盖，看起来像一个胶囊底色。
- 用户希望只保留数字本身，不要背景色。

## 2. 需求

1. 去掉「变更」标签数字的全部背景效果（暗色与亮色主题都不再显示底色）。
2. 数字的尺寸、对齐、等宽数字、未选中/选中颜色、0 时隐藏等行为保持不变。

## 3. 方案

- `.fp-count` 规则删除 `background` 声明。
- 删除亮色主题覆盖 `:root[data-theme="light"] .fp-count { background: #eef1f4 }`。
- 其余样式（`min-width`、`height`、`padding`、`font-size`、`line-height`、`text-align`、`color`、`font-variant-numeric`、`[hidden]`）以及 `.fp-tab.active .fp-count` 不变。

## 4. 文件级改动

- `public/style.css`：移除 `.fp-count` 的背景和亮色主题背景覆盖。
- `public/fpcount-style.test.mjs`（新增）：断言 `.fp-count` 无 `background`、无亮色主题背景覆盖，且保留原有排版属性。
- 本 spec。

## 5. 验收标准

1. 暗色/亮色主题下「变更」标签数字没有胶囊底色，只显示数字。
2. 未选中时为弱化文字色，选中时为正文色；0 仍隐藏。
3. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 6. Ruling

- 只改 `.fp-count` 的视觉样式，不动 DOM、计数逻辑和标签宽度/字重。
