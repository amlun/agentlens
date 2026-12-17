# AgentLens evolution roadmap

[中文](evolution-roadmap.md) | English

## Product positioning

AgentLens is an evidence review desk for local AI coding tasks. Within a session, it helps users answer what the Agent did, where the evidence is, and whether the result was verified. The primary product is a native MyGo desktop app that reads local logs by default and does not upload sessions.

Task status and the latest validation records are maintained in [TODO](TODO.en.md). The current roadmap's core features and native export acceptance are complete. Cursor tool-result correlation remains limited by the current transcript source; adding a new source requires a separate scope decision.

## Core definitions

- **Turn = task**: each format's request/start record through an explicit end record defines a task. If the next request arrives first, the preceding task becomes unknown; EOF alone does not mean completion. Turns are reviewed separately even when their objectives match, without automatic merging.
- **Evidence**: events, line numbers, file paths, or parsing states that lead back to original log records.
- **Unknown**: show unknown or missing evidence when logs do not record a result. Never infer success from empty output, later prose, or missing records.
- **Conclusion**: express facts, rule judgments, and unknown states separately; do not begin with an unexplained aggregate score.

Review features live in the existing session interface. The right overview shows session metrics and check conclusions; task navigation, execution status, and evidence navigation use the timeline and message details. The right overview no longer repeats a “current task review” block. Per-task analysis, checks, and details remain available through Bindings and audit reports. No new top-level navigation is added.

## Phased plan

### 0. Boundaries and data foundations

Unify Turn boundaries, event IDs, source references, and parsing status across Codex, Claude Code, and Cursor. Define semantics for `task_start`, `task_complete`, interruption, incomplete tasks, and cross-file records. Supply sanitized fixtures, unknown-type samples, and compatibility notes for each format.

**Acceptance**: a Turn has a stable ID across adapters, analysis, bindings, and UI; every uncertain boundary is visibly marked unknown.

#### Current adapter boundaries (2026-12-04)

| Adapter | Turn boundaries | Tool results | Unknown records and source references |
| --- | --- | --- | --- |
| Codex | `turn_context` supplies the Turn ID; `task_started`, `task_complete`, and `turn_aborted` update status. If a new Turn arrives first, an unfinished old Turn becomes unknown and retains `task_ended` evidence referring to the new boundary line. Explicit completion/interruption takes priority. | Requests and results pair by `call_id`. | Unknown types count as unrecognized items; invalid JSON creates a parsing warning belonging to the current task; events have line-based IDs and original source references. |
| Claude Code | User requests open Turns; assistant stop reasons or `turn_duration` end them; recognized user-interruption markers produce aborted. A previous Turn still running when a new request arrives becomes unknown. | Requests and results pair by `tool_use_id`. | Unknown types count toward coverage; unknown content blocks display placeholders; events have line-based IDs and original source references. Implicit unknown boundaries do not yet have dedicated lifecycle events. |
| Cursor | User messages open Turns; explicit `turn_ended` status maps to completed, failed, aborted, or unknown. Missing/unrecognized status is unknown. EOF or an earlier new user request leaves the unfinished Turn unknown, with the new request time as its known end boundary. | Current transcripts lack tool output and explicit call IDs; tool status remains unknown. | Unknown types count toward coverage; events have line-based IDs and original source references. |

Without source-log IDs, adapters fall back to line-based IDs. These locate records in the current log but do not guarantee stability after inserted lines. Unified identity tests cover all canonical event categories and raw byte sources in all three formats. Current Cursor samples have no explicit tool-result protocol, so assistant prose or Turn end status cannot establish call success.

Cursor transcripts intentionally omit tool output, consistent with the local structural audit and public support explanations. Hooks use `tool_use_id` and SDK runtime streams use `call_id`; both are separate sources not yet integrated. Future integration must preserve source and session/task/call identities. Without an explicit mapping, do not pair by time, order, or identical inputs, backfill historical output, or automatically configure collection. Protocol research, sources, and audit data are collected in [Log formats](log-formats.en.md).

The boundary regression matrix covers explicit completion, interruption, missing end at EOF, and next-request-first behavior for all three adapters: 12 scenarios. EOF is not termination evidence. Format support, unknown-item counting, and synthetic fixtures are documented in [Log formats](log-formats.en.md). On 2026-12-07, nonempty string errors in Cursor task-end records were additionally preserved as system evidence for the current task, referencing the same raw line without overriding terminal status or inferring tool results. Parser version increased to 16 so old indexes reparse with the new semantics.

### 1. Turn-level evidence review model

Add a pure-function review model in `internal/analyze/`, reusing tool results, file impacts, failure recovery, and verification analysis. Each Turn provides at least its objective, start/end times, tool calls/results, file reads/writes, verification commands, failures/retries, incomplete calls, missing evidence, and referenced events.

Review message counts include user/assistant message events in the current Turn, excluding tools, reasoning, system, lifecycle, and parsing-warning events. Some formats split a source record into multiple message events, so this count differs from JSONL record counts and the timeline heading's count of all events.

The initial statuses are fixed: verified, failed, awaiting result, missing evidence, and cannot determine. Each includes reasons and evidence IDs, not just colors or numbers.

**Acceptance**: analysis-only tests cover success, failure, recovery after failure, changes after verification, incomplete calls, and calls without results.

The current implementation covers successful verification, changes after verification, failure/recovery, running calls, unknown calls, parsing warnings, conflicts between aborted/unknown status and successful verification, and evidence caps. File touches, verification commands/exit codes/output, retries, and recovery feed the model and reports. A file touch does not prove a write reached disk; a confirmed modification time requires a successful change and a known time. Verification scope describes command arguments without claiming code coverage.

Recovery matches the same command/verification scope and working directory. Success in a different directory cannot clear a previous failure; compound commands that change directories conservatively require the same request. If an outer call ends while child execution continues, keep waiting. Each detail group is capped at 8 items while preserving full counts and key failure evidence. Paired/folded results retain original line references, and message-detail sources expose the original text.

Session summaries, guardrails, indexes, and reports use the same recovery judgment. Sessions may record recovery in a later Turn within the same known absolute directory, while task reviews use only their own Turn's evidence. Shell request `workdir`, `cwd`, and `working_directory` parameters participate in matching; different parameters and explicit versus inherited directories are not mixed. A single absolute directory supplies verification details; relative, empty, or conflicting parameters are not replaced with the session directory or matched across tasks. Without request directory parameters, event, task, then session context retain priority; explicitly empty event context remains unknown.

Current analysis version is 6 and parser version is 16. Old indexes are automatically recomputed through the processing fingerprint without database schema changes.

### 2. Integrate with the existing session interface

Expose Turn reviews through `internal/bindings/` for analysis and reports. The session overview focuses on the complete session's objective, metrics, conclusions, and details without repeatedly showing task-review cards when message selection changes. Task boundaries and execution state appear in the timeline and task records. Reuse event selection, raw-log viewing, and timeline navigation; add no top-level navigation or separate review workspace.

UI/UX requirements: conclusions before details; status expressed with text, icons, and clear semantic colors; unknown kept distinct from failure; evidence links navigate directly to messages; current and neighboring Turns have clear boundaries; narrow windows, keyboard navigation, and large message counts remain usable.

Session navigation keeps its title, source selector, search, and filters fixed at the top, with an independently scrolling list filling the remaining height. Long project names and session titles use single-line ellipsis; expanding history does not compress session rows. At the minimum 200 DIP sidebar width, enlarged text, and resized windows, the last session and project-collapse controls remain reachable and session selection stays intact. Current MyGo interaction regressions use synthetic sessions; the old Wails/Web UI is retired and has no remaining acceptance requirements.

**Acceptance**: the overview does not duplicate the current task review. Session-level file/failure evidence links and task navigation reach the relevant messages; message details show calls, output, and raw source. Live updates do not flicker or move the user's historical reading position.

#### Retired Wails sidebar (2026-12-07)

The user confirmed Wails retirement; only MyGo remains maintained. Reproduction and acceptance work on the old Wails/WebView sidebar is canceled and no longer blocks the roadmap or releases. Cancellation does not mean the original screenshot defect was fixed.

Historical investigation steps and duplicate delivery records were removed from current task documents. The retirement decision and prior changes remain in version history. Current sidebar acceptance uses synthetic `TestSessionSidebar*` regressions. Production entry points, dependencies, builds, and CI do not depend on Wails; the old frontend test environment will not be restored.

### 3. Trust checks and performance

Turn “verified after changes?” into explainable checks: changes after verification, writes without verification, comparable successful verification after failure, unknown tool results, and parsing coverage. Optimize incremental indexing, bounded windows, and list rendering for large logs to avoid scrolling stalls and repeated refreshes.

Current MyGo statistics reuse results for one minute when project, time range, and in-memory index version match. Manual refresh, scope changes, or index updates trigger a new query. The memory version covers individual writes, progress updates, batch writes/deletions, and clearing; it changes only after successful commits. Unchanged scans and failed transactions do not invalidate the cache. Reading the version queries neither SQLite nor logs and changes no database, parser, or analysis versions. Loading/error states are separate from settings. Index failures and maintenance failures after page changes offer reload. Clearing/rebuilding invalidates old statistics, hotspots, and in-flight responses; maintenance results and sidebar-derived markers update together while retaining the current session/timeline. Background sync can rebuild from retained source logs. Lifecycle tests use synthetic data; the app currently has no separate space-analysis page.

**Acceptance**: every check explains its reasons and evidence. Benchmarks cover large-log loading, scrolling, and live append, keeping historical windows distinct from the live tail.

### 4. Redacted sharing package

Reuse the existing audit-report entry for Markdown, JSON, HTML, evidence-manifest previews, and a four-file ZIP. By default, omit entire fields containing prompts, commands, output, paths, sensitive file names, and original diagnostics. Anonymize source identifiers while retaining statuses, counts, times, line numbers, and digests. Original text is retained only with redaction disabled. All four formats reuse the desktop review's Turn analysis. See [Sharing package](share-package.en.md) for contracts and limitations.

Export captures the ready preview and selected format; repeated exports and redaction changes are disabled during background saving. The report dialog shows success/write failure; canceling does not show success. Failure retains the same preview for retry without overwriting page/settings state. Old generation/export responses cannot update current content after closing, reopening, or quitting.

A `0600` temporary file is created in the destination directory, fully written and closed before replacing the selected target. Write failure preserves the old report and removes the temporary file. Six macOS native acceptance groups passed; commands, synthetic-data isolation, and validation scope are in [Sharing package](share-package.en.md#native-acceptance). Power-loss durability is outside that conclusion.

**Acceptance**: exports match desktop statuses; redaction checks prevent unauthorized real session content from entering the package.

### 5. Clean up prototype boundaries

The CLI prototype is retired. Desktop startup without arguments remains unchanged; old commands return migration guidance. CLI dispatch and dedicated text/html rendering packages were removed; adapters, parsing, indexing, analysis, export, and other desktop dependencies remain. See [CLI retirement](cli-migration.en.md) for equivalent desktop operations.

**Acceptance**: desktop builds, tests, and packaging do not depend on the CLI; bindings, native UI, and packaging reference none of the deleted code.

## In-progress alerts and background observation

Reuse existing settings and session evidence navigation without new top-level navigation. While the app process runs, it incrementally observes all discovered logs read-only. Per-Turn alerts cover new destructive commands, estimated session cost reaching budget, and review-needed conclusions at explicit lifecycle ends. Implicit boundaries, EOF, and file Freshness do not prove completion. Verified normal endings are quiet by default, with an opt-in setting. Startup establishes a historical baseline; deduplication and notification evidence mappings persist locally. Bodies contain only the Agent type and fixed conclusions, without sensitive original text. Disabled rules send no corresponding alerts; permission denial stops attempts and is explained in settings.

Closing the window keeps the process, Dock icon, and background observation alive. Dock activation or notification clicks restore the existing session window. Cmd+Q, menu quit, and App.Quit use exit cleanup. Version one has no menu-bar icon, does not intercept Agents, and uploads nothing. Permission, notification cold-start, and Dock behavior in the packaged macOS app still require real-device acceptance.

## Reassess later

Cloud sync, default uploads, Agent execution control, team collaboration, project policies/CI, and cross-Agent trend comparisons are outside this roadmap. Assess them separately only after Turn evidence chains are stable and privacy boundaries are clear.

## Shared acceptance criteria

- Each conclusion links to at least one source reference; absent evidence is explicitly unknown or missing.
- The same semantics use consistent statuses across Codex, Claude Code, and Cursor in UI and reports, while preserving format differences.
- Facts, rule judgments, and parsing-degradation reasons use distinct copy, with traceability to raw records.
- Each phase adds sanitized fixtures, analysis tests, necessary UI tests, and performance validation.
- The same commit that completes a task must update `docs/TODO.md`.
