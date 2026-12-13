# v0.15.10 — 2026-12-14

## Markdown 预览接入 md2x

右栏的 `.md` / `.markdown` / `.mdx` 预览现在优先交给本机 [md2x](https://github.com/yujinping/md2x) 渲染，内置轻量渲染仍然保留：

- **完整 Markdown 能力**：脚注、自动标题 id、Mermaid / D2 静态图、表格、任务列表等，md2x v1.8.11 的 `--embed` 模板去掉品牌与侧栏，只留正文。
- **主题即时切换**：cdx 亮 / 暗切换通过 `postMessage` 下发，不重新渲染、不闪白。
- **高度贴合内容**：iframe 按文档真实高度撑开，右栏只需一条滚动条。
- **文档内链接留在 cdx**：相对 `.md` 链接直接切右栏标签；外链新窗口打开；工作区外链接忽略并提示。

## 回退与安全

- 未安装 md2x、8s 内无响应、产物超过 16MiB、元数据非法：一律静默回退到内置渲染，预览不中断、不弹错。
- iframe 固定 `sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox"`（不含 `allow-same-origin`），响应自带独立 CSP：禁止主动网络请求与嵌套框架；Markdown 原始 HTML 的边界由沙箱收口。
- 本地资源与文档内链接只能解析到当前工作区；`../`、绝对路径、符号链接逃逸一律拦截。

## 性能

- 服务端按「文件 mtime + size + 主题」缓存渲染结果（16 条 / 64MiB），切标签命中缓存约 10ms。
- 含 Mermaid 的文档首次渲染约 3s（headless Chrome 烘焙 SVG），之后由 md2x 图表缓存降到毫秒级；期间右栏已显示内置渲染。

## 兼容性

- 无数据迁移：新增只读接口 `GET /api/md2x/preview`，`/api/file` 与现有设置结构不变。
- 可用 `MD2X_BIN` 指定 md2x 路径；未设置时从 `PATH` 查找。没装 md2x 的机器行为与 0.15.9 一致。

## 验证

- `go test -count=1 ./...`（含 8 组 md2x 接口用例：缺失 / 超时 / 渲染失败 / 超限 / 参数与越界 / 缓存失效）、`go vet ./...`、`gofmt` 通过。
- `node --test public/*.test.mjs`：162 通过（新增 md2x 链接解析与 URL 拼装 5 例）。
- headless Chrome CDP 冒烟 11/11 ×3：iframe 与 ready、sandbox、高度、主题切换、链接切换标签、无 CSP 错误。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 服务器：替换 `/usr/local/bin/cdx` 后 `systemctl restart cdx`。
