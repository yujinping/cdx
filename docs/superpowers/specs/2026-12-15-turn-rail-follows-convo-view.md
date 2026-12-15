# 步骤条随内容区视图切换：会话轮次 / 产物回合

## 1. 现状与原因

- 右上角步骤条（`#turn-rail` / `#rail-track`）只服务于会话区：`renderTurnRail()` 固定用 `turnGroups()`（按 `state.order` 里的用户消息分组）生成标记，`updateRailActive()` 固定读 `#messages` 的滚动位置，`jumpToTurn()` 固定滚动 `#messages`。
- 切到产物区（`convoView.mode === 'artifacts'`）后，`applyConvoView()` 只隐藏 `#messages`、显示 `#artifact-view`，没有触发步骤条重绘，也没有切换滚动容器。
- 因此在产物区看到的仍是会话轮次的标记（没有减少）；点击标记会滚动被隐藏的 `#messages`，页面上没有任何可见反馈，表现为“点击无反应”。
- 产物区按回合分组渲染（`#artifact-view > section.ap-group`），组内已按路径去重，部分有产物的回合可能不产生可见分组；分组本身没有 `data-turn-id`，步骤条无法定位到对应分组。

## 2. 需求

1. 内容区是会话时：步骤条行为保持不变——每轮一个标记，悬停预览该轮提问/回答，点击滚动 `#messages` 到该轮，当前标记跟随会话滚动。
2. 内容区是产物时：步骤条只显示产物区实际渲染出的回合分组（数量与实际 `ap-group` 数一致，因此会比会话轮次少）；点击滚动 `#artifact-view` 到该回合分组；当前标记跟随产物区滚动。
3. 产物区步骤条的上下顺序与产物页面分组顺序一致（当前为新回合在上）；悬停预览显示该回合的产物文件名。
4. 会话 / 产物切换后立即重绘步骤条（标记数量、顺序、激活项都要换），不能残留另一视图的标记；切换时收起悬停预览。
5. 任一视图下可见分组少于 2 个时步骤条不显示标记（沿用现有规则）。
6. 窄屏（`<= 900px`）隐藏步骤条、右侧滚动条避让等现有布局不变。

## 3. 方案

### 3.1 产物分组可定位

- `paintArtifactView()` 在渲染每个 `<section class="ap-group">` 时写入 `data-turn-id="${esc(turnId)}"`，并在模块内保存当前实际渲染的分组摘要（`turnId`、`label`、文件名列表），供步骤条使用。
- 摘要从去重后的 `groups` 生成，空分组不进入摘要，保证步骤条数量与页面分组严格一致。
- 非产物视图或不渲染时清空该摘要。

### 3.2 步骤条统一成“当前视图的模型”

- 新增 `railModel()`，按 `convoView.mode` 返回：
  - 会话：`scroller = #messages`，分组来自 `turnGroups()`，目标节点 `#messages .item[data-id=...]`，预览标题为提问、正文为回答（现有行为）。
  - 产物：`scroller = #artifact-view`，分组来自 3.1 的渲染摘要，目标节点 `#artifact-view .ap-group[data-turn-id=...]`，预览标题为回合标签（如「第 2 轮 · 14:30」），正文为产物文件名（最多列 6 个，超出显示「等 N 个文件」）。
- 每条标记的数据键改为「模式 + 分组键」的签名；签名变化时重建标记，避免会话/产物互相残留。
- `updateRailActive()` 改为用 `railModel().scroller` 和对应目标节点计算激活项；探针偏移沿用 140px。
- `jumpToTurn()` 泛化为按当前模型滚动当前容器；会话视图保留现有的 `content-visibility` 落点补偿（多次回测），产物视图直接平滑滚动到分组顶部（留 16px 余量）。
- 悬停预览读取当前模型的分组数据。

### 3.3 事件与刷新时机

- `initTurnRail()` 同时给 `#messages` 和 `#artifact-view` 绑定滚动监听（调用 `scheduleRailActive`）。
- `paintArtifactView()` 结束时调用 `invalidateRailPositions(); scheduleRailRender()`，保证新产物/切换会话后步骤条同步。
- `applyConvoView()` 与 `setConvoView()` 结束时调用 `invalidateRailPositions(); hideRailPreview(); scheduleRailRender()`，切换视图立即重绘。
- 现有 `ResizeObserver` 继续观察 `#messages`，并增加观察 `#artifact-view`。

## 4. 文件级改动

- `public/app.js`：产物分组补 `data-turn-id` 并保存渲染摘要；新增 `railModel()`；`renderTurnRail` / `updateRailActive` / `showRailPreview` / `jumpToTurn` 改为按当前模型工作；`initTurnRail` 绑定产物区滚动与尺寸监听；`paintArtifactView` / `applyConvoView` / `setConvoView` 触发步骤条刷新。
- `public/turn-rail-view.test.mjs`（新增）：覆盖产物分组带 `data-turn-id`、步骤条按 `convoView.mode` 选择数据源与滚动容器、点击在当前视图滚动、滚动监听同时覆盖产物区、切换视图重绘、少于 2 组隐藏、预览文件名校验。
- 本 spec。

## 5. 验收标准

1. 会话视图：步骤条数量、悬停预览、点击跳转、滚动激活与当前一致。
2. 产物视图：步骤条数量等于产物页实际分组数（少于会话轮数），点击后 `#artifact-view` 滚到对应回合分组并停在该分组顶部附近；悬停预览显示该回合产物文件名。
3. 产物视图上下滚动时激活标记跟随；无产物回合不出现标记。
4. 会话 / 产物来回切换后立即看到对应步骤条，不残留上一种视图的标记，点击均可用。
5. 可见分组少于 2 个时不显示标记；`<= 900px` 行为与现有布局测试不变。
6. `node --test public/*.test.mjs`、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 6. Ruling

- 产物视图的步骤条按「页面实际渲染分组」计数，而不是按「有产物记录的回合」计数：去重后空回合没有可滚到的位置，不应出现空标记。
- 产物视图保持页面现状的倒序（新回合在上），步骤条与页面视觉顺序一致，不为步骤条单独翻转。
