# Codex CLI 省钱与缓存策略（百炼上游）

本文整理在一台 Intel MacBook Pro 上实测的结论。环境：

```
codex-cli      0.174.0
provider       aliyun-bailian（Responses API）
base_url       https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1
model          deepseek-v4.1-flash-1017
上下文窗口      1,000,000
```

核心结论只有一句：**在这个上游上，省钱的第一杠杆是保住提示缓存前缀，不是压缩上下文。**

---

## 1. 先算账：缓存命中便宜 50 倍

百炼华北2（北京）地域、`deepseek-v4.1-flash-1017` 的单价：

| 计费项 | 忙时 08:00–22:00 | 闲时 22:00–08:00 |
| --- | --- | --- |
| 输入 | 2 元/百万 | 1 元/百万 |
| 输入（缓存命中） | 0.04 元/百万 | 0.02 元/百万 |
| 输出（含思维链） | 8 元/百万 | 4 元/百万 |

两个推论：

1. **缓存命中价是标准输入的 2%，即便宜 50 倍。** 压缩上下文最多省掉未命中部分的一小截，量级完全不同。
2. **输出比输入贵 4 倍，且思维链计入输出。** 真要省钱，先压输出（`model_reasoning_effort`、`model_verbosity`），再去折腾输入。

计费时段以**响应结束时刻**所属时段判定。

---

## 2. 缓存怎么才算命中

百炼的隐式缓存对客户端透明，无需改代码，但条件很硬：

- 请求之间必须有**不少于 1024 token 的相同前缀**；
- 必须是**从第 0 个 token 开始**的相同前缀，中间开始的重复不算；
- 满足最小长度也不保证命中，还要看缓存生成状态与有效期，实际以响应里的缓存命中 token 数为准。

实践含义：**稳定内容放最前面，变化内容放最后面。**

Codex 每次请求的天然顺序是「系统提示 → 工具定义 → 历史 → 本轮输入」，历史是持续追加的，所以多轮会话天然高命中——前提是前面那几段不变。

---

## 3. 缓存杀手清单

以下任意一项发生，前缀即失效，下一轮全量重算（成本 ×50）：

| 动作 | 后果 |
| --- | --- |
| 会话中途 `/model` 切模型 | 缓存全弃 |
| 改 `AGENTS.md`、`developer_instructions`、`compact_prompt` | 系统提示变化 |
| 增删 MCP server 或工具 | 工具定义区变化 |
| 自动压缩（compaction）触发 | 历史被重写，必然 miss 一次 |
| 中途改 `model_reasoning_effort` 等请求级参数 | 部分上游视为 prefix 变化 |

由此得到两条操作纪律：

1. **一个会话干一件事**，任务切换就新开会话，别在一个长会话里来回跳。
2. **别在会话中途改配置**；`AGENTS.md` 在开新会话前定稿。

---

## 4. 已验证可用的配置项

下列键直接从 0.174.0 的二进制里读出来的，可直接写进 `~/.codex/config.toml`：

| 键 | 作用 | 建议值 |
| --- | --- | --- |
| `tool_output_token_limit` | 单次工具输出存入历史的上限 | `10000` |
| `model_auto_compact_token_limit` | 触发自动压缩的阈值 | `200000` |
| `model_context_window` | 模型窗口 | 按模型实际值 |
| `project_doc_max_bytes` | `AGENTS.md` 等注入上限 | `16384` |
| `model_reasoning_effort` | 推理强度 | `medium` |
| `model_verbosity` | 输出详略 | `low` |

`tool_output_token_limit` 是最大的一处浪费：`cat` 大文件、跑测试、`git diff` 一次就能塞进几万 token，而历史**每轮都要重新发一遍**。不设这个上限，等于让一次命令输出被反复计费几十次。

阈值取舍：压得勤 → 每次压缩破坏前缀，一次性 miss；压得懒 → 每轮 token 线性增长。以 2% 的缓存价，20 万是较稳的平衡点，再低收益不明显，再高就接近"永不压缩"。

### 存在但未验证写法的键

以下同样出现在二进制里，语义清楚但配置结构未实测，使用前请用 `codex doctor` 或 `-c key=value` 验证：

```
model_post_turn_compact_threshold_percent     # 回合结束按百分比压缩
model_auto_compact_token_limit_scope          # 压缩范围 session / thread
async_compaction.*                            # 异步压缩阈值
rollout_budget / token_budget                 # limit_tokens、limit_budget，可作花费上限
context_management.*                          # context_window_as_tool_output 等
```

---

## 5. 插件市场现状

0.174.0 已有插件体系：

```bash
codex plugin list          # 列出市场里的插件
codex plugin add <name>
codex plugin marketplace   # 管理自定义市场
```

默认市场 `openai-api-curated` 收录 18 个插件，全部是 `game-studio`、`sentry`、`circleci`、`build-*`、`test-android-apps` 这类**开发能力**插件，**没有任何 token 压缩插件**。

---

## 6. 想要"压缩"，正确的挂载点是 Hook

0.174 支持这些钩子事件：

```
PreModelRequest  PreToolUse  PostToolUse  PreCompact  PostCompact
SessionStart  SessionEnd  UserPromptSubmit  PostToolUse  SubagentStart/Stop  Stop
```

**`PostToolUse` 就是压缩工具输出的官方挂载点。** 第三方工具（`chop`、`context-compress`）本质都在做这件事。自己写一个的好处：

- 只对指定命令生效（`gradle`、`npm test`、`git log`），不会误伤源码读取；
- 压缩逻辑自己掌握，不把 API key 和代码交给第三方；
- 无额外依赖，不引入新的故障面。

配合 `hooks.<event>.matcher` 按命令前缀过滤即可。

---

## 7. 第三方工具盘点

| 工具 | 形式 | 宣称 | 判断 |
| --- | --- | --- | --- |
| `chop` | Go CLI + hook | 压 50–90% CLI 输出 | 思路正确，适合参考自研 |
| `context-compress` | npm + MCP + 插件 | 压 93%（激进模式） | 数字是营销口径；需挂 MCP server，代码与输出交给它处理 |
| `@compaction/cli` | 本地代理层 | 输出 token 少 50–70% | 会接手模型调用并要求注册账号，私有 key 有风险 |
| `context-forge-cli` | 会话摘要/迁移 | 跨工具搬上下文 | 解决"换会话"，不省单次成本 |
| `codex-token-saver` | 仅一份 SKILL.md | 40–60% | 纯文档，非插件；且讲的是 OpenAI 官方缓存（50% 折扣），与百炼（2%）不同 |

需特别提醒：凡是要**代理模型请求**的中间层，都会经手 `ALIYUN_BAILIAN_API_KEY` 与全部代码内容。公司代码环境不建议使用。

---

## 8. 推荐配置

```toml
# ~/.codex/config.toml

# 单次工具输出上限（最大的浪费源）
tool_output_token_limit = 10000

# 压缩阈值：百万窗口不必等自然爆
model_auto_compact_token_limit = 200000

# AGENTS.md 注入上限
project_doc_max_bytes = 16384

# 输出侧省钱（8 元/M，是输入的 4 倍）
model_reasoning_effort = "medium"
model_verbosity = "low"
```

---

## 9. 如何验证

1. 会话内 `/status` 查看当前窗口占用与 token 消耗；
2. usage 里关注 `cached_tokens` / `cache_read_input_tokens` 字段，命中占比才是真实效果；
3. 百炼控制台按日核对账单，重点看「缓存命中输入」这一项是否随会话增长而上升。

若缓存命中长期偏低，先查第 3 节的杀手清单，而不是急着上压缩工具。

---

## 10. 数据来源

- 百炼 `deepseek-v4.1-flash-1017` 单价与缓存折扣：<https://developer.aliyun.com/article/1795293>
- 百炼上下文缓存（隐式缓存、≥1024 token 前缀、例外模型清单）：<https://www.alibabacloud.com/help/zh/model-studio/context-cache>
- DeepSeek 上下文硬盘缓存（前缀必须从 token 0 开始）：<https://api-docs.deepseek.com/zh-cn/news/news0802>
- Codex 配置项：由本机 `codex-cli 0.174.0` 二进制中的配置结构读取，未依赖第三方文档
- `codex-token-saver`：<https://github.com/OpenWorkai/codex-token-saver>

---

## 11. cdx 落地与 0.174 hook 实测修正

`cdx` 已落地第 8 节的配置项和第 9 节的观测：

- 底栏新增「本轮 ¥」，按 `cachedInputTokens` / `inputTokens` / `outputTokens`、模型单价和忙闲时估算；
- 「¥ 省钱」面板读取 `config/read`，对比推荐值后用 `config/batchWrite` 写入，写前备份，且 `reloadUserConfig=false`；
- 会话中途换模型、改推理强度或压缩上下文时给出缓存失效提醒。

第 6 节需要按 0.174 的实测修正：

- 用户 hook 的真实落点是 `~/.codex/hooks.json`，结构为 `{"hooks":{"PostToolUse":[...]}}`，matcher 与 handler 放在数组项里；
- `PostToolUse` 的输出结构只接受 `hookSpecificOutput.additionalContext`（追加内容）和 `updatedMCPToolOutput`（MCP 工具）；
- 用 `updatedMCPToolOutput` 尝试替换 `Bash` 输出会得到 `hook: PostToolUse Failed`，模型仍然看到原始 stdout；
- 因此 **0.174 的 PostToolUse 不能压缩普通命令输出**。cdx 不内置这类 hook，改用 `tool_output_token_limit` 在历史层截断；如果后续版本增加“替换 tool output”字段，再按本文第 6 节接入。

另有一个产品限制：用户 hook 默认 `trustStatus=untrusted`，需要在 Codex TUI 里信任一次；cdx 不通过 `--dangerously-bypass-hook-trust` 绕过。
