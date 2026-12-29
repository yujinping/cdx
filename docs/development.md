# 开发与测试

[← 返回 README](../README.md)

面向贡献者：测试、模块结构、设计来源与第三方许可。

```bash
go vet ./...
go test ./...                      # 安全、CSRF、Cookie、Host/Origin、RPC 白名单、审批闭环、工作区、上传、SSE 首帧
node --test public/*.test.mjs      # 前端纯函数（渲染、Markdown、diff、变更汇总…）
bash e2e/run-web.sh                # Web E2E：真 cdx 守护进程 + 假 codex + 无头 Chromium

cd desktop
go vet ./...
go test ./...                      # 含 desktop/e2e：真 cdx 守护进程 + 假 codex + Viva headless
go tool viva vet                   # Viva 页面静态检查
```

测试会用临时目录里的假 `codex app-server`（`e2e/fake-codex/fake_codex.py`）跑完整流程，不需要真实模型。
只有 `docs/uat.md` 的人工验收项需要真 codex 与真窗口。

Git 仓库从 0.2.1 基线起步，提交按 `feat/fix/perf/docs` 分组，便于回溯。
当前 `master` 就是 Go 重写版；旧 Node 实现已从工作树移除，但仍保留在 git 历史里，需要时可以从历史中取回。

## 设计来源

配色、圆角、阴影与字体栈参考 [microsoft/FreeHand](https://github.com/microsoft/FreeHand) 的 Web 主题
（MIT License）。只沿用设计语言与 token 取值，未拷贝其前端代码；深色映射写在 `public/style.css` 顶部注释里。

右栏代码高亮使用 [CodeMirror 5](https://codemirror.net/5/)（MIT License），源码与许可证随二进制内嵌在
`public/vendor/codemirror/`（含所用语言 mode 及依赖的 addon，如 `addon/mode/simple.js`），不依赖 CDN，离线也能用。

桌面端基于 [Viva](https://github.com/vivaui/viva)（MIT License），版本锁在 `desktop/go.mod`。
桌面端自带一套轻量语法高亮（`desktop/ui/syntax`），不依赖 Web 端的 CodeMirror。

## 目录

```
cdx/
├── cmd/cdx/                 # CLI：start / stop / restart / status / run，守护进程与状态文件
├── api/                     # Web 与桌面共用的 wire DTO 与路径常量（golden JSON 契约测试）
├── internal/kernel/         # 公共内核：会话/文件/Git/工作区/上传/审批/事件总线等全部领域逻辑
├── internal/web/            # Web 适配器：HTTP/SSE 路由、安全校验、静态文件（只做编解码）
├── internal/appserver/      # codex app-server JSONL 客户端：RPC、通知、审批、重启
├── internal/brandicon/      # 品牌图标
├── internal/version/        # 版本号（可用 -ldflags 覆盖）
├── assets.go                # go:embed public/
├── public/                  # Web UI 静态文件（零构建）
│   ├── index.html
│   ├── style.css
│   ├── app.js               # 前端状态 / SSE / 渲染 / 审批 / 会话管理
│   ├── md.js                # Markdown / diff / ANSI 纯函数渲染器
│   ├── filecm.js            # 右栏代码预览：按需加载本地 CodeMirror 5
│   ├── vendor/codemirror/   # CodeMirror 5.65.16（MIT），内嵌所用语言 mode 与 addon
│   ├── changes.js           # 会话文件变更汇总（纯函数）
│   ├── permissions.js       # 权限三档预设与 sandbox/approval 映射
│   └── sse-worker.js        # 多标签共享一条 EventSource
├── desktop/                 # Viva 原生桌面（独立 Go module：viva + replace 根模块）
│   ├── main.go              # 入口：解析环境/参数、单实例、拉起守护进程、开窗
│   ├── cdxclient/           # 桌面端的 HTTP + SSE 客户端（用 api/ 类型）
│   ├── app/                 # 应用状态模型：会话/消息/审批/设置/用量/事件归约
│   ├── ui/                  # Viva 界面：侧栏、会话区、输入框、右栏、浮层、主题
│   ├── platform/            # 单实例、窗口、菜单、拉起 cdx、本地配置
│   ├── e2e/                 # Desktop E2E（Viva headless + 真 cdx 守护进程 + 假 codex）
│   ├── build-app.sh         # 构建 cdx-desktop.app（viva build → lipo → vtool → icns → 签名）
│   └── package-dmg.sh       # 打包 cdx-desktop.dmg（内嵌 universal cdx）
├── e2e/                     # Web E2E（Playwright）、假 codex、等价矩阵 e2e/parity.md
├── docs/                    # 使用手册、运维、安全、UAT 清单
├── go.mod
├── CHANGELOG.md
└── README.md
```

## 架构约定

- **公共内核 `internal/kernel`**：CLI、Web UI、桌面端都只是界面；领域逻辑只在核心里有一份。
  内核不感知 HTTP 状态码（用 `kernel.Error` 表达领域错误），Web 适配器负责映射。
- **Web 适配器 `internal/web`**：只做路由、鉴权/安全校验、JSON/SSE 编解码与静态资源。
- **桌面端**：全部数据走 `cdx` 守护进程的 HTTP + SSE（与 Web 同一条协议），不直接读状态目录的
  业务文件、不起 `codex` 子进程；界面是 `app.State` 的投影。
- **共享协议 `api/`**：Web 与桌面端共用 wire 类型与路径常量，契约用 golden JSON 锁定。
- **测试分层**：单元/静态测试（Go、`node --test`）→ E2E（`e2e/` 与 `desktop/e2e/`，自动化界面端到端）
  → UAT（`docs/uat.md`，发布前人工验收）。三者不可互相替代。
