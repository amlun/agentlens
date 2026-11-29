# Codex fixtures

这些文件是脱敏／合成的 rollout 结构，用来固定解析、配对和信号行为。里面没有原始业务内容、密钥或本机路径。

`tool_result_compat.jsonl` 根据已读取的 ks-product 日志结构脱敏重建：
会话 `01a19af9-84da-7033-af41-f5db0a9b9dd0` 的 L82–92（exec cell 12 → wait）、
L357–360（apply_patch 返回空对象）、L15178–15181（request_user_input_async 接受）。
命令、文档和补丁内容均替换为无业务含义的占位值；空输出及 ok/result 成功对象另作为兼容形状覆盖。
该 fixture 分别断言脚本工具调用完成与子进程执行证据，避免用旁边命令的退出码替另一个进程证明成功。

`basic.jsonl` 覆盖调用配对、损坏行、重复结果、重复 `call_id`、缺失结果和倒序时间戳。

`runtime.jsonl` 按本机 Codex `0.164.0` 观察到的形状合成，不包含真实日志文本。已观察的映射：

- 会话用量取最后一条 `token_usage_record.thread_token_usage`。它与最后一条 `event_msg/token_count` 的 `total_token_usage` 一致，所以 token count 不再加进总数。没有 thread 快照时，才累加 `usage`。
- `response_item` 是模型流：消息、reasoning 摘要、function/custom tool call 与 output。调用记录上的 `status=completed` 只表示调用已发出，不是执行成功。
- `event_msg/item_completed` 里的 `Reasoning` 和普通 `AgentMessage` 会在同 id 的 `response_item` 之前出现。时间线保留后者，以拿到 phase 和摘要；不读取 `raw_content`。
- 带 `questions` 的 `AgentMessage` 没有对应的 assistant 消息，单独保留。
- `UserMessage` 与已经出现过的用户消息正文重复时不第二次展示。
- `CommandExecution` 没有与 tool call 共享 id。它带 `exit_code`：`completed` 且退出码为 0 标为 succeeded，失败状态或非 0 退出码标为 failed。
- `FileChange.changes` 只取路径和 `add`/`update`/`delete`。diff 与文件内容不进入事件。
- `parsed_cmd` 的 `read`、`search`、`list_files` 记为读取方向。

尚未在这份 0.164.0 样本里确认的字段保持待验证，不按其他项目的格式补齐。
