# 右栏标签栏禁止选中文本

> 状态：**已批准并实现（用户直接指示）** · 2026-12-16 · 只改 `public/style.css` + 测试
> 现象：在右栏预览的 MD 文件标签上点鼠标右键会选中文字；变更、文件标签同样。
> 改动：`.fp-tabs, .fp-tabs * { -webkit-user-select: none; user-select: none; }`，与左栏 `.fp-head` 的做法一致。
> 验收记录：`public/right-panel-layout.test.mjs` 新增断言先红后绿；`node --test public/*.test.mjs` 346 pass；`go vet`、`go test ./...`、`go build` 通过；已安装 `cdx 0.16.6`。
> 人工确认（2026-12-16，Safari）：右键右栏 MD / 变更 / 文件标签不再选中文字。
