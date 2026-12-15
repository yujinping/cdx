# v0.16.2 — 顶栏背景色与会话区一致

## 修复

- **亮色主题顶栏偏白**：`--topbar-bg` 统一引用 `--bg`，亮色与暗色主题下顶栏背景均与会话区背景一致（含 Safari PWA）。

## 验证

- `node --test public/*.test.mjs` 通过
- `go test ./...`、`go vet ./...`、`go build -o cdx ./cmd/cdx` 通过

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
