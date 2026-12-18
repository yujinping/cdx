# 使用终端打开实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox syntax.

**Goal:** 从左侧工作区树节点、文件树和右栏文件标签的右键菜单，在服务端电脑的系统终端中打开目标目录。

**Architecture:** 新增 `/api/open-terminal`，服务端验证路径并把文件解析为父目录，再交给按操作系统选择的终端启动器。前端继续复用统一菜单构造器，但只有三个指定入口显式启用终端项。

**Tech Stack:** Go `net/http` / `os/exec`，原生 JavaScript/CSS，Node 静态行为测试与 Go `testing`。

**Spec:** `docs/superpowers/specs/2026-12-18-open-in-terminal.md`

## 约束

- 不执行浏览器传来的命令文本，路径中的特殊字符不得被解释成 shell 语法。
- 只给左侧工作区树目录节点、文件树节点和普通文件标签启用入口，不改变其他共用菜单。
- 启动失败不改动菜单来源对应的 UI 状态；成功不显示成功提示。
- 不新增第三方依赖，不提交或推送。

## Task 1: 服务端路径验证与终端启动

**Files:** `internal/web/server.go`、新终端启动文件、新增 `internal/web/open_terminal_test.go`

- [x] 先写 handler 测试：目录传自身、文件传父目录、不存在和错误类型失败、启动器错误被返回，并断言伪造启动器收到的精确工作目录。
- [x] 运行新增测试，确认因接口和 handler 尚不存在而失败。
- [x] 注册独立 POST 接口；路径解析沿用现有本地文件接口，验证后只传目录给可替换的启动器；成功写审计并返回目录。
- [x] 用纯命令计划函数测试 macOS、Linux、Windows 的命令和工作目录参数，实际启动保持为最小系统调用，不在测试中弹终端。
- [x] 运行 `go test ./internal/web -run 'OpenTerminal|TerminalLaunch'` 至通过，再运行整个包。

## Task 2: 三个菜单入口

**Files:** `public/app.js`、新增 `public/open-terminal-menu.test.mjs`

- [x] 先写行为测试：目录、文件和文件标签的右键及标签键盘菜单传正确路径；左侧工作区树右键打开原工作区菜单并带终端项；其他共用菜单仍不出现该项；接口失败提示原因。
- [x] 运行新增测试，确认因菜单开关和接口调用尚不存在而失败。
- [x] 给共用菜单构造器增加显式开关，在指定入口启用；新增调用 `/api/open-terminal` 的动作和菜单图标。
- [x] 左侧工作区树目前只阻止浏览器菜单，需在目录行的 `contextmenu` 中打开 `wsMenuItems()`，终端项只由该右键菜单启用，会话条目无此行为。
- [x] 运行新增测试至通过，再运行 `node --test public/*.test.mjs` 并修正因菜单契约变化而需要更新的旧断言。

## Task 3: 整体验证

- [x] 对照 spec 的七条验收标准逐项检查。
- [x] 运行 `node --test public/*.test.mjs`、`go test ./internal/web`、`go test ./...`；失败若由本次改动引入则修复并重跑。

## Task 4: 尊重用户配置的默认终端

**Files:** `internal/web/open_terminal.go`、`internal/web/open_terminal_test.go`、spec

- [x] 先补失败测试：Unix `TERMINAL` 优先；macOS 无覆盖时读取 LaunchServices 中可执行文件的默认应用并以应用标识打开；Linux 无覆盖时使用 `xdg-terminal-exec --dir`；Windows 用新控制台交给系统“默认终端”决定宿主；配置值不可用时报告错误而不静默回退。
- [x] 实现 LaunchServices plist 解析（`plutil` 转 JSON，仅标准库），配置了默认终端但启动失败时原样返回失败。
- [x] macOS 通过 `open` 启动时等待其返回，以捕获应用无法打开的错误。
- [x] 运行完整测试、vet、构建并安装；发布需等待用户本地验证确认。
