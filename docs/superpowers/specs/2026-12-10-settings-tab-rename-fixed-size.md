# 规格：设置 Tab「省钱与缓存」改名「优化」；对话框尺寸固定

> 状态：**已批准并实现**（按用户当次指令）· 2026-12-10 · 只改前端 + README

**一句话：** 设置对话框第二个 Tab 改名「优化」，对话框高度改成固定值，切换 Tab 不再跳。

---

## 0. 现状

- `#tab-cost` 文案「省钱与缓存」，5 个字比「常规」宽不少，Tab 行明显一边重。
- `.settings-dialog { height: auto; max-height: 560px }`：「常规」3 行开关只撑 ~450px，「优化」内容多则顶到 560px，切 Tab 时对话框上下边缘跳动。
- `.settings-pane` 没有滚动，一旦固定高度，内容高的页会溢出。

## 1. 改动

1. `public/index.html`：`#tab-cost` 文案 → **优化**（id / aria-controls / 逻辑不变）。
2. `public/style.css`
   - `.settings-dialog`：`height: min(600px, calc(100dvh - 48px))`，`max-height` 同值。600 是「常规」在 390 宽手机上不出现滚动的下限；小屏（`100dvh - 48px`）自动降。
   - `.settings-pane` 加 `overflow-y: auto`：固定高度后内容多的页在面板内滚动；`.dialog-actions { margin-top: auto }` 仍把「完成 / 应用选中项」贴在底部。
3. `README.md`：章节与设置入口说明改用「优化」。
4. 相关文案一起改：`/help` 里的 `/cost 省钱与缓存` → `/cost 优化`，斜杠菜单 `/cost` 的说明 → 「优化配置体检」；代码注释同步。

## 2. 验收

1. 1200×800：打开设置，`#settings-dialog` 700×600；点「优化」，仍 700×600（`top` 不变）。
2. 390×844：358×600，`top=122`，`bottom=722`；「常规」`scrollHeight == clientHeight`（无需滚动），「完成」按钮底边 699 < 722。
3. 「常规」三个开关、「优化」的配置列表都能完整看到/内部滚动；切回「常规」尺寸不变。
4. `node --test public/*.test.mjs` / `go vet` / `go test` 通过。
