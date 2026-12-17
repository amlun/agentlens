# CLI prototype retirement

[中文](cli-migration.md) | English

AgentLens now provides only the MyGo desktop app. The old `list`, `inspect`, `replay`, `watch`, and `--help` entry points are unsupported. Starting with arguments exits with a message directing users to the desktop app. For development, run `make run` or `make dev`.

| Former command | Desktop equivalent |
| --- | --- |
| `list --source …` | Session list and Agent filters in the left sidebar |
| `inspect --turn …` / `--call …` | Session timeline, task navigation, tool details, and raw logs |
| `watch` | Follow live updates within a session; return to latest after reading history |
| `replay --format …` | Preview and export a session audit report |

Removed: `internal/cli/`, `internal/render/text/` and `internal/render/html/` (used only by the CLI), and prototype commands in the Makefile/README. Adapters, session, tail, analyze, store, and audit remain in use by the desktop app.

The old CLI's HTML replay dumped all events. Desktop export uses task evidence reports and no longer offers an unredacted, event-by-event log dump. This change does not modify local source logs, index directories, or app configuration.
