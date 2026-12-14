# 规格：手机 PWA 冷启动时顶栏发糊

> 状态：**已批准并实现（两轮）**
> 后续：两轮均未彻底解决，第三轮（顶部实色压边条）见 `2026-12-14-ios27-pwa-top-blur.md`，已真机验证通过。 · 2026-12-14 · 只改 `public/style.css`、`public/app.js`，新增一个前端测试
> 批准：2026-12-14 — 用户「是 iPhone，按照你的想法处理，批准」（含 Ruling 3：桌面首屏一并不聚焦）
> 第二轮回流：第一轮改动装好后用户仍报「新会话三个字的上半部分是模糊的，顶栏图标的上半部分也是模糊的」——
> 关键新信息是「只有最上面一条带糊、下半截清晰」，据此追加第 8 节（iOS 状态栏安全区），批准依据同上。
> 范围：顶栏渲染（去掉没有对象的 `backdrop-filter`）、启动揭幕收尾、首屏自动聚焦
> 来源：用户「当前 pwa 应用在手机上，初次打开时，新会话界面顶部是模糊的，有点奇怪，点击左上角的左栏按钮后模糊消失」

**一句话：** 顶栏上的 `backdrop-filter: blur(8px)` 完全没必要（任何布局下都没有内容从它下面滚过），在 iOS WebKit 冷启动、启动遮罩淡出之后会留下一个没被重绘的模糊层；顺手去掉首屏把焦点塞进输入框的行为（它在手机上会直接把键盘弹起来、把页面顶偏），两处一起修。

---

## 0. 现状与问题

### 0.1 顶栏的 blur 没有可模糊的对象

`public/style.css:533`：

```css
#topbar {
  background: var(--topbar-bg);          /* rgba(45,45,52,.82)，与 --bg #2d2d34 同色 */
  -webkit-backdrop-filter: blur(8px);
  backdrop-filter: blur(8px);
}
```

但 `#topbar` 在**所有**布局里都排在正常文档流里：

| 布局 | 结构 |
| --- | --- |
| 桌面 / 手机竖屏 | `#main { display:flex; flex-direction:column }` 的第一个子元素，下面才是滚动容器 `#messages` |
| 手机横屏 | `#app` 网格第 1 行（`grid-template-rows: var(--topbar-h) 1fr`） |

`#messages` 是独立的滚动容器，没有负 margin、没有 `top: var(--topbar-h)` 之类的“滑到顶栏下面”写法，所以**从来没有内容从顶栏背后经过**。顶栏背后永远是 `--bg` 纯色，blur 的输入恒定不变 —— 它只在四种情况下有害：iOS WebKit 把这一层合成错了。

另外 `--topbar-bg`（`.82` 透明）叠在 `--bg` 上合成结果就是 `--bg` 本身（深色主题完全相等，浅色主题差 1/255）。也就是说**去掉 blur 后像素级外观不该有任何变化**。

同样带 `blur(8px)` 的两处「顶栏补块」也没有对象，一起处理：

- `public/style.css:3517` 起：`@media (min-width: 821px) { body.fp-open:not(.fp-full)::after { ... backdrop-filter: blur(8px) } }`
- `public/style.css:4059` 起：`html[data-layout="phone-landscape"] body.fp-open:not(.fp-full)::after { ... blur(8px) }`

### 0.2 为什么只在“初次打开”糊、点一下左栏按钮就好

冷启动的合成顺序是唯一的：

1. `#boot`（`position:fixed; inset:0; z-index:200`，`public/style.css:3428`，`public/index.html:28`）盖住整页；
2. `maybeFinishBoot()` → `hideBoot()`（`public/app.js` L318 附近）加 `.boot.done{opacity:0}`，0.35s 过渡，450ms 后 `hidden = true`；
3. 遮罩消失后，下层带 `backdrop-filter` 的 `#topbar` 需要重新采一次 backdrop。WebKit 在这里没有失效那一层：顶栏继续显示淡出瞬间的快照，看上去就是“顶部一块糊的”；
4. 点左上角 ☰ → `showSidebar(true)`：`#sidebar` 滑入（`transform` 过渡）、`#backdrop`（`z-index:19`，自身也带 `blur(2px)`）由 `hidden` 变为显示 —— 这一串必然触发整页重合成，顶栏那一层被重建，糊就消失了。

这也解释了为什么 Chrome 复现不出来：headless Chrome 390×844 冷启动截图（`/tmp/cdxshot/01-initial.png`）顶栏是清晰的。这是 WebKit 合成层的问题，不是我们画错了。

### 0.3 附带问题：首屏自动聚焦 → 键盘弹起 → 页面被顶偏

`newThread()`（`public/app.js:1957`）末尾有一句无条件聚焦：

```js
$('#input')?.focus();
```

`boot()` 在“没有上次会话”时调用的正是它（`public/app.js:413`：`if (!state.threadId) newThread(false)`）。所以**新会话**这个状态下冷启动会立刻聚焦输入框。iOS 模拟器实测（iPhone 14 / iOS 16.2）：页面启动后键盘直接弹起，Safari 把页面整体上移，顶栏被推出视野，只剩「让 Codex 动手」和输入框。

这既是“初次打开有点奇怪”的一部分，也是让 0.2 更容易撞上的触发器（视口变化 → 再多次重合成请求）。恢复已有会话（`resumeThread`）不聚焦，所以只有新会话界面会这样 —— 与用户描述的“新会话界面”完全对上。

### 0.4 环境假设（Ruling 1）

用户只说“手机上”。按现象（Chrome 复现不出、点按钮即消失）判断为 **iPhone 主屏 standalone PWA**。本 spec 的修法不依赖平台判断：删掉一个没有作用的滤镜，Android / 桌面同样受益，不加任何 UA 分支。

---

## 1. 目标 / 非目标

**目标**

1. 冷启动揭幕完成后，顶栏标题、会话 / 产物 tab 都是清晰的一帧，不再出现整块模糊；打开再关掉左栏后也不复现。
2. 冷启动不再自动聚焦输入框、不弹软键盘，页面不被顶偏。
3. 桌面端外观与行为逐像素不变（顶栏背景色、blur 视觉、首屏自动聚焦都保留）。
4. 用测试把这三条钉住，防止以后有人“顺手把 blur 加回来”。

**非目标**

- 不动 `#backdrop`（`blur(2px)`）、`.modal`（`blur(1px)`）、`.settings-modal`（`none`）：它们有真实的叠层对象（抽屉、对话框打开时的背景），且打开/关闭本身就是一次重合成，不在这条链路上。
- 不改 `--topbar-bg` 的颜色值、不改 `--topbar-h` / `--topbar-row1-center` 的测量逻辑。
- 不改 manifest / `theme-color` / `apple-mobile-web-app-*`（本次不引入状态栏适配，见 Ruling 2）。
- 不改手机横屏的布局与右栏常驻逻辑。
- 不发版：不动 `internal/version/version.go`、`CHANGELOG.md`、`RELEASE_NOTES.md`。
- 不改后端（`internal/web/**`）——`Cache-Control: no-store` 已经是我们要的行为，重新打开 PWA 就能拿到新资源。

---

## 2. 设计

### 2.1 A：删掉顶栏的 `backdrop-filter`

- `public/style.css:533` 的 `#topbar` 规则：删掉 `-webkit-backdrop-filter` / `backdrop-filter` 两行，其余（`background`、`border-bottom`、padding）原样保留。
- 两处顶栏补块 `::after`（L3517、L4059）同样删掉这两行；它们的用途只是“把右栏上方那块补成顶栏底色”，颜色来自 `background: var(--topbar-bg)`，与滤镜无关。
- 加一条注释说明为什么这里不能有 blur（“顶栏在文档流里，下面没有内容经过；WebKit 会留下残留模糊层”），防止回归。

### 2.2 B：启动遮罩收尾时整块移出 DOM

`hideBoot()` 现在只做 `el.hidden = true`。改成淡出结束后直接从 DOM 摘掉：

```js
function hideBoot() {
  const el = $('#boot');
  if (!el) return;
  el.classList.add('done');
  setTimeout(() => el.remove(), 450);
}
```

- `.boot[hidden] { display:none }` 保留无用，但 `showFatal()`（`public/app.js` L260 附近）仍用 `boot.hidden = true`，规则留着。
- `remove()` 比 `hidden` 多一层保险：节点离开树一定触发下层重绘；而 `maybeFinishBoot` 有 `state.ready` 守卫，`hideBoot()` 只会走一次。
- 不缩短 0.35s / 450ms 的时间（弱网下这段淡出是“服务端就绪”的唯一反馈）。

### 2.3 C：首屏不抢焦点，用户主动新建仍聚焦

`newThread()` 增加一个显式开关，默认保持原行为：

```js
function newThread(clearStorage = true, { focus = true } = {}) {
  ...
  if (focus) $('#input')?.focus();
}
```

`boot()` 里唯一一处改为：

```js
if (!state.threadId) newThread(false, { focus: false });
```

- 用户主动路径（☰ 里的「新对话」、⌘N、`/new`、归档后自动新建等）全部保持聚焦：那是明确的输入意图。
- 桌面首屏也变成不聚焦了 —— 这是本次**唯一**一处有意的桌面行为变化。取舍：首屏抢焦点在桌面同样会让滚轮 / 键盘莫名其妙落到输入框，且服务端没就绪前打字也不会更快；用户点一下输入框的代价远小于手机上半个屏幕被键盘盖住。如果用户更希望保留桌面首屏聚焦，就在 A/B 之后另开 spec 加“粗指针才跳过”的判定（见 Ruling 3）。

---

## 3. 回归测试（先红后绿）

新增 `public/pwa-topbar.test.mjs`，沿用 `boot.test.mjs` / `phone-landscape.test.mjs` 读源码断言的写法：

1. `#topbar` 规则块里没有 `backdrop-filter`（含 `-webkit-` 前缀）。
2. 两处顶栏补块（桌面 `body.fp-open:not(.fp-full)::after`、横屏同选择器）没有 `backdrop-filter`。
3. `--topbar-bg` 仍然有定义，且 `#topbar` 仍有 `background: var(--topbar-bg)`（保证只删了滤镜、没删颜色）。
4. `.boot` 仍有 `opacity 0.35s` 过渡与 `.boot.done`（保证只改了摘除方式）。
5. `hideBoot()` 里出现 `el.remove()`（而不是只有 `hidden`）。
6. `newThread` 签名带 `{ focus = true } = {}`，函数体内是 `if (focus) $('#input')?.focus()`，且 `boot()` 的调用是 `newThread(false, { focus: false })`。

实现顺序：先写测试并确认 `node --test public/pwa-topbar.test.mjs` 失败（4 条以上红），再改 CSS / JS 至全绿。

---

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/style.css` | `#topbar` 删两行 `backdrop-filter` + 注释；两处顶栏补块 `::after` 同样删两行 |
| `public/app.js` | `hideBoot()` 用 `el.remove()`；`newThread()` 增加 `{ focus }` 选项；`boot()` 传 `{ focus: false }` |
| `public/pwa-topbar.test.mjs`（新） | 上述 6 条静态断言 |
| 本 spec | — |

---

## 5. Rulings（按最保守解释）

1. **环境假设**：按 iPhone standalone PWA 定位；不加平台分支，改动是平台中立的。
2. **不碰 iOS 状态栏**：不加 `apple-mobile-web-app-status-bar-style` / `safe-area-inset-top`。现有页面没有任何安全区内边距，若状态栏真的盖在内容上，用户会先抱怨“按钮被挡住”而不是“糊”。这条留作下次真机复现后的独立 spec。
3. **桌面首屏一并不聚焦**（见 2.3）：实现最简单、不加设备判定；如果你要求桌面保持原样，我改成 `{ focus: !coarsePointer() }` 并把测试对应调整。默认按“一并修”执行。
4. **只删顶栏的 blur**，不删 `#backdrop` / `.modal` 的 blur —— 它们有真实对象，且改动会波及抽屉与对话框观感。
5. **不加 `transform: translateZ(0)` / `will-change` 之类的合成层补丁**：删掉滤镜后没有需要修的对象，凭空提升图层反而可能让文字栅格化变虚。
6. **不改启动遮罩的时长**，弱网下它是唯一的进度反馈。

---

## 6. 验收标准

1. **先红后绿**：`node --test public/pwa-topbar.test.mjs` 在改代码前失败，改完通过；`node --test public/*.test.mjs` 全绿。
2. `go build ./...`、`go vet ./...`、`go test ./...` 通过（后端零改动）。
3. Chrome DevTools 390×844 移动模拟冷启动（硬刷新）：
   - 顶栏标题「新对话」与「会话 / 产物」tab 清晰，与改前截图逐像素一致（只允许 blur 层的差异）；
   - 启动遮罩淡出后 `document.getElementById('boot') === null`；
   - `document.activeElement` 是 `body`，没有软键盘；
   - 点 ☰ 打开抽屉、点遮罩关闭，顶栏不跳动、`--topbar-h` 不变。
4. 桌面 1440×900：顶栏背景色、边框、“设置 / 右侧栏”按钮位置不变；打开右栏时右上角补块颜色与顶栏一致（无接缝）。
5. 手机横屏（`phone-landscape`）：顶栏单行，右栏打开时右上角补块颜色与顶栏一致。
6. **人工真机**：iPhone 主屏 PWA 冷启动，顶栏不再模糊；启动后不弹键盘。改完需重新 `go build` + `install -m 755 cdx /usr/local/bin/cdx`，**手动重启 cdx**，再在手机上重新打开 PWA（无需删除重装）。

---

## 7. 风险与回退

- 风险：某天顶栏改成 `position: sticky` 并让内容从下面滚过，那时删掉的 blur 会显得“少了毛玻璃”。缓解：2.1 的注释写明条件。
- 风险：`el.remove()` 后若有别处再次 `$('#boot')` 会拿到 `null`。已确认只有 `hideBoot()` 与 `showFatal()` 引用，后者带存在性判断。
- 回退：三处改动互相独立，任意一处单独 revert 都不会破坏其它两处。

---

# 第二轮：iOS 状态栏玻璃盖住顶栏首行

> 批准：沿用上面的用户批准语（「是 iPhone，按照你的想法处理」），第二轮只追加 CSS 的安全区内边距，不改第一轮的结论
> 回流：用户「还是一样的。新会话三个字的上半部分是模糊的，顶栏图标的上半部分也是模糊的」

## 8. 现象与第一轮为什么不够

### 8.1 先排除“没生效”

第一轮改动装进了 `/usr/local/bin/cdx`，但**运行中的进程还是旧的**：`lsof -iTCP:5299` 显示 pid 71213（`cdx run`，20:55 启动），`curl http://127.0.0.1:5299/style.css` 的 sha1 是 `2e88201b…`（git HEAD 版本），磁盘上的新文件是 `23d15fc9…`。静态资源是 `//go:embed all:public`（`assets.go:8`）编进二进制的，所以**不重启进程，手机上永远拿到旧 CSS**。这一条先要跟用户确认（`cdx restart` 或到跑 `cdx run` 的终端 Ctrl+C 再起），否则第二轮装了什么都会被旧进程挡住。

### 8.2 新信息把“整块糊”改写成“顶部一条带糊”

用户第二次的描述是「**新会话**三个字的上**半部分**是模糊的，顶栏图标的**上半部分**也是模糊的」——同一行文字上下两半清晰度不同。整块 `backdrop-filter` 残影不会切在字腰上；能切在字腰上的只有**一个横向盖在顶栏上沿的层**。iPhone 主屏 PWA 上唯一的候选就是状态栏。

证据链：

1. `public/index.html:5` 是 `viewport-fit=cover`；iOS standalone 模式下这会让**网页画到状态栏下面**（这也是 `env(safe-area-inset-*)` 存在的理由）。
2. 全站只有三处 `safe-area-inset-bottom`（`style.css:2404`、`:4087`、`:4115`），**一處 `safe-area-inset-top` 都没有**；`#app` 高度是 `100dvh`（`style.css:117`），没有减去顶部安全区。也就是说顶栏第一行（标题 / ☰ / 右上角按钮）正好压在状态栏底下。
3. iOS 26 起状态栏是 Liquid Glass：它会给**下方内容**做一层实时模糊保证图标可读。冷启动第一帧画出来之后，这层玻璃的采样可能没被刷新，于是顶栏首行留下一条“糊带”；点左上角 ☰ 会插入 `#backdrop`（`position:fixed`、自身带 `blur(2px)`）并做 `#sidebar` 的 `transform` 过渡，**必然触发整页重合成**，玻璃重新采样，糊就消失了——与用户的“点一下就好”完全对上。
4. Chrome headless / 桌面没有玻璃状态栏，`env(safe-area-inset-top)` 为 0，所以复现不出来（第一轮已用 390×844 截图验证过顶栏清晰）。

### 8.3 修法：让内容**不**画在状态栏底下

不去猜 iOS 的玻璃实现，直接把 App 整体下移一个顶部安全区：玻璃下面只剩 `body` 的 `--bg` 纯色，没有可模糊的对象，残留采样也无害。`env()` 在桌面 / Android / Safari 标签页里返回 0，等于零改动。

## 9. 设计

1. `#app { padding-top: env(safe-area-inset-top); }`（`* { box-sizing: border-box }` 已全局生效，`#app` 的 `100dvh` 总高不变，网格内容区自己缩短；`syncTopbarHeight()` 用 `getBoundingClientRect()` 实测，`--topbar-h` 自动跟着变）。
2. 手机竖屏左栏是 `position: fixed`（`@media (max-width:820px)`），**不吃 `#app` 的内边距**，单独补：`#sidebar { padding-top: calc(14px + env(safe-area-inset-top)); }`，否则抽屉里的品牌行会被状态栏压住。
3. 手机横屏左栏同样 `fixed`（`html[data-layout="phone-landscape"] #sidebar`），同样补一行（横屏 `env(top)` 通常为 0，等于无操作）。
4. 全屏右栏 `body.fp-full.fp-open .filepanel { position: fixed; inset: 0 }` 也脱离 `#app`，补 `padding-top: env(safe-area-inset-top)`。
5. **不加** `apple-mobile-web-app-status-bar-style`：`black-translucent` 会让浅色主题下状态栏白字压白底；`default` 与 `viewport-fit=cover` 的组合在各版本行为不一致。让出安全区后状态栏区域露出的是 `body` 的 `--bg`，与顶栏 `--topbar-bg` 叠出来的颜色相同，观感是连续的。
6. 不改 manifest 的 `theme_color` / `background_color`（`internal/web/server.go:416`，`#0b0c0e`）：那是 Android 启动屏与桌面安装用的，本轮问题在 iOS 网页层，改了只会换来无关的视觉变化。

## 10. 回归测试（先红后绿）

在 `public/pwa-topbar.test.mjs` 追加：

1. `#app` 主规则含 `padding-top: env(safe-area-inset-top)`。
2. 至少两处 `#sidebar` 规则含 `padding-top: calc(14px + env(safe-area-inset-top))`（竖屏抽屉 + 横屏抽屉）。
3. `body.fp-full.fp-open .filepanel` 规则含 `padding-top: env(safe-area-inset-top)`。
4. 防回归：`#app` 不得出现 `padding-bottom: env(safe-area-inset-top)` 之类的写反；底部 `safe-area-inset-bottom` 三处仍在。

## 11. Rulings

1. **不做左右安全区**（横屏刘海左右各 47px）：用户没报，且横屏布局里顶栏/右栏都贴着侧边，改动面大；留作独立 spec。
2. **只加内边距，不改布局结构**：不加 `position: sticky`、不动 `--topbar-h` 默认值、不动 `#messages` 滚动容器。
3. **不加合成层补丁**（`transform: translateZ(0)` / `will-change`）：让开安全区后玻璃下面没有内容，不需要再用图层技巧去“刷新”它；图层技巧反而可能让 iOS 文字发虚（第一轮 Ruling 5 同理）。
4. **不动 `#backdrop` / `.modal` 的 blur**：它们打开时本来就是一次重合成，不是冷启动链路。
5. **不改 manifest / `theme-color`**（见 9.6）。

## 12. 验收标准

1. `node --test public/pwa-topbar.test.mjs` 先红后绿；`node --test public/*.test.mjs` 全绿。
2. `go build ./...`、`go vet ./...`、`go test ./...` 通过（后端零改动）。
3. 桌面 1440×900 与 Chrome 390×844：外观逐像素不变（`env()` 为 0）。
4. **人工真机**（必须先重启 cdx 换上新二进制，再彻底关掉主屏 App 重开）：顶栏首行完整清晰，不再出现“上半截糊”；横竖屏切换、打开/关闭左栏与全屏右栏时顶栏不跳动、不出现空白缝。
5. 若重启后仍糊：按 8.2 的假设失效处理——用 Safari 普通标签页打开同一地址对照，并在 iPhone 录屏里看是“糊带固定不动”还是“随滚动/动画刷新”，据此另写 spec。

## 13. 风险与回退

- 风险：`env(safe-area-inset-top)` 在个别 iOS 版本 standalone 下返回 0 而状态栏仍悬浮 → 修不到，但也不会变差。
- 风险：横屏时 `env(top)` 非 0 的机型会让整个 App 下移几个像素；因为 `body` 背景就是 `--bg`，露出的那条与顶栏合成色一致，不会出现“空白缝”，只是内容整体低几像素。
- 回退：四条 CSS 声明互相独立，任意一条单独 revert 都不影响其它。

