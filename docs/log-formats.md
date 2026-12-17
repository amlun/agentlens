# 日志格式与解析边界

中文 | [English](log-formats.en.md)

本文描述 AgentLens 当前解析器的行为，不是各产品的官方日志协议。日志格式可能变化；未确认的记录不推断为成功。合成样本位于 `internal/adapter/testdata/synthetic/`，没有真实会话内容。

## 格式支持

| 格式 | 已解析内容 | 归并与降级 |
| --- | --- | --- |
| Codex | `session_meta`、`turn_context`、usage；`response_item` 的用户/助手/开发者消息、reasoning、函数/自定义工具请求和结果；`event_msg` 的任务生命周期及已支持 `item_completed` 类型；压缩记录。 | 同 `call_id` 请求与结果关联；已知重复投影、world state 和配置记录忽略；未知顶层、消息/完成项子类型记入未识别项；无效 JSON 生成解析告警。命令需要明确执行证据，工具请求的 `completed` 不是执行成功。 |
| Claude Code | 用户/助手内容块（文本、图片/文档占位、推理、工具请求/结果）；system、summary、attachment；usage。 | 用 `tool_use_id` 配对；UUID 与重复内容块去重；管理记录忽略；未知内容块保留占位并计入未识别项，未知顶层记录计数；无效 JSON 生成解析告警。Bash 按结构化结果判断，不从 stdout 猜退出状态。 |
| Cursor | 用户/助手消息；文本、推理、图片/文档占位、工具请求；明确的 `turn_ended` 状态；错误文本。 | 当前 transcript 仅能可靠恢复请求。没有可确认的工具结果协议时保持 unknown；tool/system/developer 上下文记录忽略。未知助手块显示占位，未知顶层记录计数；无效 JSON 生成解析告警。 |

Codex 支持的完成项包括消息、命令、文件变更、图片查看、协作/子代理、压缩及 Extension；未确认执行状态的扩展仍为 unknown。Claude 的标题、队列、文件历史快照等记录属于管理信息，不作为用户任务。

2026-12-07 再次只读核查本机 Cursor transcript：442 份 JSONL（含 379 份子代理日志）、34,004 条记录及 65,774 个工具请求。请求块均只有 `type`、`name`、`input`，明确调用 ID、工具角色结果行及结果内容块均为 0；输入参数中的业务 ID 不作为调用 ID。当前结果关联受此限制；保留 unknown，不把任务结束或助手文本当作工具成功证据。核查只记录聚合结构，没有将真实日志加入样本；这些统计仅描述本次本机样本，不代表官方或所有版本的格式。

错误详情修复后再次运行本机审计：解析出 88,634 个事件，其中系统事件 41 个，较修复前增加 39 条任务结束错误；工具请求仍为 65,774 个且状态全部 unknown，未识别记录及解析告警均为 0。该增量是对已记录错误的补全，不是补造工具结果。

本机审计现在独立检查源记录的角色、封装字段、内容块和 JSON 类型，再与解析后的工具请求数对照。新增调用 ID、结果块、工具角色记录或未观察过的结构会让审计失败，要求重新核查格式，避免“解析器忽略了结果，所以判定日志没有结果”的循环判断。工具输入保持不透明，其内嵌同名字段不作为协议证据。此检查只用于 opt-in 审计，不改变产品解析或任务状态。

使用本机日志只读复核（输出仅含计数）：

```sh
AGENTLENS_CURSOR_LOCAL_AUDIT=/path/to/.cursor/projects \
  go test ./internal/adapter -run '^TestLocalCursorAudit$' -count=1 -v
```

## Cursor 工具结果协议调研（2026-12-07）

结论：本地 transcript 的结果缺失是已知数据来源限制，不是继续猜测 `tool_result` 字段就能恢复的关联。Cursor 支持于 2026-04-13 明确说明，JSONL 保存消息及工具名/参数，有意省略工具输出，并建议通过 `postToolUse` 另行记录。此说明与上述本机结构审计一致；已丢失的历史输出不会由新采集协议补回。

公开文档存在可用于新采集的结果协议，但与 AgentLens 当前读取的 transcript 分属不同封装：

- **Agents Window Hooks**：工具 Hook 的公共字段包含 `conversation_id`、`generation_id`、`cursor_version` 和可空的 `transcript_path`。`preToolUse` / `postToolUse` 使用 `tool_use_id`；后者携带 `tool_input`、`tool_output`、`cwd` 和毫秒单位的 `duration`。文档定义 `tool_output` 为结果 JSON 序列化后的字符串，需要保留原始值后再按已确认的工具结构解析，不能一律当 stdout；Shell 示例的 `exitCode` 也不作为所有工具通用字段。失败由 `postToolUseFailure` 提供 `error_message`、`failure_type`（error/timeout/permission_denied）及 `is_interrupt`。
- **SDK 运行流**：`@cursor/sdk` 的 `tool_call` 事件使用 `agent_id`、`run_id` 和 `call_id` 标识调用，`status` 为 running/completed/error；请求在 `args`，结束结果在 `result`，`truncated` 标记参数或结果截断。文档明确工具内部的参数/结果结构可变化，封装稳定不代表每种工具的结果 schema 稳定。
- **不能混用的边界**：`afterShellExecution` 的文本 `output` 不等于结构化退出码；该事件当前公开 schema 也不能保证逐调用 ID。Hook 到达、SDK completed、会话结束及命令退出状态是不同证据，命令成功仍需可确认的退出码或该工具明确的执行结果。

这些是可行的数据来源候选，不是已经实现的产品能力。若后续接入，优先评估用户明确选择的本地 Hooks 旁路记录，保持 AgentLens 默认只读；SDK 是独立运行来源，不为读取既有桌面历史而发起 Agent 或模型请求。以来源、会话/任务和调用 ID 建立各自证据链；缺少与 transcript 之间的明确 ID 映射时独立展示，不按时间、顺序或参数相似强行合并。需用对应版本的脱敏实测验证成功/失败/拒绝/超时、并行调用、子代理、截断/脱敏和原始行引用后，才实现导入及状态映射。此次只完成调研，未安装 SDK、配置 Hooks 或改变解析器版本 16。

资料与适用范围：

1. [Cursor 支持回复：Accessing the Full Agent Transcript in Cursor（2026-04-13）](https://forum.cursor.com/t/accessing-the-full-agent-transcript-in-cursor/157311/5)。
2. [官方 Hooks 参考](https://cursor.com/docs/hooks)（[当前目标页](https://docs.grok.com/build/agents-window/hooks)）：Common schema、preToolUse、postToolUse、postToolUseFailure、afterShellExecution。
3. [官方 TypeScript SDK 参考](https://cursor.com/docs/sdk/typescript)（[当前目标页](https://docs.grok.com/build/agents-window/sdk/typescript)）：Stream events / SDKToolUseMessage。

检索当日，上述两个 `cursor.com/docs/` 地址重定向至 `docs.grok.com/build/agents-window/` 对应页面，仍保留 `.cursor/`、`cursor_version` 及 `@cursor/sdk` 等接口名。记录的是当日公开规范，不能据此断言本机旧 Cursor 或不同运行界面都支持全部字段；Terminal UI Hooks 的配置和事件命名也不能直接套用 Agents Window。旧 CLI `stream-json` 不作为当前 transcript 协议的实现依据。

## 任务边界

- 明确完成、中断保留原状态和记录时间。后续新任务不能覆盖这些证据。
- Codex 的新 `turn_context` 或 `task_started` 会把仍未结束的前一任务置为 unknown，并保留指向新边界源行的 `task_ended` 事件。优先采用新边界的已知时间；context 无时间时可由紧随的 start 补充，不生成成功完成事件。相同 Turn 的 context 更新不会关闭任务。
- Claude 新用户请求关闭前一 running 任务为 unknown；工具结果和系统上下文不会开启任务。
- Cursor 新用户请求关闭前一未结束任务的已知边界；缺少或不识别终止状态保持 unknown，不能从助手结语或工具文本推断成功。
- Cursor 的 `turn_ended`（含已支持别名）的非空字符串 `error` 作为 `turn_ended/error` 系统事件保留，归属结束前的当前任务并引用同一源行；没有当前任务时不补造任务。错误详情不会覆盖记录的终止状态，也不会成为任一工具的失败或成功结果。空、null 和未确认的对象错误不生成详情。
- EOF 不是终止证据：Codex/Claude 的最后一个 running 任务继续保留 running，Cursor 保留 unknown；后续追加日志仍可更新。

## 身份、来源与时间

Turn 优先使用日志 ID，缺失时按当前源行回退。事件 ID 在同一输入中确定且唯一，插入/改写日志后不保证保持不变。任务外的上下文保留空 Turn ID。事件保存格式、记录类型、源行、字节区间和摘要；配对工具同时保留请求来源和结果来源。时间保留解析得到的时刻与原时区偏移，界面负责本地化展示。

## 计数口径

- `Records`：读取的非空 JSONL 源记录数，包含无效 JSON。
- `Unknown`：无法识别的记录、子类型或内容块的出现次数；同一记录可贡献多个未知项。`UnknownTypes` 是去重后的类型名称。
- `Ignored`：已识别但不生成额外事件的记录/投影/内容块计数；不等于丢失记录数。
- canonical 事件数、工具关联数和消息数均与源记录数不同；解析告警与缺少工具结果的关联告警也应分开理解。

这些计数不能相减得到“已解析记录”，也不能据此计算记录覆盖百分比。当前展示计数和具体未知类型，不宣称完整格式覆盖率。

## 回归范围

三格式各有最小、异常、未知和全部 canonical 类别的合成 fixture。合同测试验证任务归属、完成语义、缺失结果不猜成功、未知/忽略计数、时间偏移、事件 ID、原始行字节及 digest，以及 Codex/Claude 的结果来源引用。另有三格式 12 场景任务边界矩阵和 Codex 重复 context、无 context start、显式终止保留、延迟完成及快照不可变回归。

Cursor 源结构审计使用独立合成矩阵验证：已观察请求、字符串/对象参数、业务字段隔离、明确请求 ID、工具角色结果、用户结果及混合块、新内容块/封装字段/字段类型、生命周期错误、无效 JSON 和非对象记录。还覆盖大于 64 KiB 的记录、无换行末行和读取错误不泄露底层路径。审计能发现新增结果结构，暂不为未确认协议实现结果配对。

任务结束错误回归覆盖明确失败、中断、成功及未知终止状态，保留错误详情、任务归属、时间、源行字节和摘要；确认旧快照不变、实时 delta 与完整重放一致，工具结果继续为 unknown。解析器版本 16 会使旧版本索引重新解析；迁移测试确认日志大小/mtime 未变时补回事件并随后使用缓存，进度写入不能绕过版本升级。
