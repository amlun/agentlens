# Log formats and parsing boundaries

[中文](log-formats.md) | English

This document describes the behavior of AgentLens's current parser, not the official log protocol of any product. Log formats may change; records that cannot be confirmed are not inferred to be successful. Synthetic samples are in `internal/adapter/testdata/synthetic/` and contain no real session content.

## Format support

| Format | Parsed content | Correlation and fallback |
| --- | --- | --- |
| Codex | `session_meta`, `turn_context`, usage; user/assistant/developer messages, reasoning, function/custom tool requests and results in `response_item`; task lifecycle and supported `item_completed` types in `event_msg`; compaction records. | Requests and results are linked by the same `call_id`; known duplicate projections, world state, and configuration records are ignored; unknown top-level records and unknown message/completion subtypes are counted as unrecognized items; invalid JSON produces a parse warning. Commands need explicit execution evidence; a tool request marked `completed` is not execution success. |
| Claude Code | User/assistant content blocks (text, image/document placeholders, reasoning, tool requests/results); system, summary, attachment; usage. | Paired by `tool_use_id`; UUIDs and duplicate content blocks are deduplicated; administrative records are ignored; unknown content blocks keep a placeholder and count as unrecognized items, and unknown top-level records are counted; invalid JSON produces a parse warning. Bash is judged from the structured result, not by guessing an exit status from stdout. |
| Cursor | User/assistant messages; text, reasoning, image/document placeholders, tool requests; explicit `turn_ended` status; error text. | The current transcript can only reliably recover requests. When there is no confirmable tool-result protocol, the result stays unknown; tool/system/developer context records are ignored. Unknown assistant blocks show a placeholder, and unknown top-level records are counted; invalid JSON produces a parse warning. |

Supported Codex completion items include messages, commands, file changes, image views, collaboration/subagents, compaction, and Extension; extensions whose execution status is not confirmed remain unknown. Claude records such as titles, queues, and file-history snapshots are administrative information and are not treated as user tasks.

On 2026-12-07 the local Cursor transcripts were checked again, read-only: 442 JSONL files (including 379 subagent logs), 34,004 records, and 65,774 tool requests. Every request block had only `type`, `name`, and `input`; explicit call IDs, tool-role result lines, and result content blocks were all 0. Business IDs inside input arguments are not treated as call IDs. Result correlation is currently limited by this; results stay unknown, and neither task end nor assistant text is treated as evidence of tool success. The check recorded only aggregate structure and did not add real logs to the samples; these counts describe only this local sample, not the official format or every version.

After the error-detail fix, the local audit was run again: 88,634 events were parsed, including 41 system events, 39 more task-end errors than before the fix; tool requests were still 65,774 and all had status unknown, and unrecognized records and parse warnings were both 0. That increase completes errors that were already recorded; it does not fabricate tool results.

The local audit now independently checks the role, envelope fields, content blocks, and JSON types of source records, then compares them with the number of parsed tool requests. A new call ID, result block, tool-role record, or previously unobserved structure makes the audit fail and requires the format to be checked again, avoiding the circular judgment that "the parser ignored the results, so the log has no results." Tool input stays opaque, and embedded fields with the same names are not treated as protocol evidence. This check is only used by the opt-in audit and does not change product parsing or task status.

Read-only recheck with local logs (output contains counts only):

```sh
AGENTLENS_CURSOR_LOCAL_AUDIT=/path/to/.cursor/projects \
  go test ./internal/adapter -run '^TestLocalCursorAudit$' -count=1 -v
```

## Cursor tool-result protocol research (2026-12-07)

Conclusion: missing results in local transcripts are a known data-source limitation, not a correlation that can be recovered by continuing to guess `tool_result` fields. On 2026-04-13 Cursor support stated that the JSONL stores messages and tool names/arguments, intentionally omits tool output, and suggested recording it separately through `postToolUse`. This matches the local structure audit above; historical output that was lost is not restored by a new collection protocol.

Public documentation describes result protocols that can be used for new collection, but they use a different envelope from the transcript AgentLens currently reads:

- **Agents Window Hooks**: common fields of tool hooks include `conversation_id`, `generation_id`, `cursor_version`, and a nullable `transcript_path`. `preToolUse` / `postToolUse` use `tool_use_id`; the latter carries `tool_input`, `tool_output`, `cwd`, and `duration` in milliseconds. The docs define `tool_output` as the string of the serialized result JSON; keep the original value and then parse it according to the confirmed tool structure, and do not treat it as stdout in every case. The `exitCode` in the Shell example is also not a field common to all tools. Failures are provided by `postToolUseFailure` with `error_message`, `failure_type` (error/timeout/permission_denied), and `is_interrupt`.
- **SDK run stream**: the `tool_call` event of `@cursor/sdk` identifies calls with `agent_id`, `run_id`, and `call_id`; `status` is running/completed/error; the request is in `args`, the final result is in `result`, and `truncated` marks truncated arguments or results. The docs state that the argument/result structure inside tools can change; a stable envelope does not mean the result schema of every tool is stable.
- **Boundaries that must not be mixed**: the text `output` of `afterShellExecution` is not a structured exit code, and the currently public schema of that event cannot guarantee a per-call ID. Hook delivery, SDK completed, session end, and command exit status are different kinds of evidence; command success still needs a confirmable exit code or an explicit execution result for that tool.

These are candidate data sources, not product capabilities that have been implemented. If they are integrated later, first evaluate a local Hooks side record that the user explicitly chooses, keeping AgentLens read-only by default; the SDK is a separate run source, and Agent or model requests are not made in order to read existing desktop history. Build a separate evidence chain by source, session/task, and call ID; when there is no explicit ID mapping to the transcript, show them separately and do not force a merge by time, order, or argument similarity. Import and status mapping should be implemented only after validating success/failure/denial/timeout, parallel calls, subagents, truncation/redaction, and original-line references with redacted real runs of the corresponding version. This time only the research was completed; no SDK was installed, no Hooks were configured, and parser version 16 was not changed.

Sources and scope:

1. [Cursor support reply: Accessing the Full Agent Transcript in Cursor (2026-04-13)](https://forum.cursor.com/t/accessing-the-full-agent-transcript-in-cursor/157311/5).
2. [Official Hooks reference](https://cursor.com/docs/hooks) ([current target page](https://docs.grok.com/build/agents-window/hooks)): Common schema, preToolUse, postToolUse, postToolUseFailure, afterShellExecution.
3. [Official TypeScript SDK reference](https://cursor.com/docs/sdk/typescript) ([current target page](https://docs.grok.com/build/agents-window/sdk/typescript)): Stream events / SDKToolUseMessage.

On the day of the search, the two `cursor.com/docs/` addresses above redirected to the corresponding `docs.grok.com/build/agents-window/` pages, which still keep interface names such as `.cursor/`, `cursor_version`, and `@cursor/sdk`. This records the public specification of that day and does not establish that older local Cursor versions or different run interfaces support every field; the configuration and event names of Terminal UI Hooks also cannot be applied directly to Agents Window. The old CLI `stream-json` is not used as the basis for the current transcript protocol.

## Turn boundaries

- Explicit completion and interruption keep their original status and recorded time. A later new task cannot overwrite that evidence.
- A new Codex `turn_context` or `task_started` marks the previous task that is still unfinished as unknown, and keeps a `task_ended` event pointing at the source line of the new boundary. The known time of the new boundary is preferred; when the context has no time, the start that follows can supply it, and no successful completion event is generated. A context update for the same turn does not close the task.
- A new Claude user request closes the previous running task as unknown; tool results and system context do not start a task.
- A new Cursor user request closes the known boundary of the previous unfinished task; a missing or unrecognized terminal status stays unknown, and success cannot be inferred from an assistant closing remark or tool text.
- A non-empty string `error` on Cursor's `turn_ended` (including supported aliases) is kept as a `turn_ended/error` system event, attributed to the current task before the end and referencing the same source line; if there is no current task, no task is fabricated. Error details do not overwrite the recorded terminal status and do not become a failure or success result of any tool. Empty, null, and unconfirmed object errors do not generate details.
- EOF is not termination evidence: the last running task of Codex/Claude stays running, and Cursor stays unknown; later appended logs can still update it.

## Identity, source, and time

A turn prefers the log ID and falls back to the current source line when it is missing. Event IDs are deterministic and unique within the same input, but are not guaranteed to stay the same after logs are inserted or rewritten. Context outside a task keeps an empty turn ID. Events store the format, record type, source line, byte range, and digest; paired tools also keep the request source and the result source. Time keeps the parsed instant and the original timezone offset; the UI handles localized display.

## Counting rules

- `Records`: number of non-empty JSONL source records read, including invalid JSON.
- `Unknown`: occurrences of unrecognized records, subtypes, or content blocks; one record can contribute several unknown items. `UnknownTypes` is the deduplicated list of type names.
- `Ignored`: count of records/projections/content blocks that are recognized but do not generate an extra event; it is not the number of lost records.
- The canonical event count, tool correlation count, and message count all differ from the source record count; parse warnings and correlation warnings about missing tool results should also be understood separately.

These counts cannot be subtracted to get "parsed records", and they cannot be used to compute a record coverage percentage. The current display shows counts and specific unknown types and does not claim complete format coverage.

## Regression scope

Each of the three formats has synthetic fixtures for minimal, abnormal, unknown, and all canonical categories. Contract tests verify task attribution, completion semantics, not guessing success for missing results, unknown/ignored counts, time offsets, event IDs, original-line bytes and digest, and result-source references for Codex/Claude. There is also a 12-scenario task-boundary matrix for the three formats, and regressions for Codex duplicate context, start without context, preservation of explicit termination, delayed completion, and snapshot immutability.

The Cursor source-structure audit is verified with an independent synthetic matrix: observed requests, string/object arguments, isolation of business fields, explicit request IDs, tool-role results, user results and mixed blocks, new content blocks/envelope fields/field types, lifecycle errors, invalid JSON, and non-object records. It also covers records larger than 64 KiB, a final line without a newline, and read errors that do not leak the underlying path. The audit can detect new result structures; result pairing is not implemented for unconfirmed protocols for now.

The task-end error regression covers explicit failure, interruption, success, and unknown terminal status, and preserves error details, task attribution, time, source-line bytes, and digest; it confirms that old snapshots are unchanged, that real-time deltas match a full replay, and that tool results remain unknown. Parser version 16 makes indexes from older versions parse again; migration tests confirm that events are restored when log size/mtime are unchanged and that the cache is used afterwards, and that progress writes cannot bypass the version upgrade.
