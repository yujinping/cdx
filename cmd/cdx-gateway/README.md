# cdx-gateway

把 dsh-auth（或任意已经做过身份校验的反向代理）的实例端口，桥接到本机 cdx 的
`127.0.0.1:<cdx port>`。它解决两件事：

1. cdx 的 `hostAllowed` / `originAllowed` 只认 `127.0.0.1:<自己的端口>`，而上游代理
   转发时用的是实例端口，需要改写 `Host` / `Origin`；
2. cdx 的 `/api/*` 要求登录态。网关从本机 cdx 的状态目录读取启动令牌，给每个转发
   请求注入 `X-Auth-Token`，并覆盖客户端自带的同名头。

认证边界在 dsh-auth：它先用门户会话校验请求，通过后才转发到本网关；网关只监听
loopback，由 `ssh -R` 隧道暴露给 dsh-auth。因此网关**不判断 URL 前缀、不读写浏览器
Cookie、不解析 `Sec-Fetch-*`**——换域名、换 slug、换实例都只改 dsh-auth 的路由。

## 构建

```bash
go build -trimpath -o cdx-gateway ./cmd/cdx-gateway
```

## 运行

```bash
CDX_GW_LISTEN=127.0.0.1:5298 \
CDX_GW_STATE_DIR="$HOME/.config/cdx/states" \
./cdx-gateway
```

| 环境变量 | 默认 | 说明 |
| --- | --- | --- |
| `CDX_GW_LISTEN` | `127.0.0.1:5298` | 监听地址；只应使用 loopback |
| `CDX_GW_STATE_DIR` | `$HOME/.config/cdx/states`（兼容回退到 `$HOME/.codex-web`） | cdx 状态目录，读取 `token` 与 `cdx.port` |

`cdx.port` 不存在时回落到 `5299`。cdx 重启会换令牌和端口，网关每 2 秒重新读取一次。

## 部署（macOS launchd 示例）

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.example.cdx-gateway</string>
  <key>ProgramArguments</key>
  <array><string>/Users/you/.local/bin/cdx-gateway</string></array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>CDX_GW_LISTEN</key><string>127.0.0.1:5298</string>
    <key>CDX_GW_STATE_DIR</key><string>/Users/you/.config/cdx/states</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>/Users/you/Library/Logs/cdx-gateway.log</string>
  <key>StandardErrorPath</key><string>/Users/you/Library/Logs/cdx-gateway.log</string>
</dict>
</plist>
```

远端主机：

```bash
ssh -R 127.0.0.1:5298:127.0.0.1:5298 you@gateway-host
```

dsh-auth 把实例的上游地址指到 `127.0.0.1:5298` 即可。

## 安全

- 令牌等价于 cdx 的完整 API 权限；不要监听 `0.0.0.0`，不要把端口暴露到公网。
- 网关信任到达它的请求。dsh-auth 必须先做会话校验；不要把网关直接挂到 Caddy。
- 客户端自带的 `X-Auth-Token` 会被覆盖，不能被用来借网关注入别的令牌。
- 状态目录权限应保持 `0700`（cdx 自己会创建）。

## 排障

- `cdx token 不可用`（502）：`$CDX_GW_STATE_DIR/token` 不存在或为空；先启动 cdx。
- `cdx 上游不可用`（502）：`cdx.port` 指向的端口没有监听；用 `cdx status` 确认。
- 页面能开但 API 401：确认 dsh-auth 走的是本网关，且 cdx 版本支持 `X-Auth-Token`。
