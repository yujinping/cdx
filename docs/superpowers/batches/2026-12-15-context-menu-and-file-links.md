# 批次：自定义右键菜单与模型输出文件链接

> 模式：无人值守
> 批准：2026-12-15 — 本批次内所有 spec 视为已批准，不再逐条确认
> 失败策略：跳过继续，连续 2 个失败整批停机
> 提交策略：不提交；保留基线已有的未提交改动
> 可写范围：public/**、internal/web/**、docs/usage.md、docs/superpowers/specs/**
> 禁写：AGENTS.md、go.mod、go.sum、CHANGELOG.md、RELEASE_NOTES.md、internal/version/version.go、.github/**

## 任务表

| ID | 交付 | 依据 | 依赖 | 人工 |
| --- | --- | --- | --- | --- |
| B1 | 实现 | specs/2026-12-15-custom-context-menu.md | | |
| B2 | 实现 | specs/2026-12-15-model-output-file-links.md | B1 | |

## 批次级约束

- 每任务开始前记 `git status --short` 基线；保留并避开基线已有的 `public/app.js`、`public/style.css`、`public/mdpreview.js`、`public/mdpreview.test.mjs` 改动
- 不清理、不提交与本批次无关的未提交改动
- 歧义按「最保守解释」执行并记 Ruling，不提问
- 不新增第三方依赖
- TDD：先写失败测试，再写最小实现

## 停机条件

1. 不可逆操作或发版 / 安装 / 重启
2. 基线已红
3. 无法在不改动基线已有未提交改动的前提下接入
4. spec 推不出可执行验收

## 全局完成定义

1. 任务表每行状态 ⊆ done / failed / skipped / blocked
2. `node --test public/*.test.mjs`、`go test ./...`、`go build ./...` 通过
3. 末尾写状态表、Ruling、待人工事项

## 执行结果

| ID | 状态 |
| --- | --- |
| B1 | done |
| B2 | done |

- 自动验收：`node --test public/*.test.mjs`（233/233）、`go test ./...`、`go build ./...`、`go vet ./...` 全部通过。
- 未提交；保留基线已有未提交改动。

### Ruling

1. B1：为触屏入口增加 `public/index.html` 的「编辑」按钮与 `public/contextmenu.js` 纯函数模块，属于 spec 必要扩权。
2. B2：增加 `public/filelinks.js` 纯函数模块承载候选提取；已知本轮产物沿用已确认路径（含既有工作区外产物），普通正文路径一律经服务端确认。
3. B2：带行号打开 Markdown 自动切源码视图并定位；超过 400KB/15000 行的纯文本按比例滚动定位，不逐行包裹。
4. B2：单回复候选超过服务端 200 上限时按 200 分块请求；未加引号且连续出现的两个路径候选保持纯文本，避免拆错空格路径。

### 待人工事项

- 真机/390×844 触屏验收：页面右键、长按、工作区/文件树「⋯」、输入框「编辑」、链接与编辑器图标互不误触、长路径不遮挡图标。
- 系统剪贴板权限与剪切/复制/粘贴实际行为。
- 本机外部编辑器（Zed / VS Code / Cursor / 系统默认应用）真实启动与行号定位。
- 浏览器视觉与键盘焦点验收（深/浅主题、右栏定位高亮）。
