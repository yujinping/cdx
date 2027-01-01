# 桌面端系统菜单改为中文

> 状态：**已批准** · 2027-01-01
>
> 一句话：macOS 菜单栏中由 Viva/AppKit 提供的应用菜单和「窗口」菜单也显示中文，与现有的
> 「文件 / 编辑 / 视图 / 帮助」保持一致。

## 1. 现状与目标

`desktop/platform/menu.go` 安装的四组业务菜单已经全部是中文。Viva v0.7.2 还会在它们两侧
创建 macOS 原生应用菜单和 Window 菜单，其中固定文案是英文；`Info.plist` 的
`CFBundleDevelopmentRegion=zh_CN` 不会翻译这些运行时写入的字面量。

用户看到的是同一个原生菜单栏里中文与英文混用。目标是让 cdx 的整个 macOS 菜单栏使用中文，
同时保留应用菜单和窗口菜单原有的系统行为。

## 2. 决策（Ruling）

- **Ruling 1：范围。**只处理 macOS 上 Viva 创建的应用菜单和 Window 菜单。已有的
  「文件 / 编辑 / 视图 / 帮助」不改；Web、网页右键菜单、Dock 菜单、通知和窗口内控件不在本次范围。
- **Ruling 2：始终显示中文。**不按 macOS 系统语言切换。这与 cdx 现有的应用内文案和四组原生菜单
  一致；产品名 `CDX`、应用名和用户窗口标题保持原样。
- **Ruling 3：原地修改系统菜单项。**Viva 成功安装菜单后，在现有 `NSApp.mainMenu` 上按 AppKit
  action selector 找到需要本地化的项目并替换 title。不根据英文 title 匹配，不重建菜单，也不替换
  action、target、快捷键、启用状态或勾选状态。这样不会误改恰好同名的业务菜单，并保留 AppKit
  对应用菜单和窗口菜单的管理。
- **Ruling 4：固定文案。**对应关系如下：

  | 原生 action | 中文文案 |
  | --- | --- |
  | `hide:` | `隐藏 CDX` |
  | `hideOtherApplications:` | `隐藏其他` |
  | `unhideAllApplications:` | `全部显示` |
  | `terminate:` | `退出 CDX` |
  | 含 `performMiniaturize:` 等固定项目的 Window 子菜单及其顶层菜单 | `窗口` |
  | `performMiniaturize:` | `最小化` |
  | `performZoom:` | `缩放` |
  | `toggleFullScreen:` | `切换全屏幕` |
  | `arrangeInFront:` | `前置全部窗口` |

  AppKit 之后动态加入「窗口」子菜单的用户窗口条目不做修改。应用菜单的顶层名称仍由 macOS 显示为
  `CDX`，不另造翻译。
- **Ruling 5：安装时机。**只有 `SetMenuBar` 成功安装菜单后才本地化；宿主为空、平台不支持或安装
  失败时不做任何事。重复调用结果相同。修改必须在窗口事件线程执行；生产路径直接接在 Viva 的同步
  安装调用之后，不启动后台任务。
- **Ruling 6：不维护 Viva 分支。**不改 `desktop/go.mod`、不 fork/replace Viva，也不在依赖的模块
  缓存中打补丁。适配层只使用公开的 AppKit 菜单对象与 selector；Viva 升级后若菜单结构变化，原生
  行为测试会指出缺失的映射。

### 方案取舍

采用安装后原地标记。它直接保留 AppKit 的 Hide、Quit、Zoom、全屏幕和窗口列表行为，改动只在 cdx
自己的平台适配层。

修改或 fork Viva 可以让菜单一次生成就是中文，但当前没有一个可用的上游 API，且会为七个固定文案
承担依赖分叉成本。把这七个项目复制成 cdx 的普通菜单项则会丢失系统菜单的管理职责，因此两者都不采用。

## 3. 行为

1. 打开 macOS App 后，应用菜单依次显示「隐藏 CDX」「隐藏其他」「全部显示」「退出 CDX」；分组
   分隔线、快捷键和点击结果不变。
2. 顶层菜单显示「窗口」，其中固定项目依次显示「最小化」「缩放」「切换全屏幕」「前置全部窗口」；
   分隔线、快捷键和点击结果不变。
3. 打开多个窗口后，AppKit 自动列在「窗口」菜单中的窗口名称不改写，仍可选择并切换窗口。
4. 「文件 / 编辑 / 视图 / 帮助」的标题、顺序、项目、快捷键和行为均不变。每一项仍只执行一次。
5. 未安装原生菜单栏的平台不加载 AppKit 实现，也不产生错误。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `desktop/platform/menu.go` | 成功安装后调用系统菜单本地化；保留一个可注入该调用的内部入口，验证成功/失败时的安装边界 |
| `desktop/platform/system_menu.go`（新） | 提供默认空实现，使不加载 AppKit 的平台继续跨平台编译 |
| `desktop/platform/system_menu_darwin.{go,h,m}`（新） | 仅在 macOS cgo 构建中接入 AppKit，并在 `NSApp.mainMenu` 中按 selector 原地设置固定文案和「窗口」标题 |
| `desktop/platform/menu_test.go` | 覆盖安装成功后才本地化、重复安全，以及宿主为空、不支持、失败时不调用 |
| `desktop/platform/system_menu_darwin_test.go`（新） | 用真实 AppKit 菜单对象覆盖完整映射、非目标项目和动态窗口条目不变、action/快捷键/状态不变 |
| `docs/uat.md` | 将原生菜单走查项改为明确检查应用菜单与窗口菜单也显示中文 |

## 5. 验收标准

1. 构建并打开 macOS App，逐个展开菜单栏，不再出现
   `Hide / Hide Others / Show All / Quit / Window / Minimize / Zoom / Toggle Full Screen /
   Bring All to Front`。
2. 第 2 节的七个固定项目和 `窗口` 顶层标题与规定中文逐字一致；应用名仍为 `CDX`。
3. 每个菜单项的原快捷键和命令仍与改动前一致，点击一次只触发一次；应用菜单中的退出仍走原有退出
   流程。
4. AppKit 自动加入「窗口」菜单的用户窗口标题保持原样，仍可切换窗口；业务四组菜单没有变化。
5. 原生菜单映射测试在真实的 `NSMenu` / `NSMenuItem` 上通过，断言文案和 selector；不是只检查 Go
   字符串表或源码文本。
6. `cd desktop && go vet ./... && go test ./... && go tool viva vet` 通过；根模块
   `go vet ./... && go test ./...` 通过。

## 6. 不做的事

- 不新增、删除或重排原生命令，不新增菜单栏依赖。
- 不翻译业务菜单、右键菜单、窗口内文案或用户提供的窗口标题。
- 不按系统语言做中英文切换，不增加设置项。
- 不修改 Viva、`Info.plist` 或打包流程。
