# 右栏标签顺序与 Android 文件高亮

> 状态：**已批准并实现（2026-12-17 标签顺序与默认页修订；待人工界面确认）** · 2026-12-16
> 验收记录：`node --test public/*.test.mjs` 399 项通过；`go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过；已安装 `cdx 0.16.11`。等待手动重启 cdx 后确认标签顺序、默认文件页和 Android 文件高亮。

## 目标

右栏的「变更」标签与「文件」「对话」一样作为常驻入口，不再显示关闭按钮，也不接受中键等间接关闭动作；是否显示仍由现有设置控制。

右栏固定标签按「变更、文件」排列，没有已保存偏好时初始选中文件树；文件预览和差异预览固定排在固定标签之后。用 CodeMirror 查看 Android 开发常用文件时，按相应语言或文件类型加亮，并继续使用本地静态资源。

## 1. 标签顺序和「变更」标签

固定标签的顺序为：横屏「对话」（存在时）、变更、文件。文件预览和差异预览都归为预览标签，连续排在固定标签之后，因此仍全部位于变更和文件右边；同一预览重复打开只定位原标签，不移动它。

- 新打开的预览追加在预览组末尾，不因当前激活的是哪个标签而插到别处。预览组按打开顺序稳定排列。
- 「变更」设置关闭时，变更标签和差异预览按现有规则移除；文件预览仍保留。重新开启后，变更标签插在文件标签左边、预览组之前，但不抢走当前页；只有确实存在用户已保存的「变更」页偏好时才恢复它。
- 其他固定标签开关或横屏「对话」出现、消失时，也保持上述分组，不把变更移到文件右边，也不把预览标签插进固定标签之间。
- 有有效的已保存标签偏好时继续恢复该页。没有偏好时，首次打开右栏默认选「文件」，不会因为已启用「变更」或刚打开显示变更设置而自动切到变更。用户之后主动切换标签，仍按现有方式记住选择。
- 「变更」标签不渲染关闭按钮，也不接受中键关闭；数量徽标、激活状态和键盘切换保持不变。文件预览和差异预览仍可单独关闭，关闭后其余预览标签保持原顺序。
- 关闭「显示变更标签」设置仍能隐藏变更入口，这不是标签上的关闭按钮，行为和现有设置一致。

## 2. Android 文件高亮范围

先复用已经存在的准确模式，不重复添加同类资源：

| Android 常见文件 | 处理 |
| --- | --- |
| `AndroidManifest.xml`、`res/layout/*.xml`、`res/values/*.xml` 等 XML | 已有 XML mode，继续高亮标签、属性、字符串和注释；不把资源语义当成 XML 校验 |
| `.java`、`.kt`、`.kts` | 已有 Java / Kotlin 高亮；`build.gradle.kts`、`settings.gradle.kts` 等 Kotlin DSL 继续按 Kotlin 处理 |
| `.gradle` | 新增 Groovy mode，覆盖 Groovy DSL 的关键字、字符串、注释和数字 |
| `.gradle`、`.properties`、`.toml`、`.json`、`.jsonc`、`.yaml`、`.proto`、CMake 和 Markdown | 复用已有模式；覆盖 `gradle.properties`、`libs.versions.toml`、JSON/YAML 配置、Protobuf、NDK 的 `CMakeLists.txt` 和项目文档 |
| `.aidl` | 用现有 Java 兼容模式提供基础加亮；覆盖注释、常见关键字、类型、字符串和数字，不声称完整解析 AIDL 的 `in` / `out` / `inout`、`oneway` 等专有语法 |
| `.pro`（如 `proguard-rules.pro`、`consumer-rules.pro`） | 增加轻量 ProGuard / R8 规则模式：注释、以 `-` 开头的规则名、字符串、数字、类和成员模式及基础标点；不做规则合法性校验 |
| `gradlew` | 作为无扩展名的 shell 脚本高亮；Windows 的 `gradlew.bat` 暂不加入，因为没有随 CodeMirror 分发的准确批处理模式 |

Groovy mode 使用与现有 CodeMirror 相同的 5.65.16 版本并从本站加载。ProGuard / R8 mode 很小且没有对应的上游 CodeMirror 模式，作为本地 mode 放在同一目录；它只做逐行词法着色，不扩展为构建规则验证器。现有模式能准确覆盖的 XML、properties、TOML、JSON、YAML、Protobuf、CMake 和 Markdown 不重复实现。

文件语言由文件名或扩展名不区分大小写地判定。文件预览和差异预览共用右栏的文件类型判定，切换标签或重新打开仍能高亮。超过现有字符数或行数上限时继续回退为带行号的纯文本；模式加载失败也继续显示纯文本，不阻止打开文件。

## 3. 验收标准

1. 先写失败测试再实现。测试确认固定标签按「对话（如有）、变更、文件」排列，预览组始终在固定标签之后，新预览追加到组尾且重复打开不移动；设置开关和横屏「对话」切换后顺序仍成立，关闭某个预览不改变其余预览的顺序。
2. 没有已保存偏好的右栏初始选中「文件」；启用或显示「变更」不会把当前文件树自动换成变更。已保存的其他标签偏好仍能恢复。
3. 「变更」标签没有关闭按钮、带有不可关闭样式，中键关闭被忽略；其数量徽标保留。文件预览和差异预览的关闭能力不受影响。
4. 语言测试确认常见的 Android XML、Java、Kotlin 与 Kotlin DSL、properties、TOML、JSON、YAML、Protobuf、CMake 和 Markdown 仍选用各自模式；`*.gradle` 使用 Groovy，`.aidl` 使用 Java 兼容模式，`.pro` 使用 ProGuard / R8 mode，`gradlew` 使用 shell mode。
5. Groovy 和 ProGuard / R8 mode 的测试检查实际识别出的 token，例如注释、字符串、关键字或规则名，而不只检查文件存在。`AndroidManifest.xml` 和布局 XML 也有明确的语言判定用例。
6. 在右栏分别打开 Gradle 两种 DSL、Android XML、Kotlin/Java 源文件、AIDL 和一个 ProGuard 规则文件，均有对应高亮；所有 mode 只从本站加载，大文件仍走原有纯文本回退。
7. 现有前端测试、`go vet ./...`、`go test ./...` 和构建通过；重新构建并安装后，由用户手动重启 cdx 做实际界面确认。

## 4. 文件级改动

| 文件 | 改动 |
| --- | --- |
| `public/fptabs.js`、`public/fptabs.test.mjs` | 将「变更」列为常驻、不可关闭标签；固定标签顺序改为变更在文件左边；无偏好时默认改用文件，并覆盖规则测试 |
| `public/app.js`、标签顺序相关前端测试 | 所有打开、关闭和设置切换共用同一排序规则；启用变更不抢走初始文件页，预览不再按当前激活标签插入 |
| `public/vendor/codemirror/mode/groovy.js` | 加入与 vendored CodeMirror 同版本的官方 Groovy mode |
| `public/vendor/codemirror/mode/proguard.js` | 加入轻量 ProGuard / R8 规则高亮 mode |
| `public/filecm.js`、新增的语言判定与 mode 测试 | 补齐 Android 文件映射，保留已有模式和所有回退路径 |
| `docs/usage.md` | 更新右栏标签顺序和初始默认页；在源码预览支持的语言说明中列出 Android 常用文件和限制 |
