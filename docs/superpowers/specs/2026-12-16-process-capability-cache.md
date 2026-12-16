# 进程级环境能力只初始化一次并缓存

> 状态：已批准并实现（2026-12-16）
> 范围：浏览器目录、编辑器检测、打开方式可用性、`md2x` 及其图表后端等机器环境能力在 cdx 启动时查询一次并缓存；不缓存工作区、会话、文件、Git、设置等动态数据。

## 1. 现状

多个“机器环境能力”在请求路径里被反复探测：

| 能力 | 当前探测 | 重复调用点 |
| --- | --- | --- |
| 默认浏览器目录 | `mdfind` / `plutil`（Linux 为 `xdg-mime`） | 每次 `/api/bootstrap`、`/api/openers/default`、`/api/open`、首次浏览器图标请求 |
| 编辑器检测 `DetectEditor()` | 读取 `CODEX_WEB_EDITOR` + 3 次 `exec.LookPath` | `New()` 一次、每次 `/api/bootstrap` 的 `DefaultOpener()` |
| 打开方式可用性 `AvailableOpeners()` | 3 次 `exec.LookPath`（zed / code / cursor） | 每次 `/api/bootstrap`、每次保存打开方式 |
| `md2x` 可执行文件位置 `md2xBinPath()` | 读取 `MD2X_BIN` 或 `exec.LookPath` | 当前缓存一分钟，到期后的每次 Markdown 预览都会重新探测 |
| `md2x` 图表后端 | `md2x` 每个渲染进程在文档含 Mermaid 图时调用 `findD2()`、`findChrome()`，查找 `MD2X_D2`/`d2` 和 `MD2X_CHROME`/主流 Chromium 浏览器 | 每次 Markdown 渲染缓存未命中都会在 `md2x` 子进程内重新查询；工具缺失时静默走现有回退 |

图标文件本身已有 `appIconCache`；上述能力在 cdx 进程生命周期内不会变化，却会在每次页面加载 / 会话切换 / 保存偏好时重新扫描，属于不必要的重复开销。

## 2. 目标

1. 这些机器环境能力在 cdx 进程启动（Loading 界面之前）查询一次，之后全进程复用内存缓存。
2. 页面加载、会话切换、保存打开方式、点击打开 HTML、请求浏览器图标、Markdown 预览都只读缓存，不再重复执行 `mdfind` / `plutil` / `xdg-mime` / `exec.LookPath`。
3. 运行时变化（默认浏览器切换、安装编辑器、修改 `CODEX_WEB_EDITOR`）不热更新；重启 cdx 后刷新。
4. 查询失败或无结果时同样缓存空结果，避免失败路径反复探测。
5. 不缓存动态数据：工作区、会话、设置、打开偏好、文件内容、Git 状态、技能列表等继续按现有方式实时读取。
6. 不改变发现规则、图标回退、打开行为、接口响应结构和前端。
7. `md2x` 渲染本身不改成进程级一次性初始化：输出取决于 Markdown 内容、修改时间和主题。现有按文件路径、修改时间、大小、主题缓存渲染结果的做法保持不变；本次只把 `md2x` 可执行文件定位改为进程级缓存。
8. 图表工具缺失仍按 md2x 原有顺序回退（D2 → 本地无头 Chrome → 浏览器内 Mermaid），不报错、不改变页面行为；优化只消除每次渲染重复查询 PATH。

## 3. 实现落点

- `internal/web/browsers.go`
  - 默认浏览器目录改为进程级缓存（互斥锁 + 已加载标记）；`discoverBrowsers()` 首次调用发现，之后返回缓存。
  - 提供 `warmBrowserCatalog()` 供启动时预热，以及仅测试使用的缓存失效函数。
- `internal/web/store.go`
  - `DetectEditor()` 结果进程级缓存；`AvailableOpeners()` 的静态编辑器可用性（zed / code / cursor / finder / default）缓存，浏览器部分继续使用浏览器目录缓存。
  - 增加可替换的 `lookPath` 探测 seam 与测试用缓存失效函数，便于计数测试并避免测试间串扰。
- `internal/web/md2x.go` 与 `internal/web/server.go`
  - `md2xBinPath()` 从一分钟 TTL 缓存改为进程级缓存，供启动时预热；首次使用仍可懒初始化。
  - 保留现有渲染结果缓存和基于每次渲染元数据的版本判断，不额外执行 `md2x --version` 探测。
  - 启动时探测一次 D2 与 md2x 使用的本地无头 Chrome，成功路径和缺失结果都做进程级缓存。
  - 渲染时把已找到的路径通过 `MD2X_D2`、`MD2X_CHROME` 传给 md2x，避免子进程再次 `LookPath`；同时按缓存能力显式传入 `--diagram auto|d2|svg|mermaid`，让 md2x 不进入缺失工具对应的探测分支。四种组合保持原有 D2 → Chrome → Mermaid 回退结果。
  - 该方案复用 md2x 现有环境变量与参数，不修改 md2x；探测候选与 md2x 当前规则保持一致。
- `internal/web/server.go`
  - `Run()` 开始提供服务前调用能力预热，对应 Loading 界面之前完成一次查询。
- `internal/web/browsers_test.go` / `internal/web/openers_test.go`
  - 用计数假 probe 验证：预热后多次 `discoverBrowsers()`、`findBrowser()`、`AvailableOpeners()`、`DefaultOpener()`、`/api/bootstrap`、保存打开方式都只触发一次底层探测；失效缓存后才重新查询。
  - 覆盖获取环境变量、无编辑器、无默认浏览器等失败路径的缓存。
- `internal/web/md2x_test.go`
  - 用计数假 `LookPath` 验证预热后多次 Markdown 预览只探测一次 `md2x`；成功与缺失路径都缓存，失效测试缓存后才重新探测。
  - 用假 md2x 验证渲染命令收到缓存后的 D2/Chrome 路径和对应 `--diagram` 模式；D2、Chrome 均存在、仅一个存在、均缺失四种组合都只需启动时探测一次，且保持原有回退行为。
- 本 spec。

## 4. 验收标准

1. cdx 启动后，多次 `/api/bootstrap`、打开 HTML、保存打开方式、请求浏览器图标、Markdown 预览不再调用 `mdfind` / `plutil` / `xdg-mime` / `exec.LookPath`，只使用启动时缓存。
2. 计数测试证明一个进程内浏览器发现、编辑器检测、打开方式可用性、`md2x` 定位、D2 与无头 Chrome 定位各执行 1 次。
3. 默认浏览器发现失败时回退 `browser-default`，后续请求不重复尝试发现；编辑器/打开方式探测失败同样缓存。
4. 工作区、会话、设置、打开偏好、文件与 Git 等动态数据仍按原逻辑实时读取，不引入陈旧数据。
5. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 5. 实现验证

- 浏览器目录、编辑器与打开方式可用性在 `Run()` 监听端口前完成预热；`/api/bootstrap`、保存打开偏好等请求路径只读取进程级缓存。
- `md2x`、D2、无头 Chrome 定位均只初始化一次；D2/Chrome 四种存在组合通过假 md2x 验证了传参与回退模式。
- `go test ./...`、`go vet ./...`、`node --test public/*.test.mjs`、`go build -o cdx ./cmd/cdx` 均通过。
