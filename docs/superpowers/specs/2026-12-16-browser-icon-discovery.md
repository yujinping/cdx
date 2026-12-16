# 浏览器发现与真实图标 / 内置图标回退

> 状态：已批准并实现
> 范围：只发现系统默认浏览器，并为其显示真实图标或内置浏览器图标回退；不枚举其它已安装浏览器，不改变文件打开行为或技术标识。

## 1. 问题

macOS 上 HTML 文件的打开方式只有「默认浏览器」，且显示通用图标，而不是系统默认浏览器（如 Chrome）的真实图标。

实测本机：

- LaunchServices 的 `LSHandlers` 中默认浏览器是 `com.google.chrome`（全小写），而 Chrome 的 `Info.plist` 中 `CFBundleIdentifier` 是 `com.google.Chrome`，当前代码用区分大小写的精确比较，判定失败。
- Chrome 的 `Info.plist` 没有 `LSApplicationCategoryType`，Safari 的分类是 `public.app-category.productivity`，当前代码要求「非默认浏览器必须分类为 `public.app-category.browsers`」，因此两者都被过滤掉。
- 浏览器列表为空后回退到 `browser-default`，该条目没有 `IconSource`，`/api/appicon/browser-default` 返回 404，前端显示通用打开图标。

浏览器图标本身可获取：macOS 应用包自带 `.icns`，现有 `sips` 转换与 `/api/appicon/browser-*` 链路已支持，只是浏览器没有被发现。

## 2. 目标

1. 默认浏览器必须被识别并进入浏览器列表，bundle ID 比较不区分大小写。
2. 只发现系统默认浏览器，不枚举其它已安装浏览器，不做全量应用扫描，也不按 mainstream 白名单批量查询；打开方式里的浏览器列表只保留默认浏览器这一项。
3. 默认浏览器仍要求应用声明能打开 HTML（`public.html` / `public.xhtml`，含 `CFBundleTypeExtensions` 中的 `html` / `htm`）。
4. 优先使用系统真实图标：macOS 用应用包内的 `.icns` 经 `sips` 转 PNG；Linux 用 `.desktop` 的 `Icon=` 指向的 PNG / SVG / WebP。
5. 读不到系统图标时，对已知主流浏览器品牌使用内置 SVG 图标回退；内置图标按品牌枚举，随二进制一起发布，不依赖本机资源，也不要求每次从系统读取。
6. 未知品牌浏览器和 `browser-default` 使用单独的内置「浏览器」图标（如地球 / 窗口轮廓），不得与「其他应用」的通用外开箭头图标混用。
7. 找不到任何浏览器时仍回退「默认浏览器」条目，显示浏览器图标，不改变打开行为。
8. 文件打开动作、打开偏好保存、图标缓存、接口路径和前端布局不变。

### 其他平台

- **Linux**：只用 `xdg-mime query default text/html` 查询系统默认浏览器对应的 `.desktop` 文件，不再用 `gio mime` 枚举全部注册浏览器，也不枚举已知桌面文件。读取该 `.desktop` 的 `Icon=`，支持绝对路径或图标名，在 XDG 图标目录（`hicolor` 等主题的 `apps/`、`scalable/apps/`）与 `/usr/share/pixmaps` 中查找 PNG / SVG / WebP；找到后按实际类型返回。读不到系统图标时回退内置品牌 SVG；未知浏览器再回退内置通用浏览器图标。
- **Windows 原生**：仓库支持 macOS / Linux / WSL2，不提供原生 Windows 支持；WSL2 按 Linux 路径处理。不在本任务范围内新增 Windows 注册表浏览器发现或 EXE 图标提取。
- 打开浏览器的动作、默认浏览器判定、偏好保存与前端 `<img>` 渲染保持不变；图标缺失只是不显示真实图标，不影响列表与打开。

## 3. 实现落点

- `internal/web/browsers.go`
  - macOS：从 LaunchServices 读取系统默认浏览器 ID，用一次 Spotlight 大小写不敏感查询（`'value'c`）定位默认浏览器的 `.app`；读取该应用的 `Info.plist`，确认能打开 HTML 后生成唯一条目。删除主流浏览器白名单枚举和全量应用扫描。
  - 为默认浏览器识别品牌键（`chrome` / `chromium` / `safari` / `edge` / `firefox` / `arc` / `brave` / `opera` / `vivaldi`），依据 bundle ID、`.desktop` 文件名或标签，供内置图标回退使用。
  - Linux：`discoverLinuxBrowsers` 只查询 `xdg-mime query default text/html` 对应的 `.desktop`，解析其 `Icon=` 并记录图标来源。
- `internal/web/appicons.go`
  - 按平台分流：macOS 继续用 `sips` 把 `.icns` 转 PNG；Linux 直接读取图标文件；读取失败、无图标来源或平台不支持时，按品牌返回内置 SVG。
  - 增加内置浏览器品牌图标（SVG 文件通过 `go:embed` 打包，或等价的内嵌资源），覆盖上述主流浏览器；未知品牌与 `browser-default` 返回单独的内置通用浏览器 SVG，不使用其他应用的通用外开图标。
- `internal/web/server.go`
  - `/api/appicon/` 根据返回内容设置正确的 `Content-Type`（PNG / SVG / WebP），缓存头保持不变。
- `public/app.js`
  - 图标请求失败时的兜底区分类型：`browser-*` 与 `browser-default` 使用浏览器轮廓图标，其他打开方式继续使用现有外开箭头图标。
- `internal/web/browsers_test.go`：用假 probe 覆盖大小写不同的默认浏览器 ID、只查询默认浏览器（断言不走白名单/全量扫描）、Safari 的扩展名声明、非 HTML 应用被过滤、Linux 仅使用 `xdg-mime` 与 `Icon=` 解析、系统图标缺失时内置 SVG 回退。
- 本 spec。

## 4. 验收标准

1. 本机 `/api/bootstrap` 的 `openers` 中浏览器只出现系统默认浏览器（Chrome，`defaultBrowser: true`），`/api/appicon/browser-*` 返回 `200 image/png`；其它已安装浏览器（如 Safari）不再被枚举。
2. 默认浏览器在 `LSHandlers` 中为小写 bundle ID 时仍被正确识别为默认浏览器。
3. macOS 只执行一次默认浏览器 `mdfind` 查询，不扫描全部应用、不批量查询主流浏览器 ID；Linux 只执行一次 `xdg-mime` 查询，不调用 `gio mime` 枚举。发现过程不产生可感知的性能开销。
4. 未找到默认浏览器时仍返回无图标的「默认浏览器」兜底项。
5. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
6. Linux 默认浏览器出现在 HTML 打开方式列表，且 `/api/appicon/browser-*` 能从 `.desktop` 的 `Icon=` 解析到图标并返回正确内容类型；缺少可读图标时返回对应品牌的内置 SVG。
7. 未知浏览器与 `browser-default` 显示独立的浏览器图标；非浏览器打开方式仍显示原有通用外开图标。图标获取失败不影响打开行为。

## 5. 验收记录（2026-12-16）

- 真实系统验证：`discoverBrowsers()` 只返回 Google Chrome（系统默认浏览器，`defaultBrowser: true`，`brand: chrome`），使用其 `.icns` 转出的 `image/png`（6768 字节）；Safari 不再被枚举。单次发现耗时约 0.43s。
- 测试断言 macOS 只发 1 次 `mdfind` 查询且不含其它浏览器 ID / 全量应用查询；Linux 只调用 1 次 `xdg-mime`，不再调用 `gio mime`。
- 新增/更新 Go 测试覆盖：默认浏览器 ID 大小写不一致、只发现默认浏览器、`CFBundleTypeExtensions` 的 HTML 声明、Linux `.desktop` 的 `Icon=` 解析、品牌识别、内置 SVG 与通用浏览器图标回退、`/api/appicon/browser-default` 返回 `image/svg+xml`。
- 前端测试覆盖 `isBrowserOpener` 与 `SVG_BROWSER` 失败兜底；`node --test public/*.test.mjs`（380 项）、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 已安装 `/usr/local/bin/cdx` 与 `~/.local/bin/cdx`，`cdx --version` → `cdx 0.16.9 (CDX)`；未自动重启本地 cdx。

