# Desktop 左侧工作区树与右栏文件预览对齐 Web UI

> 状态：**已批准 · 已实现（已构建安装，待手动重启验收）** · 2026-12-31 · 分支 `refactor/kernel-viva`
> 验收记录：`cd desktop && go vet ./...` 通过，`go test ./...` 除既有无关失败
> `TestFILES01` 外全绿；根 `go vet ./...`、`go test ./...`、`node --test public/*.test.mjs`
> （499 项）通过；已安装 `/usr/local/bin/cdx`（0.16.19）和
> `/Applications/cdx-desktop.app`（0.16.19），并生成 `desktop/dist/cdx-desktop.dmg`。
> 真窗口复核（Desktop 与 Web 同为 1680×958 窗口，打开同一 `README.md`，深色/浅色各一次）：
> 根目录文件与目录图标对齐、远端 Markdown 图片加载、预览右上角文件操作菜单及
> 「打开文件」子菜单、视图选项菜单及同面板会话数量页。
>
> 一句话：对齐左侧工作区树顶部的图标按钮与视图菜单，并修正右栏根目录文件留白、
> Markdown 远程图片和文件打开方式菜单。

## 1. 现状与问题

1. Web 文件树在每个文件行的图标前保留与目录 disclosure 控件等宽的
   `.fp-spacer`，并有统一行内边距；Desktop 使用 Viva `Tree`，文件行没有 branch
   slot，也没有等宽 spacer。根目录文件图标因此在 depth 0 直接贴住左侧边线。
2. Desktop Markdown 预览只允许把图片解析成工作区内的本地绝对路径：
   `resolveMarkdownImagePath` 拒绝带 scheme/host 的地址，HTML 转 Markdown 时也会
   丢掉解析失败的 `<img>`。安全限制本身应保留，但公开的远程图片必须能加载。
3. 预览右上角按钮只调用 `vui.Menu`，没有像其他下拉按钮一样翻转
   `m.panel.fileMenu`；Viva 在 open 为 false 时不会声明菜单，所以点击没有反应。
   菜单本身也没有打开器列表，打开文件始终走系统默认方式。
4. 左侧工作区树顶部仍使用通用 Lucide 图标与 Viva 默认菜单：触发按钮没有 Web 的
   26×26 / 6px 圆角及 open 态，搜索、滑杆、添加目录三个图标几何不一致；弹出菜单也
   没有 Web `.ws-menu` 的 216px 宽、6px 内边距、12px 圆角、阴影、分组标题、
   15px 菜单项图标、行内选中态和页内会话数量面板。当前「已启用上限」还会打开
   Viva 的侧向二级菜单，而 Web 是在同一张菜单里切换到数量选择内容。

## 2. 决策（Ruling）

- **Ruling 1：留白按 Web 的行模型对齐。** 文件树根节点和嵌套节点使用一致的
  左侧安全区；同一深度的文件行必须为目录 disclosure 保留等宽位置，使文件图标不贴边，
  且展开/折叠时图标不会横向跳动。点击区仍覆盖整行，不改变树缩进、层级、Shift
  点击、键盘选择和滚动行为。
- **Ruling 2：远程图片只在明确允许时加载。** 只接受绝对 `http://` 与 `https://`
  URL；拒绝 `file:`、`data:`、`javascript:`、协议相对 URL、空主机、userinfo 和含
  控制字符的地址。保留查询字符串，因为签名图片 URL 依赖它；抓取时不发送 fragment。
- **Ruling 3：远程图片由 Desktop 后端边界抓取，UI 线程不联网。** 不新增 daemon
  API，也不改 Web 服务端。`app.Backend` 增加远程图片读取能力，由
  `desktop/cdxclient` 实现；UI 继续只做异步请求和缓存。抓取后走现有
  `decodeMarkdownImage` 的格式、尺寸和安全校验。
- **Ruling 4：远程抓取采用保守网络边界。** 每次请求总超时 15 秒，最多跟随 5 次
  重定向，响应体上限沿用 20 MiB；每一跳都重新验证协议和目标地址。拒绝
  loopback、private、link-local、unspecified、multicast 地址及 hosts 文件中的
  localhost 目标，并在 DNS 解析后校验实际拨号 IP。禁止携带 cookie、凭据和
  代理认证；只接受声明为图片的响应，不能把 HTML/JSON 当图片解码。仅支持现有
  解码器覆盖的 PNG、JPEG、GIF、WebP、BMP、SVG；SVG 必须继续通过现有主动内容
  校验。
- **Ruling 5：远程图片不阻塞预览，失败不影响正文。** 远端请求沿用现有缓存模型：
  同一 URL 只请求一次；成功缓存 bitmap，失败缓存失败状态，文件/主题切换时按现有
  generation 规则失效并忽略迟到回调。加载中或失败时保留 Markdown 的 alt 文本，
  不把整份文件预览切成错误页，也不在前台循环重试。
- **Ruling 6：打开方式菜单复刻 Web 的选择规则。** 打开器来自
  `Boot.Openers`，结合 `Boot.OpenPreferences` 与 `Boot.DefaultOpener`：
  `.html/.htm` 先列可用浏览器再列普通应用，其他文件只列普通应用；排除
  `available=false`，浏览器项按 `defaultBrowser` 稳定优先。没有目录数据时使用与
  Web 相同的默认打开器兜底。菜单标记当前打开器，并用 radio/check 状态显示选中项。
- **Ruling 7：选择打开器与保存默认打开方式是两步。** 先在后台用指定 opener 打开；
  打开成功后才保存该文件类别的默认打开器，并更新本地 `Boot.OpenPreferences`。
  保存失败只提示「保存默认打开方式失败」，不掩盖文件已经成功打开。选择默认浏览器
  时按 Web 规则保存空偏好，让浏览器自动选择逻辑继续生效。
- **Ruling 8：Viva 子菜单只负责选择，不额外伪造直接执行。** 预览操作菜单和文件树
  的文件右键菜单共用一个「打开文件」子菜单，子菜单列出兼容打开器；选择一项即用该
  工具打开并保存默认方式。Viva 的 submenu 触发项本身不绑定执行动作，本轮不为了
  模仿浏览器菜单的 hover/click 行为新增第二套菜单组件。
- **Ruling 9：工作区树顶部按 Web 的 `.ws-head-acts` 使用专用图标按钮规格。** 三个
  触发按钮固定为 26×26、无边框、6px 圆角、相邻 1px、内部 SVG 绘制区 16×16、
  1.7px 圆头描边；默认 `--muted-2`，hover 升到 `--text` 并铺 `--panel-2`，打开态
   保持 `--text` 与 `--panel-2`。图标几何直接按 `public/index.html` 的搜索、滑杆、
  文件夹加号路径实现，不复用通用的 `Search`、`SlidersHorizontal`、`FolderPlus`，
  也不通过修改全局按钮函数影响顶栏和右栏。
- **Ruling 10：视图选项菜单按 Web `.ws-menu` 自绘。** 使用 Viva 菜单的
  hit/focus/keyboard/关闭能力，但通过 `Unpainted` 与面板/行绘制复刻 Web token：
  216px 宽（窄窗口取可用宽度）、最大高度 `100vh-120px`、6px 内边距、1px 边框、
  12px 圆角、`--panel-2` 底和 Web shadow；分组标题 10.5px，菜单行 13px、7×8px
  内边距、8px 圆角、8px 列间距，分隔线左右 6px / 上下 5px。每项使用
  `public/sidemenu.js` 的 16×16 矢量图标与 1.3px 描边，选中项的图标、数字和文字
  升到 `--text`，行尾显示勾选或子菜单箭头。
- **Ruling 11：会话上限仍在同一张菜单内切换。** 点「启用上限」后不打开 Viva
  侧向子菜单，而是在当前菜单原地显示「每个工作区显示数量」、5/10/15/20 条、
  「关闭上限」；数字占 15px 固定列，选中值与文字对齐。选择数量或关闭后关闭菜单，
  点击外部与 Escape 的关闭规则不变。其他显示方式、排序、归档筛选和刷新行为不变。

## 3. 对齐后的行为

### 3.1 文件树

1. 根目录文件的图标与左边线之间出现与 Web 一致的行内留白，不再贴边。
2. 同层目录和文件的图标从同一图标列开始；展开目录后，子文件继续按深度缩进。
3. 目录的红点、图标、名称与现有 hover/context menu 外观不变，文件行仍可单击打开、
   Shift 单击添加引用、右键显示菜单。
4. 留白计入行的点击区域，但不会挤压名称的 ellipsis；窄栏和右侧滚动条 gutter 下
   仍不出现横向溢出。

### 3.2 Markdown 图片

1. `![alt](https://...)` 与 HTML `<img src="https://...">` 都进入同一个预览图片
   管线；HTML 转换不再提前丢弃合法远程图片。
2. 图片异步加载后出现在原位置并重新布局；已加载图片滚动时复用 bitmap。网络慢时
   正文先显示，alt 文本暂时代替图片。
3. 单个远程图片 404、超时、MIME 不符、超限、被地址策略拒绝或解码失败时，仅该项
   显示 alt 文本；其他正文和图片照常显示。
4. 本地相对/绝对图片仍只允许工作区根目录内文件，路径穿越、查询参数、fragment 与
   非图片扩展名的拒绝规则不变。远程 URL 的查询参数合法并原样用于抓取。
5. Markdown 源码模式不抓取网络图片；只有预览模式触发远程加载，并继续遵守现有
   daemon 数据源和主题切换行为。

### 3.3 文件操作与打开方式

1. 点击预览右上角的文件操作图标会打开/关闭菜单；不再是无状态按钮，也不是悬空
   点击。菜单关闭后焦点回到触发按钮。
2. 文件行右键菜单与预览头部菜单包含同一组兼容打开器；当前项有选中标记，不可用
   的打开器不出现。
3. 选择打开器后，请求携带该 opener ID 调用 `/api/open`；成功后调用
   `/api/openers/default` 保存 `html` 或 `files` 偏好。请求失败时显示现有 toast，
   不保存默认值。
4. 再次打开菜单时，当前标记来自刚保存的偏好；重启后从 bootstrap 恢复。
5. 目录行不显示文件打开子菜单；「复制路径」「在文件管理器显示」「刷新」等现有
   操作及其顺序不变。

### 3.4 左侧工作区树顶部

1. 「工作区」标题后的搜索、视图选项、添加工作目录三个按钮与 Web 同尺寸、同圆角、
   同图标路径、同描边和同 hover/open 表现；右侧最后一项到侧栏外缘的距离保持
   Web 的 16px 图标边距。
2. 点击视图选项后，弹层在按钮下方 6px、右对齐，面板宽 216px、圆角 12px、内边距
   6px，并带 Web 的边框、底色和阴影；浅色主题使用 Web 的浅色面板、边框与阴影值。
3. 菜单按 Web 显示五组内容：显示方式、每个工作区会话上限、排序方式、筛选会话、
   刷新会话；每组标题、分隔线、行高、圆角、图标、选中勾和子菜单箭头一致。
4. 「启用上限」在同一 216px 面板内切换到数量选择页，不回退到侧向子菜单；数量页
   的列对齐、选中态与「关闭上限」图标和 Web 一致。
5. Windows/Linux/macOS 以及深色/浅色主题使用同一几何和 token；不因字体或主题改变
   按钮尺寸、菜单宽度和圆角。菜单在窄侧栏中不会越出侧栏可用区域。

## 4. 文件级改动（批准后）

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/rightpanel_view.go` | 文件树增加左侧安全区与文件行的 disclosure 等宽占位；预览操作按钮显式切换 `fileMenu`；文件菜单接入打开器子菜单 |
| `desktop/ui/file_image.go` | 将本地路径与远程 URL 统一为一个预览图片来源；远程请求走 Backend 并复用异步 bitmap 缓存、失败回退和 generation 失效 |
| `desktop/ui/mdfile/convert.go` | HTML `<img>` resolver 可保留安全远程 URL，同时维持本地路径与非图片拒绝规则 |
| `desktop/ui/file_openers.go`（新增） | 复刻 Web 的 `openerKind`、兼容过滤、当前打开器解析、默认浏览器排序和菜单标签规则，保持为纯函数 |
| `desktop/ui/icons.go` | 为 Web 已使用的打开器补充对应菜单图标映射；无专用图标时使用现有通用打开图标，不引入位图资源 |
| `desktop/ui/widgets.go` | 增加仅服务工作区树标题行的 26×26 / 6px 圆角图标按钮规格，不复用或扩大全局 `iconButtonSized` 的语义 |
| `desktop/ui/sidebar_icons.go`（新增） | 按 Web 原始路径定义搜索、视图滑杆、添加目录及视图菜单分组图标，固定 16px 绘制区与 1.3/1.7px 描边 |
| `desktop/ui/sidebar.go` | 标题行改用专用三个图标按钮；视图菜单改为 Web token 的自绘面板、行和图标，并新增同面板切换的会话数量页状态 |
| `desktop/app/backend.go` | `OpenRequest` 增加明确的 `App` 字段；新增远程图片读取与保存 opener 偏好的 Backend 方法，移除 `Kind` 兼作打开偏好的重载语义 |
| `desktop/app/apptest/apptest.go`、`desktop/app/helpers_test.go` | 更新测试 fake，记录打开请求、默认偏好与远程图片请求 |
| `desktop/cdxclient/adapter.go` | 把 `App` 传给现有 `Client.Open`；实现默认偏好保存和远程图片读取，不再把 `Kind != ""` 当成保存偏好的开关 |
| `desktop/cdxclient/remote_image.go`（新增） | 实现 Ruling 2/4 的 URL、重定向、DNS/IP、MIME、大小与超时策略；使用独立 HTTP client，不改 daemon client 的连接语义 |
| `desktop/cdxclient/remote_image_test.go`（新增） | 用可注入 resolver/dial 与本地测试服务器验证允许/拒绝、重定向链、超限、MIME 和取消 |

不需要改 `public/**`、daemon `/api/**`、`api/wire.go`、`go.mod` 或版本文件。

## 5. TDD 与测试计划（先写失败测试，再写最小实现）

**文件树**

1. `TestFileTreeRootFileHasLeadingGutter`：depth 0 文件行图标的位置比左边线至少多出
   Web 的 8px 行内边距与 disclosure 占位；不会退回 0px。
2. `TestFileTreeSameDepthIconsAlign`：同层目录与文件的图标起点一致；子层按深度递增，
   目录展开/折叠前后同一文件行位置稳定。
3. 保留点击整行打开文件、Shift 添加引用、右键菜单和滚动条 gutter 的现有测试。

**远程 Markdown 图片**

4. `mdfile` 表驱动测试：Markdown 与 HTML 都保留合法 `https://` 图片；拒绝
   `data:`、`javascript:`、`file:`、协议相对 URL 与空主机；本地相对路径结果不变。
5. `TestMarkdownRemoteImageLoadsAsynchronously`：首次渲染不阻塞，fake Backend 完成
   后 store bitmap 并触发 relayout；同一 URL 不重复请求。
6. `TestMarkdownRemoteImageFailureKeepsContent`：404、超时、非图片 MIME、解码失败
   只记录该项失败并继续显示 alt 与其余正文；切换文件后迟到结果被 generation 丢弃。
7. `remote_image_test.go` 覆盖：仅 http/https、拒绝 userinfo/控制字符、私有与
   loopback 地址、DNS 解析后的私有 IP、每跳重定向复检、重定向次数、20 MiB+1
   响应、请求取消和允许图片的成功路径。
8. `decodeMarkdownImage` 的 PNG/JPEG/GIF/WebP/BMP/SVG 与主动 SVG 校验回归全绿。

**打开方式**

9. `TestCompatibleOpenersParity` 与 `TestCurrentOpenerParity`：与
   `public/openers.js` 的 fixture 逐项一致，包含 HTML 浏览器优先、普通文件排除浏览器、
  `available=false` 过滤、默认浏览器排序和兜底列表。
10. `TestOpenWithForwardsAppAndSavesPreference`：选择 opener 时请求携带 `App`；
    打开成功后保存对应 kind，UI 的 `Boot.OpenPreferences` 随之更新；打开失败不保存。
11. `TestDefaultBrowserChoiceClearsPreference`：选择 `defaultBrowser` 保存空值。
12. UI 手势测试：点击预览头部文件操作按钮会展开菜单，再次点击关闭；选择子菜单项会
    调用打开逻辑；目录行没有打开器子菜单。

**左侧工作区树顶部**

13. `TestSidebarHeadIconButtonGeometry`：三个按钮命中框均为 26×26、间距 1px、圆角
    6px，图标绘制区 16×16；hover、open 与默认态颜色分别符合 Web token。
14. `TestSidebarHeadIconsUseWebGeometry`：三个按钮使用专用矢量图标，不再引用通用
    Lucide 几何；浅色/深色主题的描边与尺寸不变。
15. `TestSidebarViewMenuWebSurface`：菜单宽 216px、内边距 6px、圆角 12px、边框
    1px；分组标题、行、分隔线、选中勾、菜单项图标和子菜单箭头的尺寸/位置与 Web
    固定值一致；窄窗口时宽不超过可用区域。
16. `TestSidebarSessionLimitOpensInPlace`：点「启用上限」后仍只有同一张菜单，显示
    5/10/15/20 条与「关闭上限」；不创建侧向二级菜单。选择后更新现有上限状态并关闭。
17. 保留五组菜单顺序、显示方式、排序、归档筛选、刷新和键盘关闭/焦点返回测试。

**回归**

- `cd desktop && go test ./ui ./cdxclient ./app -count=1`
- `cd desktop && go vet ./... && go test ./... -count=1`
- 根模块：`go vet ./... && go test ./... -count=1`
- `node --test public/*.test.mjs`
- 用 Orca computer use 在同一 daemon、同一文件与同尺寸窗口中对比 Web UI 和 Desktop：
  左侧工作区树三个按钮与视图菜单、会话数量页、根目录文件留白、远程 Markdown 图片、
  打开方式子菜单各一张真实截图；深色和浅色主题各复核一次。
- 已知无关基线 `TestFILES01` 不因本轮修改；若仍失败，在执行记录中单独标注。

## 6. 验收标准

1. 根目录及任意展开层级的文件图标都有统一左侧留白，同层文件/目录图标对齐且不挤压
   名称。
2. 预览包含公开 HTTPS 图片的 Markdown 时，无需等待全部网络请求即可看到正文，图片
   完成后原位显示；单个远程图片失败不会破坏预览。
3. 远程 URL 的所有安全边界、大小/尺寸/MIME 限制与异步缓存测试全部通过，本地图片
   安全规则无回归。
4. 点击预览右上角文件操作图标能稳定打开菜单；菜单可选兼容打开器、显示当前项，
   选择后用该工具打开并保存为相应文件类别的默认方式。
5. 文件树右键菜单与预览头部菜单使用同一打开规则，目录菜单行为不变。
6. 左侧工作区树顶部三个按钮及视图菜单的图标、宽高、圆角、间距、边框、阴影、颜色、
   分组标题、选中态和会话数量页均与 Web 的真实截图和 CSS 固定值一致，不残留 Viva
   默认菜单外观或侧向二级菜单。
7. 新增测试与第 5 节回归命令通过；真实 Web/Desktop 截图中四项行为对齐。
8. 本轮只实现和测试；构建、安装、提交或推送须等待用户另行指示。

## 7. 不做的事

- 不改 Web UI、daemon API、CLI 或服务端抓取行为。
- 不把远程图片下载到工作区、对话附件或持久化缓存目录。
- 不支持 `data:`、`file:`、`javascript:`、FTP、内网/本机地址或非图片响应。
- 不新增终端打开入口、拖拽打开、文件编辑能力或新的打开器白名单。
- 不改文件树排序、过滤算法、工作区选择或会话区标签布局。
