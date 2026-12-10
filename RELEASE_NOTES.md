# v0.15.1 — 2026-12-10

## 新增

- **cdx-gateway**（`cmd/cdx-gateway`）：放在 dsh-auth 与 cdx 之间的 loopback 反代。
  - 改写 `Host` / `Origin`，满足 cdx 的 host / origin 校验；
  - 从 `$CDX_GW_STATE_DIR/token` 读取本机 cdx 启动令牌，注入 `X-Auth-Token`，并覆盖客户端自带的同名头；
  - 认证边界在 dsh-auth：它先校验门户会话，才把请求转给网关；网关只监听 `127.0.0.1`，由 `ssh -R` 隧道暴露；
  - 网关不再判断 URL 前缀、不读写浏览器 Cookie、不解析 `Sec-Fetch-*`，换域名、换 slug、加实例都不需要改网关。
- 规格文档：`docs/superpowers/specs/2026-12-10-cdx-gateway-token-injection.md`；上一版事故复盘已标记被取代。

## 修复

- **iOS Safari 经 dsh-auth 访问 cdx 实例的循环重定向**。根因不在 dsh-auth 的会话校验，而在实例链路的鉴权边界：dsh-auth 已放行页面导航，网关却用 `Sec-Fetch-Dest` 判断是否返回 401；iOS 的 `empty` 不在导航列表里，于是页面被放行、`/api/*` 仍 401，前端 hook 跳登录页，登录页又回实例。0.15.1 的网关不再做这个判断。
- 旧方案把 `codex_web_session` 的 `Path` 收紧到 `/yujinping/codex-home/`，地址一变就复发；该方案已废弃。

## 验证

- `go vet ./...`、`go test ./...` 通过；网关新增 3 个用例（令牌注入与伪造头覆盖、token 缺失 502、上游不可达 502）。
- 本机实测：网关无 Cookie/头 `/api/health` 200；伪造 `X-Auth-Token` 200 且被覆盖；错误 `codex_web_session` 200；iOS 导航头 `/` 200；服务器经 `ssh -R` 访问 200；公网无会话 302 `/login?expired=1`。
- `cdx --version` 应为 `0.15.1`；本版不改 cdx 主程序行为。

## 升级

```
cdx stop && cdx start
```

使用 cdx-gateway 的部署，按 `cmd/cdx-gateway/README.md` 重新构建二进制并重启网关。
