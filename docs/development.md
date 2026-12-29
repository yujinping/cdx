# 开发与测试

[← 返回 README](../README.md)

面向贡献者：测试、代码结构、设计来源与第三方许可。

```bash
go vet ./...
go test ./...   # 安全、CSRF、Cookie、Host/Origin、RPC 白名单、审批闭环、工作区、上传、SSE 首帧
```

测试会用临时目录里的假 `codex app-server`（Python 脚本）跑完整 HTTP 流程，不需要真实模型。

Git 仓库从 0.2.1 基线起步，提交按 `feat/fix/perf/docs` 分组，便于回溯。
当前 `master` 就是 Go 重写版；旧 Node 实现已从工作树移除，但仍保留在 git 历史里，需要时可以从历史中取回。

## 设计来源

配色、圆角、阴影与字体栈参考 [microsoft/FreeHand](https://github.com/microsoft/FreeHand) 的 Web 主题
（MIT License）。只沿用设计语言与 token 取值，未拷贝其前端代码；深色映射写在 `public/style.css` 顶部注释里。

右栏代码高亮使用 [CodeMirror 5](https://codemirror.net/5/)（MIT License），源码与许可证随二进制内嵌在
`public/vendor/codemirror/`（含所用语言 mode 及依赖的 addon，如 `addon/mode/simple.js`），不依赖 CDN，离线也能用。

## 目录

```
codex-web/
├── cmd/cdx/main.go         # CLI：start / stop / restart / status / run，守护进程与状态文件
├── internal/appserver/     # codex app-server JSONL 客户端：RPC、通知、审批、重启
├── internal/web/           # HTTP/SSE、安全校验、文件/工作区、上传、审计
├── internal/version/       # 版本号（可用 -ldflags 覆盖）
├── assets.go               # go:embed public/
├── install.sh              # 一键安装（curl | bash）
├── docs/wsl.md             # Windows / WSL2 使用说明
├── public/
│   ├── index.html
│   ├── style.css
│   ├── app.js              # 前端状态 / SSE / 渲染 / 审批 / 会话管理
│   ├── md.js               # Markdown / diff / ANSI 纯函数渲染器
│   ├── filecm.js           # 右栏代码预览：按需加载本地 CodeMirror 5
│   ├── vendor/codemirror/  # CodeMirror 5.65.16（MIT），内嵌所用语言 mode 与 addon
│   ├── changes.js          # 会话文件变更汇总（纯函数）
│   ├── permissions.js      # 权限三档预设与 sandbox/approval 映射
│   └── sse-worker.js       # 多标签共享一条 EventSource
├── go.mod
├── CHANGELOG.md
└── README.md
```
