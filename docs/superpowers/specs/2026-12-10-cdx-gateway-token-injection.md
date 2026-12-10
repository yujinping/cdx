# cdx-gateway 改为注入启动令牌（取代 Cookie/Path 方案）

- 日期：2026-12-10
- 状态：已实现并部署（本机 127.0.0.1:5298），待 iPhone 复验
- 取代：`docs/superpowers/specs/2026-12-10-cdx-gateway-ios-nav-loop.md`
- 变更范围：仅本机 `~/.dsh/cdx-gateway`（源码、测试、plist、README）；cdx 与 dsh-auth 不改

## 1. 为什么换方案

上一版把 cdx 的 `codex_web_session` Cookie 的 `Path` 收到
`/yujinping/codex-home/`，并在网关里按 `Sec-Fetch-*` 判导航、对未登录页面回 401。
它修好了这次的循环，但把**实例地址写进了配置**：

- `CDX_GW_COOKIE_PATH` 写死 `/yujinping/codex-home/`；换 slug、换域名、加实例都要改
  plist 并重启网关，忘了就复发。
- 认证仍依赖浏览器 Cookie。同主机多实例共用 `codex_web_session; Path=/`，只是靠
  Path 隔离；地址一变，Path 对不上，401/引导链又回到旧状态。
- 网关还要复制 dsh-auth 的导航判定（iOS `dest=empty, mode=navigate`），两边漂移就再坏一次。

结论：**认证不该由「浏览器带哪个 Cookie」决定，也不该让网关知道 URL 前缀。**

## 2. 新方案：dsh-auth 认证，网关注入令牌

拓扑不变：

```
浏览器 → Caddy → dsh-auth（校验门户会话）→ ssh -R 127.0.0.1:5298
       → cdx-gateway → 127.0.0.1:5299 cdx
```

`dsh-auth` 在 `handleTenantProxy` / `handleInstanceOrigin` 里已经用 `loadSession`
校验过门户会话，通过后才进 `serveInstance`。网关位于这条链路的下游，只监听
loopback，所以它可以信任「到达它的请求已经过 dsh-auth」：

1. 每个转发请求删除客户端自带的 `X-Auth-Token`；
2. 从 `<CDX_GW_STATE_DIR>/token` 读本机 cdx 的启动令牌，写入 `X-Auth-Token`；
3. 继续改写 `Host` / `Origin`（cdx 的 rebinding 校验需要）。

cdx 的 `authed` 本来就接受 `X-Auth-Token`（`internal/web/server.go:338`），
所有 `/api/*` 在 `server.go:223` 统一走它，文档请求在 `RequireAuth` 打开时也走它。
因此经过 dsh-auth 的请求在 cdx 侧全部是已登录状态，不会再产生「页面 200、API 401」，
也就没有 `?token=` 引导、没有登录页回跳、没有循环。

网关不再需要：

- `CDX_GW_COOKIE_PATH` / `scopeSessionCookie`（Set-Cookie Path 改写）
- `preferSessionCookie` / `hasSessionCookie`（同名 Cookie 去重）
- `isNavigation`（iOS 导航判定）
- `session-id` 读取

只保留 `CDX_GW_LISTEN`、`CDX_GW_STATE_DIR` 两个与环境无关的配置。

## 3. 为什么安全

- 5298 只监听 `127.0.0.1`；远端唯一入口是 dsh-auth 的 `ssh -R` 隧道，dsh-auth 在
  反代前做会话校验与 `user == URL 第一段` 校验。
- 注入的令牌是 cdx 自己的启动令牌，不是新增秘密；能读 `~/.codex-web/token` 的本机
  进程本来就能直接登录 cdx。
- 客户端自带的 `X-Auth-Token` 被覆盖，不能借网关注入别人的令牌。
- 令牌不下发浏览器：它只出现在网关到 cdx 的 loopback 请求头里。
- 代价：本机（以及服务器上能连到 127.0.0.1:5298 的进程）不再被网关的 Cookie 门挡。
  这条门原本只拦「页面导航」，API 本来就不拦；5298 是 loopback，服务器为单用户
  root 部署，风险可接受。若将来多用户共用服务器，应改为「网关校验 dsh-auth 签名头」
  或把隧道端口收进独立网络命名空间。

## 4. 代码改动

`/Users/yujinping/.dsh/cdx-gateway/main.go`

- 删除 Cookie/导航相关常量与函数。
- `readToken()`：读 `<state>/token`，2 秒缓存，跟随 cdx 重启换令牌。
- `newProxy(upstreamHost, readToken)`：Director 里 `Del` 后 `Set` `X-Auth-Token`，
  保留 Host/Origin 改写。
- `newHandler`：令牌不可读时直接 502，避免把空令牌转给 cdx 再触发一轮 401 引导。
- `main`：去掉 `CDX_GW_COOKIE_PATH` 解析。

`main_test.go`：

- `TestProxyInjectsTokenAndRewritesHostOrigin`：客户端伪造 `X-Auth-Token: client-supplied`，
  上游必须收到真实令牌；Host 改写为上游 host；Origin 改写为 `http://<upstream>`；Path 保留。
- `TestMissingTokenReturnsBadGateway`：令牌为空 → 502，且不转发。
- `TestUpstreamUnavailableReturnsBadGateway`：上游不可达 → 502。

`~/Library/LaunchAgents/com.cdx.remote.gateway-5299.plist`：移除 `CDX_GW_COOKIE_PATH`。

`README.md`：认证模型、环境变量、排障全部改为令牌注入。

## 5. 验收（2026-12-10 12:58 实测）

| 请求 | 结果 |
| --- | --- |
| `curl 127.0.0.1:5299/api/health -H "X-Auth-Token: <token>"` | 200 |
| `curl 127.0.0.1:5298/api/health`（无 Cookie/头） | 200 |
| 同上，客户端带 `X-Auth-Token: evil` | 200（被网关覆盖） |
| 同上，带错误的 `codex_web_session` | 200（走令牌，不看 Cookie） |
| `curl 127.0.0.1:5298/`（iOS 导航头） | 200 |
| 服务器 `curl 127.0.0.1:5298/api/health`（经 ssh -R） | 200 |
| 公网无会话 `https://dsh.yujinping.top/yujinping/codex-home/` | 302 `/login?expired=1` |

## 6. 回滚

```bash
cp ~/.dsh/cdx-gateway/cdx-gateway.bak.20261210d ~/.dsh/cdx-gateway/cdx-gateway
launchctl kickstart -k gui/$(id -u)/com.cdx.remote.gateway-5299
```

旧二进制是「Cookie + Path 作用域」版本，回滚后需把 plist 的 `CDX_GW_COOKIE_PATH`
加回 `/yujinping/codex-home/`。

## 7. 未做 / 后续

- `dsh-auth` 登录页在 `expired=1` 且会话仍有效时自动回 `next`，仍可能把子资源 401
  放大成乒乓；本次链路已不产生 401，建议另开规格收敛该行为。
- 旧 Service Worker 可能缓存旧页面；iPhone 复验前可清理一次网站数据。
- 网关仍不在 git；建议收进 cdx 仓库（本 spec 只记录设计，不动部署路径）。
