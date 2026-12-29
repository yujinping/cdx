# v0.16.17

## 新增

- **会话区 Tab 接管文件 / 改动预览**：从右栏文件树、消息文件引用、产物条目或 md2x 链接打开的文件预览，以及从「变更」打开的改动预览，改为会话区顶栏一级 Tab（「会话｜产物」之后），可关闭；右栏只保留「变更 / 文件」导航。
- **超长命令输出上限**：浏览器内存中每条命令输出 1 MiB 硬上限，超出保留首 64 KiB + 尾部并插入「已省略 N 个字符」标记；复制会提示已省略，导出仍取服务端全量。
- **`@` 文件补全索引缓存**：服务端按 cwd 缓存文件索引（TTL 10 秒、最多 32 个 cwd），并支持请求取消，快速输入不再叠起多个 `git ls-files`。
- **静态资源 ETag/304 与 gzip**：静态文件改用内容哈希 ETag + `Cache-Control: no-cache`，未变更时刷新只回 304；文本类资源按需 gzip。

## 改进

- **消息节点索引**：`#messages` 内节点按 id 索引，流式绘制 / 滚动 / 裁剪不再反复按属性选择器全树查找。
- **轮次条模型缓存**：`turnGroups()` 结果缓存，滚动时不再逐条对消息全文做正则归一化。
- **Rust / Dockerfile 高亮修复**：补齐 CodeMirror `addon/mode/simple.js`，修复 `.rs` 与 Dockerfile 预览退化为纯文本的问题。

## 验证

- `node --test public/*.test.mjs`（497 项）、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。
- 新增前端 `cmdcap` / `msg-node-index` / `turn-rail-cache` / `file-pop-abort` 静态断言测试，以及 Go `store_files` / `static_cache` 测试。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）；静态资源带内容哈希 ETag，升级后自动拿到新版本，无需清缓存。
- 服务器：替换 `/usr/local/bin/cdx` 后重启 `cdx` 进程。
- 桌面应用：直接下载 `cdx-desktop.dmg` 拖进「应用程序」（ad-hoc 签名未公证，首次打开请右键 → 打开，或 `xattr -dr com.apple.quarantine /Applications/cdx-desktop.app`）。
