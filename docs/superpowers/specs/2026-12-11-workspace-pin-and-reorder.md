# 工作区拖拽排序 + 右键置顶（可配上限，默认 3）

## 1. 需求

1. 左栏工作区标题栏可拖动排序。
2. 工作区标题栏右键菜单新增「置顶 / 取消置顶」。
3. 置顶数量上限可配置，默认 3；配置入口在 设置 → 常规。
4. 同一工作区只能置顶一次（按路径幂等，不产生重复行）。
5. 新置顶的工作区排在第一行。
6. 置顶行常驻一个「已置顶」图钉标记。

## 2. 数据与顺序模型

`workspaces.json` 的 `Workspace` 增加两个字段（向后兼容，旧文件直接读，`version` 仍为 2）：

```go
type Workspace struct {
    Path     string `json:"path"`
    AddedAt  int64  `json:"addedAt"`
    Pinned   bool   `json:"pinned,omitempty"`
    PinnedAt int64  `json:"pinnedAt,omitempty"`
}
```

顺序即数组顺序，不变量：**置顶块永远在数组最前，块内越新置顶越靠前；未置顶项按手动/追加顺序排在后面**。
左栏 `threadGroups()` 已经按 `state.workspaces` 顺序建组，无需改动。

设置项：`settings.json` 增加 `pinnedMax`（int，默认 3，范围 1–9，越界钳制）。调低上限时自动取消较旧的置顶，只保留最新 N 个；满员时新增置顶自动挤掉最早置顶，置顶永远成功。

## 3. 服务端（`/api/workspaces` POST 新 op）

- `{"op":"pin","path":P}`：已置顶 → 幂等返回 ok（`evicted:0`）；未置顶时把 `Pinned=true`、`PinnedAt=now`、移到数组首位；若置顶数已 ≥ `pinnedMax`，先把最早置顶（`PinnedAt` 最小）改为未置顶并留在置顶块之后，再放入新置顶，响应 `evicted:1`；audit `workspace.pin`。
- `{"op":"unpin","path":P}`：`Pinned=false`，移到置顶块之后的第一个位置（保持其余顺序），audit `workspace.unpin`。
- `{"op":"reorder","paths":[...]}`：按 `paths` 重排；服务端重新施加不变量（置顶项在前、未置顶项在后），`paths` 未覆盖的项按原相对顺序补在对应块末尾。客户端只会在同一块内拖拽，跨块顺序由服务端兜底。
- 三个 op 都返回 `{ok, workspaces, hidden}`，与 add/remove 一致。
- `GET /api/settings` / `POST /api/settings` 增加 `pinnedMax`（默认 3，1–9 钳制）。调低 `pinnedMax` 且当前置顶数超过新上限时，按 `PinnedAt` 从旧到新自动取消多余置顶，保留最新 N 个；响应额外返回 `unpinned`（取消数量）以及更新后的 `workspaces`、`hidden`，并 audit `workspace.pinmax.trim`。

## 4. 前端交互

- **拖拽**：`.ws-row` 加 `draggable="true"`；`dragstart` 从行内按钮 / 小箭头发起时取消。`dragover` 按行中点判定插到前 / 后，显示 2px 强调色插入线；拖动中的行 `opacity: .4`。`drop` 后乐观重排 `state.workspaces` 并 `{op:"reorder"}` 持久化，失败回滚 + toast。
- **块边界**：置顶块与未置顶块之间不允许拖拽穿越（保守，避免歧义）；要改变置顶状态用右键菜单。移动端（`max-width: 821px`）不启用 HTML5 拖拽。
- **右键菜单**：`dirMenuItems()` 在「在访达中显示」前插入「置顶」（未置顶）/「取消置顶」（已置顶）。满员置顶成功但发生挤占时 toast「已置顶，自动取消 1 个较早的置顶」；服务端返回 `ok:false` 时 toast 服务端的 `error.message`，不能静默失败。pin / unpin / reorder 三个 op 的 `ok:false` 都走同一 toast 通道。
- **置顶标记**：置顶行在名字前常驻 12×12 图钉 SVG（lucide pin 路径，`stroke-width: 1.7`、`color: var(--muted-2)`，与名字间距 4px），`title="已置顶"`、`aria-label="已置顶"`；不占 `ws-meta` 位置。
- **设置**：设置 → 常规新增一行「工作区置顶上限」，`<select id="settings-pinned-max">` 1–9，默认 3，说明「默认 3；满员时自动取消最早的置顶，调低上限会取消较旧的置顶」；改动 `saveSetting({ pinnedMax })`，响应 `unpinned > 0` 时 toast「已取消 X 个较早的置顶」并刷新左栏。

## 5. 文件级改动

- `internal/web/store.go`：`Workspace.Pinned/PinnedAt`；`AppSettings.PinnedMax` 读写与钳制。
- `internal/web/server.go`：`pin` / `unpin` / `reorder` op；settings 序列化 `pinnedMax`。
- `internal/web/server_test.go`：pin 幂等、置顶到首位、上限拦截、unpin 回到置顶块之后、reorder 保持不变量。
- `public/wspins.js`（新增，纯函数）：`pinnedMaxOf(settings)`、`pinWorkspace(list, path, max, now)`、`unpinWorkspace(list, path)`、`moveWorkspace(list, from, to, after)`，统一维护块不变量。
- `public/wspins.test.mjs`（新增）：上限、幂等、块内拖拽、跨块拒绝、缺失项保留。
- `public/app.js`：`dirMenuItems`、拖拽事件、`paintWorkspaces` 图钉标记、`savePinnedMax`。
- `public/index.html`：设置行。
- `public/style.css`：拖拽态、插入线、图钉尺寸。
- 本 spec。

## 6. 验收标准

1. 拖动工作区行可改顺序，刷新后顺序保持；置顶块与普通块各自内部可拖，跨块拖拽不生效。
2. 右键「置顶」后该行立即到第一行、出现图钉标记；再次右键为「取消置顶」，取消后回到置顶块之后。
3. 已有 3 个置顶时第 4 个置顶成功：新置顶进第一行，最早的置顶自动取消并留在置顶块之后，toast「已置顶，自动取消 1 个较早的置顶」；重复置顶幂等、不挤占；调低上限到低于当前置顶数时，自动取消较旧置顶并 toast「已取消 X 个较早的置顶」。
4. 重复置顶同一路径不产生重复行。
5. `node --test public/*.test.mjs`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 7. 验收记录（2026-12-11）

- `node --test public/*.test.mjs`：142 通过（新增 `wspins.test.mjs` 8 项）。
- `go vet ./...`、`go test ./...`：通过（新增 `TestWorkspacePinLimitAndReorder`、`TestSettingsPinnedMaxClamp`）。
- `go build -o cdx ./cmd/cdx` 通过，已安装 `/usr/local/bin/cdx`（版本仍为 0.15.7，待视觉确认后发 0.15.8）。
- 实现文件：`internal/web/store.go`、`internal/web/server.go`、`internal/web/server_test.go`、`public/wspins.js`、`public/wspins.test.mjs`、`public/app.js`、`public/index.html`、`public/style.css`。
- 待人工确认：拖拽插入线/跨块禁止、右键置顶与取消置顶、图钉标记、设置项 1–9 与上限 toast、浅色/暗色主题观感。
- 追加（同日）：调低 `pinnedMax` 时自动取消较旧置顶并保留最新 N 个；新增 `TrimPinnedToMax` 与 `TestSettingsLowerPinnedMaxTrimsOldest`，前端 toast「已取消 X 个较早的置顶」。`node --test` 142 通过、`go test ./...` 通过。
- 追加（同日，最终定稿）：满员置顶改为自动挤掉最早置顶（`PinnedAt` 最小），pin 永远成功并返回 `evicted`；前端 toast「已置顶，自动取消 1 个较早的置顶」。`node --test` 143 通过、`go test ./...` 通过，已安装 `/usr/local/bin/cdx`。
