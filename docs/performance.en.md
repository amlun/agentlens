# Scanning, reading, and indexing performance

[中文](performance.md) | English

## Implemented paths

- `discover.Sessions` uses WalkDir and reads FileInfo only for JSONL candidates, retaining nested-directory and log-symlink support.
- The session list's in-process cache records file identity, the last complete record offset, and a SHA-256 digest of the entire old prefix.
  A cold list first returns a summary from head/tail reads. A single in-process background worker establishes the full-prefix baseline, coalescing pending work by path.
  Until the baseline is ready, unchanged files can reuse summaries; changed files take the conservative head/tail or lifecycle-prefix read path.
  Cache generations and per-entry tickets prevent old work from overwriting newer versions; resets, deletions, and updates cancel old work.
  Before publication, the open file's identity, size, and mtime are checked against the current path. Invalid baselines never enter the fast path.
  On growth, the full old prefix is sequentially verified before lifecycle JSON parsing of new records only. Mid-file rewrites, replacement, truncation, and same-size rewrites fall back to the cold path.
  Head/tail sampling no longer proves append-only changes. Old-prefix verification is still O(historical bytes), but avoids repeated JSON decoding and per-line allocation.
  Historical logs without lifecycle markers at the tail remain supported: the first cold scan may read the full prefix. Performance must not justify an incorrect active status.
- `tail.Reader.ReadEach` invokes callbacks record by record within the size observed when the file opens, rather than ReadAll followed by Split.
  Long lines spanning chunks are not limited by Scanner's default token size. Incomplete lines wait for the next append; blank lines retain original line numbers and byte positions.
- Codex `FeedAt` captures raw-record byte offset, length, and the first 128 bits of its SHA-256 digest.
  Call pairing and cell/wait completion evidence preserve these positions. GetEvent reads by position and verifies the original record.
  Older models and other adapters without positions still read by line number. If a position exists but its digest differs, reading returns a log-changed error instead of falling back to another record.
  A single very long source record is verified as a stream while retaining only a bounded display prefix.
- Existing signals are reused when tool output, status, or Outcome changes but tool input, paths, and time remain unchanged.
  `SignalsReady` distinguishes “computed with no signals” from “not computed,” avoiding repeated rule-layer computation for empty results.
- Signal invalidation finds old events with a binary search by source sequence, then ID for multiple events on the same line. Older models without sequence use an allocation-free ID scan.
  A single result patch no longer creates a map of the entire history.
- Full-library sync with no parsing or deletion tasks returns immediately without a cleanup transaction or sync-time update. Deletion still verifies the scan-baseline revision.
  Source changes, rule changes, and failed retries still create the appropriate tasks. The cache holds at most 32 entries; time windows still expire by minute.
- The watcher maintains semantic revisions for events, Outcome, usage, turns, unknown records, warnings, and source metadata.
  Changes only to records, ignored counts, or parser cursor reuse existing summaries and rule results. Watcher epoch, semantic revision, and rule fingerprint isolate caches.
  Progress writes revalidate the database source and processing baseline, updating sessions versions and session_facts without rewriting file-touch or rule-finding tables.
  Baseline conflicts fall back to a full write; unknown records and rule changes trigger full recomputation.

## Filesystem notifications and platforms

The currently open desktop log uses fsnotify notifications on its parent directory, observing atomic replacement and coalescing short bursts into a 40 ms wake-up.
Default 500 ms polling continues as a fallback for notification initialization failure, overflow, or unreliable network/virtual filesystems.
Parsers do not depend on notification order or completeness. Every actual read still checks identity, size, and read version.

fsnotify uses kqueue on macOS, inotify on Linux, and ReadDirectoryChangesW on Windows.
This work does not directly integrate FSEvents or allocate one watch handle per historical session.
Library-wide directory discovery remains a periodic scan to avoid missing imports, deletions, and directory changes. A directory-level incremental inventory can follow measurements on large libraries.
System notifications attach to desktop live logs; the CLI prototype is retired.

## Added index facts

The rebuildable `session_facts` table stores one bounded metadata JSON object per session, in the same transaction as the session write:

- Source size, mtime, parsed byte offset, and line number.
- Canonical event/turn counts, records/ignored/unknown, unknown_types, and parsing-warning count.
- Observed model set and event time range.
- cache_write, reasoning, and usage_basis.
- Parser, analysis, and pricing versions.

Rule and pricing version changes still trigger recomputation through the processing fingerprint. The table is added with CREATE TABLE IF NOT EXISTS.
Existing indexes are filled per session after ParserVersion changes, without deleting user rules.
Cleanup, rebuild, and session deletion also remove associated facts. Read through Store.SessionFacts.
Facts JSON copies no prompts, commands, code, or tool output and is not a checkpoint capable of restoring the full parser state.

## Local measurements (2026-11-17)

Apple M5 Pro, darwin/arm64; file caches were usually warm. Raw-source and initial-read cases used benchtime=1x;
full-prefix verification and patch checks used benchtime=3x, each repeated twice.
Numbers are backend elapsed time/cumulative allocations, not end-to-end UI latency or peak RSS.

| Case | Before | After |
| --- | --- | --- |
| Cold listing of a 100 MB log with a lifecycle marker at the tail | About 38.5 ms to build the prefix digest synchronously | About 0.23–0.34 ms (digest baseline built in background) |
| List read after appending to a 100 MB log without a tail lifecycle marker | About 337–344 ms for an invalidated-cache rescan | About 37 ms (full old-prefix verification) |
| Invalidation check for one result patch among 100,000 historical tool events | About 8.15 ms / 32.30 MB allocated | About 1.3 µs / 0 allocated |
| Locate raw evidence at the end of a 100 MB file | About 20–22 ms / 111 MB allocated for a scan from the start | About 0.065–0.134 ms / 34 KB allocated, including digest verification |
| Cumulative allocations for initial watch read/parse of a 100 MB file (synthetic ignored records) | About 1,484 MB | About 884 MB, about 40% less |

Initial streaming watch did not show a stable latency improvement: new measurements were about 0.75–0.77 s versus about 0.65–0.69 s previously.
Machine load and added evidence-location checks affect these results. No throughput speedup is claimed; this work primarily addresses multiple whole-file copies and GC pressure.
Full JSON parsing, initial cold-list rescans, and rule computation still have costs.

Reproduce:

~~~sh
GOCACHE=/tmp/agentlens-review-gocache go test ./internal/session ./internal/bindings \
  -run '^$' -bench 'Benchmark(ColdListWithTailLifecycle|LifecycleAppend|RawEvidenceByOffset|StreamingInitialWatch|OutcomePatchInvalidation)$' \
  -benchtime=1x -count=2 -benchmem

AGENTLENS_BENCH_MB=10,100 AGENTLENS_BENCH_FILES=200,2000 \
GOCACHE=/tmp/agentlens-review-gocache go test ./internal/perf \
  -run '^$' -bench 'Benchmark(Open|ListLarge|List)$' -benchtime=1x -benchmem
~~~

## Turn reviews and native timeline (2026-12-04)

Apple M1 Pro, darwin/arm64. All data is synthetic. Backend benchmarks use `benchtime=3x`, disk reads and indexing use `1x`, and UI benchmarks use `100ms`. Allocations below are cumulative, not peak memory; different workloads are not directly comparable.

| Case | Time/op | Allocated/op | Scope |
| --- | --- | --- | --- |
| One Turn, 1,000 verification events | 13.4 ms | 7.45 MB | Full task review computation |
| One Turn, 10,000 verification events | 97.6 ms | 91.9 MB | Full task review computation |
| Session DTO for 1,000 events | 2.56 ms | 2.61 MB | One Turn per 100 events, including reviews and session summary |
| Session DTO for 10,000 events | 24.0 ms | 25.6 MB | Same as above |
| Parse an 8 MB log | 343 ms | 146 MB | Existing synthetic ignored-record workload |
| Index an 8 MB parsed tool log | 458 ms | 413 MB | Summary, rules, and SQLite writes; excludes parsing |
| Stable timeline frames with 120 / 360 events | 3.53 / 11.8 ms | 0.37 / 1.30 MB | MyGo headless, 620×640 |
| Scroll a 360-event timeline | 12.0 ms | 1.31 MB | Headless mouse scrolling |
| Receive new messages while already at the latest window | 0.148 ms | 0.52 MB | Bounded merge; excludes rendering and parsing |
| Receive new messages while reading history | 0.014 ms | 0.014 MB | Update existing records and unread count only; no distant-tail merge |

Review evidence is deduplicated with an order-preserving set. Each detail group retains at most 8 items plus its total count. The timeline retains at most 360 loaded events, handling the historical window separately from the live tail. UI numbers measure synthetic views only; they do not represent GPU rendering, real-log end-to-end latency, or a frame-rate guarantee.

Reproduce:

~~~sh
go test ./internal/analyze ./internal/bindings -run '^$' \
  -bench 'Benchmark(ComputeTurnReviews|SessionViewTurnReviews)$' -benchtime=3x -benchmem
go test ./internal/perf -run '^$' \
  -bench 'Benchmark(Open|IndexTick)$' -benchtime=1x -benchmem
go test ./internal/nativeui -run '^$' \
  -bench 'BenchmarkTimeline' -benchtime=100ms -benchmem
~~~

### Remeasurement after unifying recovery rules (2026-12-04)

Analysis version 6, Apple M1 Pro, darwin/arm64, synthetic data, `benchtime=3x`. Directory context uses a prebuilt Turn index to avoid scanning every task for every event. Task reviews directly reuse session analysis instead of computing recovery twice. Request contents isolate directory parameters; unknown directories do not match across tasks.

| Case | Time/op | Cumulative allocated/op |
| --- | --- | --- |
| One Turn, 1,000 verification events | 18.6 ms | 8.29 MB |
| One Turn, 10,000 verification events | 97.0 ms | 100 MB |
| Recovery summary for 1,000 tasks and 2,000 tool events | 8.82 ms | 6.93 MB |
| Recovery summary for 10,000 tasks and 20,000 tool events | 82.7 ms | 82.1 MB |

The recovery benchmark distributes tasks across 128 known directories, with one failure and one success per task. Commands are synthetic plain text without explicit JSON directory parameters. This measures analysis only, excluding parsing, database, and UI. A single run does not establish a speedup over the initial measurements above.

~~~sh
go test ./internal/analyze -run '^$' \
  -bench 'BenchmarkCompute(DigestRecovery|TurnReviews)$' -benchtime=3x -benchmem
~~~

## Limits and future directions

The list lifecycle cursor and raw-event positions currently belong to the in-process cache/canonical model. The index stores session-level parser progress;
it does not claim to restore unmatched calls, usage, turns, cells, or other parser state directly after a restart.
The append optimization now verifies the full old-prefix digest. Regressions cover lifecycle rewrites in the middle even when inode, header, and old boundary are unchanged.
The earlier head/tail-sampling result of about 0.19–0.28 ms is no longer the current measure. The current roughly 37 ms is the tradeoff for correcting rewrite misclassification.
Cold-list latency excludes the background baseline's total I/O/CPU. The first complete baseline still requires a sequential full-file read; a single worker limits concurrent resource pressure.
Position-based source reads still verify each original record's digest. As with the existing file cache, in-place edits that preserve both size and mtime do not automatically invalidate the cache;
an explicit cache reset or reopen can reread them. During concurrent writes, only observed versions are published; no atomic snapshot across multiple writes is promised.

A persistent event-position table/sparse line anchors and a versioned summary manifest could further reduce cold scans after restarting.
A fully incremental rule engine first needs invalidatable cached tool-input facts, handling patches to old call results and failure recovery;
applying append-only counters to all rules is insufficient. Incremental caching does not alter tool-success contracts. Recovery judgments follow analysis-version changes, and old indexes are recomputed automatically.
