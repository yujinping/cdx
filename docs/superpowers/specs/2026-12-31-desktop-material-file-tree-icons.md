# Desktop 文件树使用 Material Icon Theme 图标

> 状态：**已批准** · 2026-12-31 · 分支 `refactor/kernel-viva`
>
> 一句话：右栏文件树（以及共用同一图标的文件搜索、变更列表）从 Lucide 单色文件图标
> 切换为 Material Icon Theme 的多色文件/文件夹图标，按文件名、扩展名与目录名匹配。

## 1. 用户需求

> 右栏的文件树图标采用 Material Icon Theme 的图标

## 2. 决策（Ruling）

- **Ruling 1：图标来源与版本。** 使用 `material-icon-theme@5.41.0`
  （`material-extensions/vscode-material-icon-theme`，MIT）。把所需 SVG 源、LICENSE 与
  mapping 数据纳入仓库，使用 `viva icons` 在编译期生成 `gfx.Icon`；运行时不解析 SVG。
- **Ruling 2：采用常用子集控制包体积。** 桌面端内置 Material Icon Theme 5.41.0 的
  223 个常用文件类型与目录图标（语言、配置、文档、图片、压缩包、常见目录名与三类 fallback），
  以及完整上游 manifest 中指向这些图标的名称/扩展名/目录名映射。**不把 1,261 个图标全部编进
  二进制**（实测会增加约 11 MB 通用包体积），未收录的 icon id 按规则回退到通用
  `file` / `folder` / `folder-open`。上游 `kotlin`、`folder-css`、`folder-intellij`
  等 SVG 使用 Viva 暂不支持的渐变语法，也不改上游，直接回退。
- **Ruling 3：匹配规则与 Material Icon Theme 一致。**
  1. 文件先按完整小写 basename 查 `fileNames`（如 `package.json` → Node、`Dockerfile` → Docker）；
  2. 再按最长后缀查 `fileExtensions`（支持 `d.ts`、`blade.php` 这类复合扩展名）；
  3. 都不命中时使用通用 `file`。
  4. 文件夹按小写文件夹名查 `folderNames`，展开态查 `folderNamesExpanded`；不命中时使用
     通用 `folder` / `folder-open`，并保持展开/收起两个变体。
- **Ruling 4：一处定义，多处一致。** `FileIconFor` / `FolderIconForName` 统一提供给右栏文件树、
  文件搜索浮层与「变更」列表；不保留某个调用点仍使用旧 Lucide 文件图标的双轨视觉效果。
  `FolderIconFor(open)` 保留为无名称时的通用 fallback API。
- **Ruling 5：保持原布局与主题行为。** 仍用现有 `vui.Icon(...).Color(ink)` 包装；Material
  多色图标的 `Layers` 颜色由图标自身决定，`Color` 只贡献不透明度，因此不改变暗色/亮色主题
  的行文字色、行高、缩进和点击区。图标大小继续沿用 Viva 原默认值，不为 Material 单独放大。
- **Ruling 6：模板错误不计入正常 UI 路径。** 无名称的通用文件夹图标与文件 fallback 必须始终
  可用；映射表中有但当前编译集不存在的 icon id 不返回空图标，而是回退到通用图标。

## 3. 行为

- 普通文件：`main.go` 显示 Go 图标；`app.tsx` 显示 React TypeScript 图标；`README.md` 显示
  Readme 图标；`package.json` 显示 Node.js 图标；`Dockerfile` 显示 Docker 图标；`.gitignore`
  显示 Git 图标。
- 未知扩展名：仍显示通用 `file`，不能空白。
- 文件夹：`src`、`docs`、`tests`、`.git`、`node_modules` 等显示 Material 对应图标；展开时使用
  `-open` 变体；未知名字使用通用文件夹图标。
- 多色图标必须在快照中有独立的 `Layers`（而不是被单色 tint 覆盖）；同一行仍只占一个图标槽位，
  文件树行文本位置不变。
- 图标查找为大小写不敏感（Material 的 `Dockerfile` / `README.md` 等大小写写法均可命中）。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/ui/assets/material/`（新） | `LICENSE`、`README.md`、`material-icons.json`、223 个常用 SVG 图标源与上游说明 |
| `desktop/ui/materialicons/`（新） | `viva icons` 生成的 `icons.go`、生成的映射/查找函数、生成器、测试与说明 |
| `desktop/ui/fileicons.go` | 删除 Lucide 分类逻辑，改为 Material 查找；新增 `FolderIconForName`；保留 `FolderIconFor` fallback |
| `desktop/ui/fileicons_test.go` | 更新并扩充映射、fallback、多色层、文件夹变体测试 |
| `desktop/ui/rightpanel_view.go` | 文件树按 `r.Name` 传入文件夹名；文件搜索、变更列表使用统一 Material 图标 |
| `desktop/ui/filesearch.go` | 文件夹结果按名称取图标 |
| `.superpowers/sdd/2026-12-29-kernel-viva/rulings.md` | 追加本轮 Ruling |

## 5. 验收标准

1. `FileIconFor` 对 Go/TypeScript/React TS/Markdown/JSON/Node/Docker/Git 等常见文件返回
   Material 图标（具多色 `Layers`），未知扩展名返回通用 `file`；完整文件名的优先级高于扩展名。
2. `FolderIconForName` 对 `src` / `docs` / `tests` / `.git` 等返回对应 Material 文件夹图标，
   `open=true` 与 `open=false` 不同；未知名称回退到通用 `folder` / `folder-open`。
3. 右栏文件树、文件搜索、变更列表都走同一套 `FileIconFor` / `FolderIconForName`，不存在
   调用点仍显示旧单色文件图标；未收录类型安全回退到通用 Material 图标。
4. 图标资源与许可证存在；生成文件有 MIT 归属头；`viva icons` 生成结果可重复编译。
5. `cd desktop && go vet ./... && go test ./... && go tool viva vet` 全绿；根模块验证与本地
   构建安装通过。
6. 生成并复查新的桌面截图，确认右栏文件树中的文件/文件夹图标为 Material 多色图标且行布局不变。

## 6. 不做的事

- 不修改 Web UI 的文件图标实现。
- 不修改 Viva 编译器来接受不支持的上游 SVG。
- 不做文件图标的自定义用户主题/覆盖设置；不按扩展名重复着色。
