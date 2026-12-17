# AgentLens TODO

[中文](TODO.md) | English

Maintain alongside the [evolution roadmap](evolution-roadmap.en.md), updated 2026-12-17. Update this file in the same change when work completes or scope changes.

Status: `[ ]` incomplete, `[-]` in progress, `[x]` verified complete, `[!]` source limitation or decision pending, `[~]` canceled. Cancellation does not mean the underlying defect was fixed.

## Current items

- [x] Complete English UI/export composition, attachment placeholders, audit reports, and five document translations while preserving Chinese source data and redaction semantics. Bilingual synthetic regressions pass; the full suite passes excluding only the two documented compact-list layout failures. See the validation record.

- [x] Fix Codex Script failed exit-evidence correlation with session_id / CommandExecution process_id. Keep PID reuse ambiguity, missing exit codes, and empty output unknown; do not change Claude Code / Cursor rules.

- [x] Add runtime exit correlation between Codex calls and results, and exit evidence beside empty JSON/non-process metadata arrays. Retain conservative judgments for unknown nonempty child results and unfinished sessions; focused regressions pass.

- [-] In-progress system alerts are implemented; core synthetic regressions, click navigation, and window-lifecycle callback tests pass. `make check` and `make build` pass. `go test ./...` has only two compact-list layout failures, also present on clean origin/main. Real-device macOS acceptance remains pending; see section 6 and the validation record.

- [!] Cursor tool-result correlation: current read-only transcripts lack output, exit codes, and explicit call IDs, so tool status remains unknown, affecting cross-message pairing and Turn call conclusions. Hooks/SDK are candidate independent sources. Before integration, define product scope and validate the relevant versions' session/task/call identities and success/failure/denial/timeout, parallel/subagent, and truncation semantics. Do not merge by time or similar arguments, backfill historical output, or automatically configure collection. Research and sources: [Log formats](log-formats.en.md).

## Completed scope

### 0. Boundaries and data foundations

- [x] Turn boundaries, deterministic event IDs, task attribution, raw line/byte/digest references, and local time display across all three adapters; 12-case boundary matrix and immutable-snapshot regressions pass. Line-number fallback IDs are not guaranteed stable across log edits.
- [x] Synthetic fixtures for minimal, malformed, unknown, and all canonical categories in each format; unknown/ignored/degradation counting is documented, and content-block counts are not presented as record coverage.
- [x] Independent audit of Cursor source structure, tool-result protocol research, and preservation of task-end error evidence; details, aggregate audit data, and opt-in commands are in [Log formats](log-formats.en.md). Parser version 16; see current items for result-correlation limits.

### 1. Turn-level analysis

- [x] Pure analysis model and task-review statuses: verified, failed, awaiting result, missing evidence, and cannot determine; includes objectives, start/end times, message counts, checks, and source references.
- [x] File touches, verification commands/argument scope/exit codes/output, failure/retry/recovery, and incomplete calls; regressions cover success/failure ordering, changes after verification, writes without verification, missing results, parsing degradation, and evidence caps. File touches do not prove disk writes, and command scope is not code coverage.
- [x] Desktop, index, guardrails, and reports share recovery semantics; working directories and command scopes are isolated, running child processes remain pending, and unknown directories do not match across tasks. Analysis version 6; old indexes recompute by processing fingerprint, and progress writes cannot bypass version upgrades. Cursor call results remain limited by the current source.

### 2. Existing session UI

- [x] Bindings expose task lists and review results. The session overview shows session metrics and check conclusions; timeline/task records show task boundaries, execution status, and navigation. Per-task review details remain in analysis and reports; no top-level navigation was added.
- [x] Following the UI simplification decision, remove the duplicate “current task review” block from the right overview and its dedicated display, collapse, and result-navigation state. Keep the session overview, timeline task navigation, raw message evidence, and report analysis. At 240/280/360 widths, the block is absent with no selection or historical/latest task selected; live-update and keyboard regressions pass.
- [x] Message details retain calls, paired results, and expandable linked source text and line numbers. Narrow-window, Tab/Enter/Space/Escape, focus, tooltip, and screen-reader semantics regressions pass.
- [x] Live updates preserve historical reading position, selected message, and focus; duplicate snapshots do not flicker, and new content merges when returning to latest.
- [x] MyGo sidebar regressions pass for long lists, multiple projects, long titles, 200/272 DIP, enlarged text, and resizing; top controls stay fixed, the last item is reachable, and session selection remains. Historical screenshots did not drive production sidebar changes.

### 3. Performance and statistics

- [x] Synthetic benchmarks cover loading, incremental indexing, scrolling, and live append; bounded history and live tail remain separate. Commands, measurements, and limits: [Performance](performance.en.md).
- [x] Statistics are reused for one minute by project, time range, and committed index version. Manual refresh and index changes trigger a query; unchanged scans and rejected/failed writes do not invalidate the cache. Reading the version scans neither logs nor SQLite.
- [x] Clearing/rebuilding the index invalidates old statistics, hotspots, sidebar-derived markers, and in-flight responses while retaining the current session/timeline. Statistics are isolated from settings; index/maintenance failures can be retried. Ten lifecycle regressions and store version-boundary regressions pass; cleanup tests use only synthetic indexes.

### 4. Redacted sharing package

- [x] Markdown, JSON, HTML, manifest schema v1, and four-file ZIP. Session reports reuse Turn analysis; project reports are explicitly aggregates. Source and same-snapshot ZIP checks pass. See [contract and redaction rules](share-package.en.md).
- [x] By default, omit sensitive body fields and anonymize source identifiers while retaining status/exit codes/counts. Regressions pass for redaction in all four formats, HTML escaping, and rejection of mixed snapshots.
- [x] Copy/export are blocked until preview is ready and redaction choices match. Export captures the report and format; success/failure appears in the dialog, cancel is quiet, and write failures retain the preview. Repeated exports, redaction changes, and stale responses after close/reopen are guarded.
- [x] Six report-flow regressions cover retry after failure, cancel, format browsing, stale responses, app quit, global-state isolation, long errors at 760/980 widths, and Tab/Escape.
- [x] Six macOS native export acceptance groups passed with synthetic sessions: four single-file formats and ZIP match previews byte for byte; cancel, overwrite confirmation, real write failure/retry, preview close/reopen with the save panel open, and quit all pass. Fixed overwrite failures truncating an existing file: fully write and close a private temporary file in the same directory before replacement, preserving the old report and cleaning temporary files. Normal regressions cover permissions, replacement failure, and cleanup. [Acceptance commands and limits](share-package.en.md#native-acceptance).
- [x] Strengthen acceptance exit judgment: keep the parent window alive until the child scenario completes, and accept only a process-matched completion receipt issued after the event loop returns and the test succeeds. Fault injection first reproduced false acceptance of an early zero-code exit; rejection regression and the full native scenario then passed.

### 5. Prototype retirement

- [x] CLI-only entry points/rendering/tests were removed; desktop launch without arguments and core packages remain, and old arguments show migration guidance. See [CLI retirement](cli-migration.en.md). Retirement passed full tests and local arm64/amd64 ZIP validation.
- [x] The Wails prototype, old frontend investigation copies/dependencies/builds were removed and historical documents marked retired; current entry points, Go dependencies, builds, and CI do not depend on Wails.
- [~] Reproduction/acceptance of the old Wails/WebView screenshot defect was canceled by product decision and is not a current release gate. Only the MyGo sidebar is accepted. This historical cancellation does not claim the original screenshot defect was fixed.

### 6. In-progress alerts and background operation

- [x] Incrementally observe independently of the selected session and derived index. Capture explicit end records individually, retaining multiple Turn conclusions found in one poll. Implicit boundaries, EOF, incomplete lines, and file Freshness are not completion evidence. Built-in rules alert on new destructive evidence while running and estimated session cost reaching budget; disabled rules are not replayed.
- [x] Startup historical baseline, per-Turn/evidence deduplication, atomic local records with mode 0600, and notification-click mapping after restart. Bodies use fixed Agent/conclusion copy without raw log text. Cursor tool results remain unknown; permission denial is stored locally, and disk failure also stops authorization attempts in the process.
- [-] MyGo v0.10.0 notifications, existing settings switches, permission explanations, and navigation from notifications to `openSessionAt` are integrated. Startup independently reads system authorization and requests alert/sound/badge permission if undecided, without showing a placeholder notification. System authorization clears local denial; pending-authorization and transient send failures are retained for retry, and disabling alerts clears pending sends. Regressions pass at 360/760 widths, for Tab/Space, click navigation, Linux fake-permission backend, and retry. Native macOS authorization and packaged-app device acceptance remain pending. No new top-level navigation or menu-bar icon.
- [-] Closing the window hides it while observation continues. Dock activation restores it; Cmd+Q/menu/App.Quit really exit, and OnQuit cancels notification waits before stopping watchers/indexing. Unit tests for actual close, activation, quit, and canceled quit callbacks pass. Native macOS events, permission allow/deny, packaged-app notifications, cold-start clicks, and quit cleanup still require device acceptance.
- [x] README download guidance points to published Releases and links to source builds. The feature table describes in-progress alerts and background operation after closing the window.

## Validation record

- Earlier commits: `19aff8e` (Turn evidence review and sharing package), `ec90953` (statistics cache and index-maintenance refresh), `f0ec11a` (export-flow fixes, native acceptance, and documentation alignment).
- [x] 2026-12-07: Six native acceptance groups, `go test ./... -count=1`, `go test -race ./internal/nativeui -run 'TestReport|TestAuditReport|TestWorkbenchReport|TestWriteReportFile' -count=1`, `make check` (including 40 Python tests), `make build`, local documentation links, and `git diff --check` passed. Independent static review found no new material issue in report export.
- [x] `make release` built and verified local 0.1.0 arm64/amd64 ZIPs, including architecture, ad-hoc signature, package metadata, and archives; the script removed intermediate apps. Nothing was uploaded or formally signed/notarized for release, and no installed app was replaced.
- [x] 2026-12-07 overview simplification: reproduced the lingering block with the old implementation, then passed updated UI regressions, `go test ./... -count=1`, `make check` (including 40 Python tests), and `make build`. All checks passed again before submission. Independent static review found no new material issue or leftover dedicated calls; synthetic light/dark screenshots at 1440 width confirmed layout. Screenshots are in `.work/previews/right-v2/`; no package was rebuilt for release.
- Validation uses only synthetic data and isolated in-memory indexes; screenshots contain only synthetic sessions/reports. Native acceptance methods and limits are in [Sharing package](share-package.en.md#native-acceptance).

- 2026-12-09 in-progress alerts (Linux, synthetic data only): `make check` and `make build` passed. In `go test ./... -count=1`, `internal/attention` and all packages except `internal/nativeui` passed; new `TestNotificationColdClickRoutesToStoredEvidence`, settings-switch, and window-lifecycle callback tests passed. `internal/nativeui` still fails `TestCompactListOutcomeRailAndPassiveRegions` and `TestCompactListLongSummaryRecoveryAndConnections`, also failing on clean origin/main. No real-device acceptance of macOS notification permissions, clicks, cold start, Dock, or native quit.
- 2026-12-10 notification authorization and pending-send retry fix: `internal/attention`, focused permission/settings/notification-navigation tests, Linux CGO-disabled build, and Darwin arm64 CGO-disabled cross-build passed. Full `internal/nativeui` and `go test ./internal/attention ./internal/nativeui -count=1` reproduced only the two existing layout failures, `TestCompactListOutcomeRailAndPassiveRegions` and `TestCompactListLongSummaryRecoveryAndConnections`. Authorization dialogs and notification delivery still require device acceptance in a packaged macOS app.

- 2026-12-11 Codex exit judgment: synthetic regressions cover Script failed priority, adjacent-block zero-code isolation, delayed session_id / process_id correlation, PID reuse/ambiguity, truncation, plain-text polling, missing exit evidence, empty output, Unknown process id, and wait completion; adapter/model/correlate tests passed. Parser version 17 forces old indexes to recompute. The container lacks make; equivalent gofmt checks, go vet ./..., 41 Python tests, scripts Go tests, bash -n, and production build all passed. Results were subsequently checked against real local Codex sessions; Claude Code / Cursor rules were unchanged.

- 2026-12-11 remaining Codex exit correlation fix: `go test ./internal/adapter/ ./internal/model/ ./internal/correlate/ -count=1` passed. With `make` unavailable, equivalent gofmt checks, `go vet ./...`, 41 Python tests, scripts Go tests, `bash -n`, and production build passed, as did `git diff --check`. Only the eight target calls from the seven listed real local sessions were reparsed, all matching expectations (one exit-1 failure, seven exit-0 successes). Output contained only file names, line numbers, statuses, and exit codes; session content was neither saved nor added to fixtures.

- 2026-12-17 English missed-copy fix: requested i18n/guardrails/attention/audit/adapter tests passed, along with bilingual headless UI, composed-copy, redaction, and ZIP snapshot checks after language changes. Full `go test ./... -count=1` reproduced the two documented layout failures (`TestCompactListOutcomeRailAndPassiveRegions`, `TestCompactListLongSummaryRecoveryAndConnections`). After updating the report-title assertion to use the current language, `go test ./... -skip '^(TestCompactListOutcomeRailAndPassiveRegions|TestCompactListLongSummaryRecoveryAndConnections)$' -count=1` passed for every package. With make unavailable, its equivalent gofmt checks, `go vet ./...`, 41 Python tests, scripts Go tests, `bash -n`, and production build all passed. Local links, document headings/statuses, catalog keys/new format placeholders, and `git diff --check` passed. Existing Chinese catalog copy is unchanged; `website/` and `internal/testdata/` have no changes against HEAD. Native macOS GUI acceptance was not run. No commit, push, or merge.
