# 安全模型

[← 返回 README](../README.md)

这是本机单用户工具；下面是默认防护与子路径部署说明。

这是本机单用户工具，但仍然做了几层防护：

- 只绑定 `127.0.0.1`，默认随机 token；token 只用于换取 7 天有效的 HttpOnly Cookie，文档页会 302 清洗地址栏
- 所有 `/api/*` 需要认证；写操作要求 `Content-Type: application/json`、同源 Origin 和 `X-Codex-Web: 1`（挡住跨站表单/CSRF）
- 校验 Host 必须是 `127.0.0.1/localhost/[::1]` + 当前端口（挡住 DNS rebinding）
- 响应带 CSP、`X-Frame-Options: DENY`、`nosniff`、`Referrer-Policy: no-referrer`
- `/api/rpc` 只允许白名单里的 app-server 方法
- 审批决定落审计日志；「完全放行」需确认且重启后不保留

### 外部打开 HTML

cdx 只把服务端机器上当前探测到的应用条目交给浏览器，`/api/open` 按不透明 ID 重新验证，不接受客户端提供的命令、应用路径或启动参数。HTML 只由用户点击交给操作系统安装的浏览器打开原文件；脚本运行在浏览器的本地文件规则下，不属于 cdx 页面的权限，也不会经过 cdx 的 HTTP 源。

### 挂载在子路径 / dsh-auth

前端已支持任意路径前缀，例如 `https://dsh.yujinping.top/yujinping/codex/`。Codex 仍只监听 `127.0.0.1:5299`，由 dsh-auth 做登录和反向代理：

```bash
dsh-auth user instance add yujinping codex \
  -name Codex -port 5299 \
  -dsh-home /var/lib/codex \
  -token-log /var/lib/codex/.config/cdx/states/dsh-token.log
systemctl restart dsh-auth
```

Codex 侧需要两个环境变量（systemd 或启动脚本）：

```ini
Environment=CDX_REQUIRE_AUTH=1
Environment=CDX_DSH_TOKEN_LOG=/var/lib/codex/.config/cdx/states/dsh-token.log
```

`CDX_REQUIRE_AUTH=1` 让未登录的页面导航返回 401，dsh-auth 会用实例的启动令牌 302 到 `?token=…`；Codex 换取自己的 HttpOnly Cookie 后用相对地址 `./` 回跳，路径前缀不会丢。之后浏览器同时持有 dsh-auth 的 `dsh_portal_session` 和 Codex 的 `codex_web_session`，SSE 与审批都正常。
