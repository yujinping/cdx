# Desktop：「变更」标签移入会话区 + 右栏按钮改造 + 文件搜索浮层

> 状态：**已批准** · 2026-12-30 · 分支 `refactor/kernel-viva`
>
> 一句话：把右栏的「变更」固定标签搬到会话区标签栏（「会话」右边），右栏只留「文件」；从右栏头部
> 去掉「关闭侧栏」，把「铺满」换成「搜索文件」放大镜，点开文件搜索浮层（顶部输入文件名/文件夹名，
> 模糊匹配，↑↓ 选择、Enter 打开、Esc/点遮罩关闭）。

## 1. 用户需求原文

> 有基础改造需求，将右栏的「更改」移到会话区，放在「会话」标签栏的右边；右栏上的关闭按钮，移除；
> 放大按钮换成搜索放大镜，弹出的文件树对话，改造一下，顶部可以输入文件名或文件夹名，模糊搜索；
> 或者简化成在右侧树弹输入框过滤框，模糊搜索过滤

## 2. 决策（Ruling）

- **Ruling 1**：「更改」= 右栏固定标签「变更」（`app.TabChanges`，ID `changes`）。标签文案保持
  「变更」（与变更视图内分组「更改」区分，也和设置项一致）。
- **Ruling 2**：选用户给的第一种方案（搜索放大镜 → 文件搜索浮层），不做「右侧树顶部过滤框」。
  理由：右栏文件树是懒加载的（只有展开过的目录在内存里），过滤框搜不到没加载的目录；搜索浮层查
  内核文件索引（`git ls-files` / 有界遍历，与 @ 补全同一索引），能搜整个工作区的文件与文件夹。
- **Ruling 3**：`变更` 标签只在设置开启时出现，是**不可关闭**的固定标签（没有 ✕），排在「会话」右边、
  文件/改动预览标签之前。
- **Ruling 4**：`铺满` 功能按用户要求被搜索按钮替代，从 UI 移除（`Panel.Full` / `ToggleFull` /
  `RestoreFull` 一并删除，不留死代码）。右栏仍可由顶栏「右栏开关」开/关。
- **Ruling 5**：文件搜索走公共内核新增的 `Store.SearchFiles` + 新增端点 `GET /api/files/search`
  （`/api/files` 的请求/响应形状不动，Web @ 补全行为不变），而不是只按已加载树过滤。
- **Ruling 6**：模糊 = 大小写不敏感；query 按空白拆词，每个词都要命中 basename（文件名/文件夹名）
  或相对路径；basename 命中优先（全等 > 前缀 > 包含 > 子序列），其次路径包含 / 子序列；最多 100 条；
  空查询列出工作区根层条目（文件夹在前）。

## 3. 行为

### 3.1 会话区标签栏

- 顺序：`会话` → `变更`（设置开启时）→ 文件/改动预览标签（按打开顺序）。
- `变更` 与 `会话` 同一套视觉（30px 高、12.5px、激活 accent 下划线），不可关闭；变更数据已加载且
  总数 > 0 时，在文案后显示 muted 11px 计数（与「会话」后的轮次数同一位置）。
- 点 `变更`：会话列显示变更视图（`changesView`：分支、分组、增删行数，点文件打开 diff 标签）；
  右栏仍显示文件树（停在「文件」）。
- 点 `会话`：回到对话；`变更` 标签保留在栏里（取消高亮）。
- 打开/切到文件或 diff 标签：会话列显示预览；`变更` 取消高亮但仍在栏里。
- 关掉设置里的变更开关：`变更` 标签消失；若会话列正停在变更视图则回落到「会话」。
- 右栏不再有 `变更` 标签；右栏头部只剩 `文件` 标签 + 刷新 + 搜索文件。

### 3.2 右栏头部

- 去掉 `关闭侧栏`（X）；右栏仍可用顶栏的「右栏开关」开/关。
- `铺满` / `还原` 按钮换成 `搜索文件` 放大镜按钮（`Search` 图标，hit 标签 `搜索文件`）。
- `刷新`：会话列停在 `变更` 时刷新变更（`RefreshChanges`），否则刷新文件树（`RefreshFileTree`）。

### 3.3 文件搜索浮层

- 结构同 Cmd+K 快速切换（`vui.Overlay` 自绘，不用带标题的 `vui.Modal`）：`rgba(0,0,0,.32)` 遮罩、
  620px 宽、12vh 顶部、10px 内边距 / 8px gap / 14px 圆角、`t.Card` 底 + 1px `t.Border` + 阴影。
- 顶部：42px 输入框（AutoFocus），占位「搜索文件名或文件夹名…」，hit 标签 `搜索文件输入`（R-66，与头部「搜索文件」按钮区分）。
- 行：文件夹图标 / 文件图标 + basename（13px，前景色）+ 所在目录（11px muted，省略）；行按钮 hit 标签 `打开 <相对路径>`（R-66）。
- 键盘：↑↓ 移动选择（循环），Enter 打开选中项，Esc 关闭。
- 点击行为：**文件** → 在会话区打开文件预览标签（`openFile`）并关闭浮层；**文件夹** → 展开到右栏
  文件树（必要时打开右栏，展开祖先逐级加载），并滚动到该文件夹所在行，关闭浮层。
- 查询变化即调 `m.S.SearchWorkspaceFiles(ctx, q)`（`Backend.FileSearch`），与 @ 补全一样在输入
  变化时同步调用，不是每帧。
- 空结果：「没有匹配的文件或文件夹」；错误：「搜索失败：…」；底部提示「↑↓ 选择 · Enter 打开 ·
  Esc 关闭」+ 计数「N 个结果」（> 100 时「仅显示前 100 个」）。
- 点遮罩关闭。

### 3.4 内核搜索（`internal/kernel`）

`Store.SearchFiles(ctx, rawCwd, query) (FileSearchResult, error)`：

```go
type FileSearchEntry struct {
    Path string `json:"path"` // 工作区相对路径，/ 分隔
    Dir  bool   `json:"dir"`
}
type FileSearchResult struct {
    OK      bool              `json:"ok"`
    CWD     string            `json:"cwd"`
    Entries []FileSearchEntry `json:"entries"`
    Total   int               `json:"total"`   // 命中总数（截断前）
    Scanned int               `json:"scanned"` // 索引条目数（文件 + 派生文件夹）
}
```

- 索引复用 `Store.fileIndex`（`git ls-files --cached --others --exclude-standard`，TTL 10s；非 git
  有界遍历）；搜索**不跳过**含空格的文件名（`ListFiles` 的 @ 补全行为保持原样）。
- 文件夹由文件路径的父目录派生去重（空目录不在索引里）。
- 匹配：lowercase；query 按空白拆词，每个词命中 basename 或相对路径才算候选；评分 = Σ 最佳 rank
  （basename 全等 0 / 前缀 1 / 包含 2 / 子序列 3；路径包含 4 / 子序列 5）× 1000 + 深度×30 + 路径长度；
  按评分、路径排序；最多 100 条。
- 空 query：只列根层条目（路径不含 `/`），文件夹在前、名字字典序；`Total` = 根层条目数。
- 错误：目录不存在 → `errors.New("目录不存在")`（与 `ListFiles` 一致）。

### 3.5 HTTP / 客户端 / 状态

- `api.PathFileSearch = "/api/files/search"`；`api.FileSearchEntry` / `api.FileSearchResponse`；
  golden `api/testdata/files-search.json`（`go test ./internal/web -run TestAPIContract -update` 生成）。
- `internal/web`：路由 + `handleFileSearch`（`cwd` / `q`；错误同 `handleFiles` 的 `{ok:false,error:{message}}`）。
- `desktop/cdxclient`：`Client.FileSearch(ctx, cwd, q)` + `adapter.backend.FileSearch` + golden 用例。
- `desktop/app.Backend` 增 `FileSearch(ctx, cwd, query)`；`app.State.SearchWorkspaceFiles(ctx, query)`
  封装当前工作区（`CurrentCwd`）。

### 3.6 设置项文案

- 桌面设置项改为「会话区显示「变更」」，说明「默认关闭，整个工作区生效：开启后在会话区标签栏出现
  「变更」标签并读取工作区 Git 状态；关闭时标签和已打开的改动页一并收起」。
- Web 文案不动（Web 的变更标签仍在右栏）。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `internal/kernel/filesearch.go`（新） | `Store.SearchFiles`、匹配/评分/派生文件夹 |
| `internal/kernel/filesearch_test.go`（新） | 匹配、排序、文件夹、空查询、上限、含空格文件名 |
| `api/wire.go` | `PathFileSearch`、`FileSearchEntry`、`FileSearchResponse` |
| `api/golden_test.go`、`api/testdata/files-search.json` | golden 覆盖 |
| `internal/web/server.go` | 路由 + `handleFileSearch` |
| `internal/web/contract_test.go` | `files-search` 契约用例（并生成 golden） |
| `desktop/cdxclient/client.go` / `adapter.go` / `client_test.go` | `FileSearch` + golden 用例 |
| `desktop/app/backend.go`、`apptest/apptest.go`、`helpers_test.go` | Backend 方法与 Fake |
| `desktop/app/panels.go`、`panels_test.go` | 移除 `Full`/`ToggleFull`/`RestoreFull`；`SearchWorkspaceFiles`、`RevealInFileTree` 及其用例 |
| `desktop/app/settings.go` | 注释（「会话区显示变更」） |
| `desktop/ui/filesearch.go`（新） | 搜索浮层视图与状态机（打开/关闭/输入/选择/打开/定位/键盘） |
| `desktop/ui/model.go` | `fileSearch searchDialogState`；`page()` 里 `mainTab` 失效时回落 |
| `desktop/ui/overlays.go` | `overlaysView` 调 `fileSearchModal()` |
| `desktop/ui/rightpanel.go` | 头部去「关闭侧栏」/「铺满」加「搜索文件」；`activeRightTab` 只返回文件标签；删 `switchRightTab`/`rightTab`/FULL 模态 |
| `desktop/ui/shell.go` | 标签栏加 `变更`（会话右边）；`mainTabActive`/`mainTabBodyView` 支持 `changes`；`chatTabButton` 以 `m.mainTab==""` 判断 |
| `desktop/ui/settingspanel.go` | 设置项文案 |
| `desktop/ui/divider.go` | 去掉 `Full` 判断与注释 |
| `desktop/ui/*_test.go` | 新测试 + 依新契约更新旧断言（shell / rightpanel / scrollbar / overlays） |
| `desktop/e2e/panel_test.go`、`settings_theme_test.go`、`shots_test.go` | 更新标签/断言，新增搜索浮层与变更标签用例 |

## 5. 验收标准

1. 设置开关开启后，会话区标签栏顺序为 `会话` → `变更` → 预览标签；关闭时没有 `变更`。
2. 点 `变更`：会话列显示变更分组；右栏仍在 `文件` 树；再点 `会话` 回对话。
3. `变更` 标签没有关闭按钮；关闭变更设置时若停在变更视图则回到会话。
4. 右栏头部有 `文件`、`刷新`、`搜索文件`；没有 `关闭侧栏`、`铺满`。
5. 点 `搜索文件`：浮层打开，输入框自动聚焦；输入 `main` 只显示模糊命中的文件/文件夹；↑↓ 改变选中；
   Enter 打开文件预览并关闭；点文件夹结果展开并滚动到右栏文件树对应行。
6. `SearchFiles` 单测：`main` 命中 `src/main.go`；子序列 `smg` 也能命中 `src/main.go`；文件夹 `src`
   可作为结果；含空格文件名可命中；空 query 只列根层；上限 100 且 `total` 为全量命中数。
7. `go test ./...`、`cd desktop && go vet ./... && go test ./... && go tool viva vet`、`go test ./internal/kernel ./internal/web ./api` 全绿；Web 不改，`node --test public/*.test.mjs` 保持通过。
8. 截图：`CDX_SHOTS_DIR=/tmp/cdx-shots-2 go test -tags vivahead ./e2e -run TestShots` 新状态图（含文件
   搜索浮层）人工复查。

## 6. 不做的事

- 不改 Web UI（Web 的「变更」仍在右栏）。
- 不做匹配字符高亮、搜索历史、大小写敏感开关。
- 不恢复「铺满」（被搜索替代）。
- 不改右栏文件树本身（懒加载、右键菜单、Shift+单击不变）。
