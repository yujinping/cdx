# 规格：侧栏品牌行「主题 / 收起侧栏」图标放大

> 状态：**已批准并实现** · 2026-12-10 · 只改前端（`public/style.css`）
> 范围：`#btn-theme`、`#btn-collapse`、`#btn-sidebar-close` 三个图标按钮
> 验收记录：规则落地（`style.css:299`），旧覆盖已删；`node --test public/*.test.mjs` 100/100；`go vet`、`go build`、安装与 `cdx --version` 通过。本机无 GUI 会话，Chrome 与 WKWebView 均无法启动，42px / 26×26 / 17px 按 CSS 计算值核对，像素复核待人工。

**一句话：** 品牌行三个图标字形从 12–14px 提到 17px，点击区统一成 26×26 的方形且行高不变，侧栏列表位置不动。

---

## 0. 现状

```
● Codex Web        local      ☾  «        ← 桌面
● Codex Web                    ☾  ✕        ← ≤820px（« 隐藏）
```

| 按钮 | 选择器 | 现字号 | 说明 |
| --- | --- | --- | --- |
| 主题 | `.theme-btn`（`style.css:2670`） | 13px | 另有 `padding: 4px 7px`、`line-height: 1` |
| 收起侧栏 | `#btn-collapse`（`style.css:3112`） | **12px** | 把 `.mini` 的 14px 又覆盖小了 |
| 手机收起 | `#btn-sidebar-close` | 14px | 只继承 `.mini`，≤820px 才显示 |

三个按钮的盒高由 `.mini` 的 `padding: 2px 6px` + 行高撑出约 26px，但字形只有 12–14px，比同一行 14px 的「Codex Web」文字还小，所以看起来「针尖一样」。

---

## 1. 目标 / 非目标

**目标**

1. 三个图标字形统一 **17px**（`☾/☀`、`«`、`✕`）。
2. 点击区统一 **26×26** 方形，字形水平垂直居中，圆角 7px，悬停底色仍是方形块。
3. 品牌行总高保持 **42px 不变**（`.brand` 的 `padding: 2px 6px 14px` 不动）：`.mini` 现高约 25.7px，改成固定 26px 只差 0.3px，第一个工作区列表位置不受影响。
4. 240px 最窄侧栏不溢出：桌面只显示 2 个按钮（56px），比现状的约 51px 只多 5px；手机宽度更宽。

**非目标**

- 不改顶栏 `☰`（`#btn-menu`）、收起后的胶囊按钮、以及「工作区」行的 26px 图标。
- 不改主题切换逻辑与 `☾/☀` 字形，不引入 SVG 图标。
- 不改 `.brand` 的 padding、字号、版本号、间距。

---

## 2. 方案（已选 A）

| 方案 | 字形 / 盒 | 权衡 |
| --- | --- | --- |
| **A（推荐）** | 17px / 26×26 | 与「工作区」行 16px 字形 + 26px 盒的视觉比例一致；行高零变化 |
| B | 18px / 28×28 | 更醒目，但行高 +2px，列表整体下移 |
| C | 换 SVG 图标 | 最清晰，但要改 `app.js` 的 `textContent` 切换并新增测试，超出这次需求 |

---

## 3. 实现要点（CSS only）

`public/style.css`：

1. `.mini` 之后新增品牌行专用规则（不改全局 `.mini`）：

   ```css
   .brand .mini {
     width: 26px;
     height: 26px;
     padding: 0;
     flex: none;
     font-size: 17px;
     /* 不覆盖 display，`.only-mobile` 的显隐才继续生效 */
     line-height: 26px;
     text-align: center;
     border-radius: 7px;
   }
   ```

   注意不能用 `display: inline-flex`：`.brand .mini`（0,2,0）会压过 `.only-mobile`
   （0,1,0）的 `display: none`，把手机 ✕ 显示到桌面；改用 `line-height: 26px`
   做垂直居中。

2. 删除 `.theme-btn { padding: 4px 7px; font-size: 13px; line-height: 1; }`（`style.css:2670`，只有侧栏一处使用）。
3. 删除 `#btn-collapse { font-size: 12px; }`（`style.css:3112`，≤820px 的 `display: none` 规则保留）。
4. `#btn-sidebar-close` 不新增规则，继承 `.brand .mini` 的 17px。

`public/index.html`、`public/app.js` 不动。

---

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/style.css` | 新增 `.brand .mini`；删 `.theme-btn` 的 padding/字号覆盖与 `#btn-collapse` 的 12px 覆盖 |

---

## 5. 验收标准

1. DevTools 计算值：三个按钮 `font-size: 17px`、`width/height: 26px`、`padding: 0`；`#btn-collapse` 不再是 12px。
2. `.brand` 高度改动前后 42px（±1px），`#btn-new` 的 `getBoundingClientRect().top` 不变（±1px）。
3. 1440×900 深色/浅色截图：☾ 与 « 明显大于「Codex Web」文字；悬停底色为 26×26 方形，字形不贴边。
4. 390×844：☾ 与 ✕ 均为 17px，同一行不换行、不溢出；`«` 仍隐藏。
5. 240px 桌面最窄侧栏：品牌行不溢出（`scrollWidth <= clientWidth`）。
6. 主题按钮点击后仍是 `☾ ↔ ☀`，收起/展开侧栏行为不变。
7. `node --test public/*.test.mjs` 全绿（本次不改测试）。

---

## 6. 我自己定的点（不认同可推翻）

1. **选 17px 而不是 18px**：满足「明显变大」，又不让品牌行长高、列表下移。
2. **只放大侧栏品牌行**：顶栏 ☰ 已是 30×30 盒、16px 字形，不在这次的「太小」范围里。
3. **继续用字符字形**：`app.js` 切主题靠 `textContent`，换 SVG 会牵动逻辑和测试，收益只是清晰度。
