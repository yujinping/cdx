> **已被 [《cdx-gateway 改为注入启动令牌》](2026-12-10-cdx-gateway-token-injection.md) 取代（2026-12-10 12:58）。**
> 保留作事故记录：本文的 Cookie/Path 方案只在固定前缀下成立，换地址会复发。

# 规格：修复 codex-home 在 iOS 上的循环重定向（cdx-gateway 导航判定）

> 状态：**已实现并验证（本机 + 隧道）** · 2026-12-10 · 只改本机 `~/.dsh/cdx-gateway`，不改 cdx 代码

**一句话：** iOS Safari 打开 `/yujinping/codex-home/` 时 `Sec-Fetch-Dest: empty`、`Sec-Fetch-Mode: navigate`，cdx-gateway 的 `isNavigation` 只认 `dest`，把页面导航当成 XHR 放行，dsh-auth 永远收不到那个用于下发启动令牌的 401；叠加 `codex` 与 `codex-home` 共用 `codex_web_session; Path=/` 互相覆盖，页面加载后 API 全部 401，注入的钩子跳 `/login`，登录页又因门户会话仍有效自动跳回实例，形成约 1.5 秒一轮的循环。

---

## 0. 现象与证据

线上 `https://dsh.yujinping.top/yujinping/codex-home/` 在 iPhone 上反复跳转，约 1.5–2 秒一轮。Caddy 访问日志（2026-12-10 12:34:53 起，iPhone iOS 18.7 / Safari 27.2）每轮固定为：

| 请求 | 状态 | Sec-Fetch |
| --- | --- | --- |
| `GET /yujinping/codex-home/` | 200 | `Dest: empty`, `Mode: navigate` |
| `GET .../api/events`、`/api/bootstrap` 等 | 401 | `Dest: empty`, `Mode: cors` |
| `GET .../sw.js` | 401 | 无 Sec-Fetch-* |
| `GET /login?expired=1&next=%2Fyujinping%2Fcodex-home%2F` | 200 | `Dest: document` |
| 再次 `GET /yujinping/codex-home/` | 200 | 同上 |

本机复现（不经过 dsh-auth，直连 `127.0.0.1:5298`）：

```
iOS 导航头（dest=empty, mode=navigate, 无 Cookie） -> 200   ← 应为 401
桌面导航头（dest=document, mode=navigate, 无 Cookie） -> 401
API（dest=empty, mode=cors）                      -> 401
带 ?token=…                                      -> 302 + Set-Cookie
```

## 1. 根因链

1. cdx 的 `CDX_REQUIRE_AUTH` 未开启（`cmd/cdx/main.go:308`），HTML 文档即使未认证也返回 200；认证靠 cdx-gateway 在「页面导航」上主动返回 401，再由 dsh-auth 302 到 `?token=…` 完成首次下发 Cookie。
2. `~/.dsh/cdx-gateway/main.go:121` 的 `isNavigation` 是 dsh-auth 修复前的旧版本：只看 `Purpose` 与 `Sec-Fetch-Dest`，不看 `Sec-Fetch-Mode`。
3. iOS Safari 做整页导航时会把 `Sec-Fetch-Dest` 标成 `empty`（WebKit 已知行为），只带 `Sec-Fetch-Mode: navigate`。旧逻辑据此判定「不是导航」→ 不放 401 → 请求直通 cdx → cdx 返回未认证的 `index.html` 200。
4. 因为没有任何导航 401 到达 dsh-auth，`redirectGuard` 与启动令牌引导都没有机会执行，浏览器拿不到 `codex_web_session`。
5. 页面加载后 `/api/bootstrap` 等请求 401（cdx `authed()` 校验 `codex_web_session`）；dsh-auth 注入的 `dshAuthHook` 把任意 401 变成 `location.replace("/login?expired=1&next=…")`。
6. 登录页 `LoginView.vue` 挂载时请求 `/session`，门户会话仍有效（`authenticated: true`），于是 `location.replace(next)` 回到实例，回到第 1 步。

`sw.js` 401 是无 Sec-Fetch 头时网关仍按导航处理、而 Cookie 恰好缺失的旁证；`manifest.webmanifest` 与它无关——那是 `<link rel=manifest>` 默认不带凭证，被 dsh-auth 的实例鉴权拒绝，属于预期。

### 1.1 触发因素：同名 Cookie 在多实例间互相覆盖

Caddy 访问日志同一时刻（12:34:40–12:34:56）给出完整切换链：

1. `12:34:40 GET /api/instances?from=codex-home`：用户在 codex-home 里打开实例切换。
2. `12:34:44 GET /yujinping/codex/` → 302 → `?token=6d26cf11…` → 200：codex 的会话 Cookie 已被 codex-home 的 `codex_web_session` 覆盖，于是重新引导，并用 `Path=/` 写回 **codex 的令牌**。
3. `12:34:53 GET /yujinping/codex-home/`（dest=empty、mode=navigate，带 Cookie）→ 200：带的是 codex 的 Cookie，网关因 iOS 判定放行，未引导。
4. `12:34:55 GET .../sw.js` 401、随后 `api/*` 401、`/login` 200、再回实例：进入循环。

根因是 cdx 固定 `Set-Cookie: codex_web_session=…; Path=/`，两个实例同主机共享 Cookie 空间；切换实例即互相踢下线。重启只是让用户更频繁地切换/重新登录，放大了这次覆盖。

## 2. 是不是 dsh-auth 的 bug

**根因不是 dsh-auth。** 线上 dsh-auth 0.8.2 构建于 commit `8be5a35`（2026-12-09 18:49），该提交已经把 `isNavigation` 改成优先看 `Sec-Fetch-Mode: navigate`，并带 iOS dest=empty 的注释与回归用例。真正过期的是本机 gateway 里复制的那份旧判定。

dsh-auth 有一个**放大器**（本次不改，记为已知问题）：`/login` 在门户会话有效时无条件 `location.replace(next)` 回实例，使「实例持续 401」变成前端无限循环，而不是停在错误提示上。服务端 20 秒防环窗口只挡 302，挡不住前端钩子。

## 3. 修复

把 gateway 的 `isNavigation` 与 dsh-auth `server.go:1381` 对齐：

1. 先判方法只允许 GET/HEAD；
2. `Sec-Fetch-Mode` 为 `navigate`（大小写不敏感）直接判定为导航；
3. 否则维持原 `Sec-Fetch-Dest` 白名单（`""`、`document`、`iframe`、`frame`、`embed`、`object`）；
4. `Purpose: prefetch/preview` 仍直接排除。

同时把本实例下发的 `codex_web_session` 的 `Path` 收到 `/yujinping/codex-home/`（网关新增 `CDX_GW_COOKIE_PATH`，在 `ModifyResponse` 里改写 `Set-Cookie`），让两个 cdx 实例各持一份 Cookie，消除触发器。

只改判定与 Cookie 作用域，不改令牌/代理逻辑。

## 4. 非目标

- 不开启 `CDX_REQUIRE_AUTH`，不重启 cdx（会打断正在跑的会话，且 AGENTS.md 禁止自动重启 cdx）。
- 不改 dsh-auth 的登录页自动返回逻辑（另开规格）。
- 不改 cdx 的静态资源鉴权模型。

## 5. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `~/.dsh/cdx-gateway/main.go` | `isNavigation` 增加 `Sec-Fetch-Mode: navigate` 判定 |
| `~/.dsh/cdx-gateway/main_test.go` | 新增表驱动测试，覆盖 iOS 导航 / XHR / 缺头 / POST |
| `~/.dsh/cdx-gateway/README.md` | 排障一节补充 iOS 判定与 Cookie 作用域说明 |
| `~/Library/LaunchAgents/com.cdx.remote.gateway-5299.plist` | 新增 `CDX_GW_COOKIE_PATH=/yujinping/codex-home/` |
| 本文档 | 根因与验收记录 |

## 6. 验收标准

- [x] `go test ./...` 通过；修复前「iOS 整页导航」用例为红（`isNavigation() = false, want true`）。
- [x] `curl` 矩阵：iOS 导航无 Cookie → 401；桌面导航无 Cookie → 401；API → 401；`?token=` → 302 + `Set-Cookie: …; Path=/yujinping/codex-home/`；带正确 Cookie 的 iOS 导航 → 200；双 Cookie 且本实例在前 → 200。
- [x] 经服务器隧道复验：`127.0.0.1:5298` 对 iOS 导航头返回 401，`?token=` 返回作用域正确的 Set-Cookie。
- [ ] iPhone 真机首次打开只跳一次 `?token=…`，随后正常加载（待人工）。
- [ ] 桌面浏览器行为不变（待人工）。
- [ ] dsh-auth `auth.log` 不再出现 `codex-home` 的 `上游 401 再次出现（20 秒内）` 连刷（待人工复验）。

## 7. Ruling

- 用户原话「解决并查找根因」视为对本次修复的授权；因改动不在 cdx 仓库、且线上正在故障，先落 gateway 热修，规格留档。
- `manifest.webmanifest` 的 401 不在本次范围：`<link rel=manifest>` 默认不带凭证，被 dsh-auth 的实例鉴权拒绝，属预期；与循环无关。
## 7. 实施记录（2026-12-10 12:49）

- 网关二进制 12:49:41 重启，PID 93522；环境 `CDX_GW_COOKIE_PATH=/yujinping/codex-home/` 已生效（旧进程无此变量）。
- 直连 `127.0.0.1:5298` 用「错误+正确」两份同名 Cookie 的两种顺序验证：导航均 200；仅错误 Cookie 时 API 401；无 Cookie 导航 401；`?token=` 仍 302 且 `Set-Cookie` 带 `/yujinping/codex-home/`。
- 未覆盖公网整链（需真实 `dsh_portal_session`），由用户 iPhone 复验；若仍循环，按第 6 节排查。
