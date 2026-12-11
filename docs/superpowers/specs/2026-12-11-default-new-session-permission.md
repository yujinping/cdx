# 设置：新会话默认权限（全局生效）

## 1. 需求

1. 设置 → 常规新增「新会话默认权限」，三档与输入框上方权限选择器一致：仅可查看 / 工作区内修改 / 完全权限。
2. 默认「工作区内修改」；选择结果存 `settings.json`，所有标签页、浏览器和服务端重启后都生效。
3. 只影响**新会话的初始权限**：新建会话时输入框上方的权限选择器自动取这个值；已开始或恢复的会话仍显示该会话自己的权限，当前会话里手动切换权限也不改全局默认。
4. 修改设置后，如果当前正停在新会话界面（尚未发送首条消息），权限选择器立即跟着变；在已有会话里只影响下一次新会话。

## 2. 数据与服务端

`settings.json` 增加：

```go
type AppSettings struct {
    // ...
    DefaultPermission string `json:"defaultPermission"`
}
```

- `LoadSettings`：缺失、空串或未知值都回落 `workspace-write`；合法值 `read-only`、`workspace-write`、`full-access` 原样读取。
- `SaveSettings`：写入允许值；非允许值不出现在持久化结果里（读取时回落）。
- `GET /api/settings` 返回 `defaultPermission`。
- `POST /api/settings` 接受 `defaultPermission` 字符串；不是三个合法值之一时返回 400「defaultPermission 必须是 read-only、workspace-write 或 full-access」。
- `settings.update` audit 带上 `defaultPermission`。

## 3. 前端

1. `public/permissions.js` 新增 `defaultPermissionOf(settings)`：合法值返回，否则 `DEFAULT_PERMISSION`。
2. `public/index.html` 设置 → 常规新增 `<select id="settings-default-permission">`，三个选项，默认选中「工作区内修改」，说明「仅影响新会话初始权限；会话开始后仍可在输入框上方调整」。
3. `public/app.js`：
   - `syncSettingsUi()` 同步下拉值；`change` 时 `saveSetting({ defaultPermission })`，失败回滚并 toast。
   - 新增 `saveDefaultPermission(value)`；保存成功后，若当前没有 `threadId` 且未在运行（就是新会话界面），立即 `state.ddPerm.setValue(value)` 并同步 `appliedPermission`。
   - `buildPermissionOptions()` 的初始值改为 `defaultPermissionOf(state.settings)`，不再读 `localStorage['perm']`。
   - `newThread()` 用 `defaultPermissionOf(state.settings)` 重置权限选择器。
   - 移除 `localStorage['perm']` 的读写；新增 `let appliedPermission` 记录最近一次真正生效的权限，供「完全权限」风险弹窗取消时回退（避免误回退到旧 localStorage 值）。
   - `resumeThread()` 仍用 `presetFromPolicy(...)` 显示该会话自己的权限，并同步 `appliedPermission`。
   - 发送首条消息时 `startTurn()` 继续读取当前 `ddPerm.value`，所以新会话默认值会进入 `thread/start`。

## 4. 文件级改动

- `internal/web/store.go`：`AppSettings.DefaultPermission`、默认值与合法值归一化。
- `internal/web/server.go`：settings 解析、校验、audit、响应。
- `internal/web/server_test.go`：默认值、写入合法值、非法值 400、持久化读取。
- `public/permissions.js` + `public/permissions.test.mjs`（若无则新增）：`defaultPermissionOf` 合法值/缺省/未知值。
- `public/app.js`、`public/index.html`：设置项、默认值接线、移除 LS perm、风险弹窗回退。
- 本 spec。

## 5. 验收标准

1. 设置里选「仅可查看」后，点「新对话」，输入框上方权限显示「仅可查看」；发送首条消息时 `thread/start` 使用 `readOnly` + `on-request`。
2. 在已有会话里改设置，不改变该会话当前权限；退出到新会话后显示新的默认值。
3. 恢复历史会话时显示该会话保存的权限，不显示全局默认值。
4. `POST /api/settings` 传非法 `defaultPermission` 返回 400；重启服务后设置保持。
5. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...` 通过。
