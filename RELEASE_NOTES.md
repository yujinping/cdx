# v0.16.11

## 新增

- **Android 文件高亮更完整**：右栏打开 Gradle Groovy 脚本、Kotlin DSL、Java/Kotlin、Android XML、properties/TOML、JSON/YAML、Protobuf、CMake 和 Markdown 时使用对应高亮；新增 AIDL 的 Java 兼容高亮、ProGuard / R8 `.pro` 规则高亮和 `gradlew` shell 高亮。
- **输入框右键粘贴支持图片**：在输入框右键「粘贴」时，剪贴板里的截图会按附件加入（支持 PNG、JPEG、GIF、WebP），与 `Cmd/Ctrl+V` 走同一条上传链路、结果一致；文本与图片同时存在时两者都保留，剪贴板里只有图片时不改动输入框文字与光标。
- **提示更准确**：「粘贴」项按浏览器实际剪贴板能力判断是否可用；剪贴板为空、读取权限被拒绝、图片格式不支持时分别给出对应提示，不再笼统地说「没有可粘贴的文字」。

## 改进

- **右栏标签更稳定**：固定标签按「变更、文件」排列，预览和差异标签统一排在固定标签之后；「变更」标签不再显示关闭按钮，中键也不会关闭。
- **右栏默认打开文件树**：没有已保存标签偏好时初始选中「文件」，打开「变更」显示设置不会抢走当前文件页。
- **重复图片不再重复添加**：同一份草稿里已存在的图片（按上传后的内容寻址路径判断）不会再次加入，右键粘贴、键盘粘贴、拖拽三条入口行为一致，命中时只提示一次「相同图片已在附件中」。
- **多图命名**：一次粘贴多张图片时依次命名为 `clipboard-1.png`、`clipboard-2.png`…，只贴一张时仍为 `clipboard.png`。

## 修复

- 补齐 `CMakeLists.txt` 的文件识别，使 Android NDK 的 CMake 构建文件能够高亮。

## 验证

- `node --test public/*.test.mjs`（399 项）、`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过。

## 升级方式

- 本机：替换 `cdx` 二进制后**手动重启**（cdx 不会自动重启自己）。
- 服务器：替换 `/usr/local/bin/cdx` 后重启 `cdx.service`。
