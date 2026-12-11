# 输入框上方工作区图标统一尺寸与线条规格

## 1. 问题

分支行最左侧的「工作区」图标目前是实心文件夹（16 viewBox，14×14），而右侧「Git 分支」是描边图标（16 viewBox，`stroke-width: 1.3`，14×14）。实心图形占满 viewBox，视觉上比分支图标更大更重；只读态两者又统一被 CSS 压到 13×13，和选择态 14×14 不一致。

## 2. 方案

1. 工作区选择器与只读态都换成 **lucide `box` 容器盒子**描边图标：
   - `viewBox="0 0 24 24"`，`width="14" height="14"`，`fill="none"`，`stroke="currentColor"`，`stroke-width="2"`，圆角连接。
   - 24 viewBox 下 2px 描边在 14px 显示时约 1.17px，与分支图标 16 viewBox 下 1.3px（约 1.14px）视觉一致；图形外接框约 10.5×11.7px，也与分支图标约 10.8×12.4px 接近。
2. 图标只保留一份定义：`public/brandicons.js` 新增 `workspaceIcon()`；`app.js` 的工作区下拉用它，`index.html` 的只读图标改为占位 `<span id="ws-ro-ico">`，启动时注入。
3. 尺寸统一为 14×14：
   - `.branch-dd .dd-ico svg { width: 14px; height: 14px; }`
   - `.branch-ro .branch-ico { width: 14px; height: 14px; }`
   - `#ws-ro-ico svg { width: 14px; height: 14px; display: block; }`
4. 分支图标本身不改，只读态从 13px 提到 14px，与选择态一致。

## 3. 文件级改动

- `public/brandicons.js`：新增 `workspaceIcon()` 常量与导出。
- `public/brandicons.test.mjs`：断言 24 viewBox、14×14、`stroke-width: 2`、无填充、含盒子路径；`index.html` 只读占位存在且不再内联旧实心文件夹路径。
- `public/app.js`：导入 `workspaceIcon`，工作区下拉 `icon` 改用它；启动时把图标注入 `#ws-ro-ico`。
- `public/index.html`：只读工作区图标改为占位 span。
- `public/style.css`：上述 14×14 规则。

## 4. 验收标准

1. 新会话、只读会话两种状态下，工作区图标与 Git 分支图标显示尺寸一致（14×14），线条粗细观感一致。
2. 工作区图标为描边盒子，不再是实心文件夹；浅色/暗色都跟随 `currentColor`。
3. `node --test public/*.test.mjs` 通过。
4. 构建安装后人工确认视觉一致。

## 5. 验收记录（2026-12-11）

- `public/brandicons.js` 新增 `workspaceIcon()`（24 viewBox、14×14、描边 2），工作区下拉与只读态共用。
- 只读态 `#ws-ro-ico` 启动时注入；`.branch-ro .branch-ico`、`#ws-ro-ico svg`、`.branch-dd .dd-ico svg` 统一 14×14。
- `node --test public/*.test.mjs` 146 通过（新增 3 项图标规格测试），`go vet ./...`、`go test ./...` 通过。
- 已安装 `/usr/local/bin/cdx`（版本仍为 0.15.7），待人工重启确认浅色/暗色视觉一致。
