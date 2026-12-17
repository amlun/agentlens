# Task evidence sharing package

[中文](share-package.md) | English

The sharing package reuses `analyze.ComputeTurnReviews`: one Turn represents one task. Preview and export use the same report snapshot without recalculating task status.

## Files

| File | Purpose |
| --- | --- |
| `report.md` | Task conclusions and an evidence index suitable for a PR |
| `report.json` | Structured task review data |
| `report.html` | An offline report with no scripts or external resources |
| `evidence-manifest.json` | Parser version, log format, coverage, and source references |

The desktop app uses the existing “Audit report” preview entry. Users can export one format or a ZIP containing all four files. The ZIP contains no raw logs or workspace files.

Each export captures the ready preview snapshot and format at the moment of the click. Other formats remain browsable during background saving, while export contents retain the captured format; repeated exports and redaction changes are disabled during saving. Success or failure appears in the current dialog. Canceling a save does not show success; write failures preserve the preview for retry. After closing, feedback from an old export cannot appear in a new preview. Closing a preview does not cancel an already confirmed file save.

Saving first creates a private temporary file in the selected destination's directory. The destination is replaced only after the complete file has been written and closed. Write failures preserve an existing report and remove the temporary file. Successfully saved files have permissions `0600`.

## Minimum contract

Reports and manifests use `schemaVersion: "1"` and record the current parser version. Each task includes its ID, objective, start/end times, message count, review status, reasons, checks, and file, verification, and operation details. Each detail group is capped at 8 items while retaining its total count. The manifest contains at most 64 review source references per task; it is not a complete collection of log evidence.

The manifest records parser version and source format, scanned record count, folded/ignored count, unknown item counts and types, parsing warnings, event IDs, and source line numbers. Source references may include log content digests; these references cannot independently prove code correctness. Unknown items may be counted by content block, so dividing them by record count does not yield a “coverage percentage.”

Project reports contain existing index aggregates only. They do not read every session to generate per-task evidence. Their manifests set `aggregateOnly` to distinguish them from session reports. ZIP export checks metadata and SHA-256 hashes for the three report files, rejecting packages assembled from different previews.

Session summaries and task reviews share failure recovery rules: success in a different working directory cannot clear a failure, and commands that change directories conservatively require the same request. Directory matching includes explicit shell directory parameters and does not mix them with inherited directories. A session summary may record recovery in a later task within the same known directory; an individual task reviews only its own evidence, so the conclusions can differ. Unknown directories are not matched across tasks.

## Redaction

Redaction is enabled by default. It omits entire fields containing prompts, commands, output, paths, sensitive file names, and original diagnostics, rather than using regexes to guess which fragments contain secrets. Session, task, event, and rule IDs become deterministic anonymous references. Statuses, exit codes, counts, times, source lines, and digests remain. All four formats use the same policy. When redaction is disabled, the UI clearly warns that the report contains original text; users must still explicitly copy or export it.

HTML template-escapes all session fields. The four files use the same redacted results. Report generation reads local session logs or the index, not project source code. Export only stages the report in the user-selected directory and saves it to the selected file; no data is uploaded.

## Native acceptance

Explicit opt-in on macOS only, using a native MyGo window, the system save panel, and a synthetic Codex session. The backend uses an isolated in-memory index without session discovery or watching; reports are written to a test temporary directory. Normal tests and release packages neither include nor start the automation entry.

Run from a logged-in desktop and grant the terminal process Accessibility and System Events automation permissions. The script locates save-panel controls by their English names; other languages or panel structures require adaptation. Do not interact with the acceptance window during the run.

~~~sh
AGENTLENS_NATIVE_EXPORT_ACCEPTANCE=1 go test -tags nativeacceptance ./internal/nativeui -run '^TestNative(ReportExportAcceptance|ExportProcessRejectsEarlyExit)$' -count=1 -v -timeout=120s
~~~

The test operates app buttons through MyGo automation and the test process's save panel through Accessibility. Its private socket is cleaned up on exit. For a screenshot, set `AGENTLENS_NATIVE_EXPORT_SCREENSHOT` to an absolute file path inside an existing directory; screenshots contain only synthetic reports.

The following six native acceptance groups passed on 2026-12-07:

- Four individual formats and ZIP: written through the real save panel, compared byte for byte with the preview snapshot, and checked for permissions `0600`. ZIP contents are also checked by `TestReportFormatsAndShareArchiveUsePreviewSnapshot`.
- Cancel: the preview remains, with no success or failure notice.
- Overwrite: the original file remains unchanged before confirmation and after canceling; after confirmation it matches the preview.
- Real write failure and retry: a system write error is induced by limiting maximum file size only in the acceptance process. The test checks visible dialog errors, preservation of the original file, temporary-file cleanup, and preview retention; retry succeeds after restoring the limit. This does not simulate disk exhaustion.
- Close and reopen the preview with the save panel open: normal close/open handlers trigger the sequence. Saving the old snapshot succeeds, and old feedback does not enter the new preview. The system panel prevents clicking the underlying interface directly.
- Quit with the save panel open: a separate subprocess follows MyGo quit and app-close callbacks. The parent window stays open until the child scenario finishes. A completion receipt tied to the process ID is emitted only after the event loop returns and the test succeeds; exit code zero alone is insufficient. A fault-injection regression forces an early zero-code exit and verifies rejection of a process without a completion receipt.

Normal headless regressions cover format browsing, keyboard interaction, narrow windows, and stale-response isolation. Save-helper regressions cover file replacement, permissions, rename failure, and temporary-file cleanup. Crash/power-loss durability and all possible filesystem faults are outside this acceptance scope.
