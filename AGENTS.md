# Repository Guidelines

## Project Structure

`cmd/agentlens/` contains the MyGo desktop entry point. Core Go packages live under `internal/`: adapters parse logs, while `discover`, `session`, `tail`, `analyze`, and `store` handle discovery, loading, updates, analysis, and indexing. UI-facing operations are in `internal/bindings/`; native views are in `internal/nativeui/`. App icons live in `assets/brand/`, the static site in `website/`, documentation in `docs/`, and build helpers in `scripts/`.

## Build, Test, and Development

Use Go 1.27.3 or later. Python 3 is used only for website packaging and utility scripts.

- `go test ./...` runs all Go tests.
- `make dev` starts the MyGo desktop development loop.
- `make build` builds a trimmed production-style executable in `.work/bin/`.
- `make release` creates verified local arm64 and amd64 ZIPs in `build/`, replacing only those packages and cleaning intermediate apps. Those local ZIPs are not GitHub Release assets; tag releases publish DMGs, the MyGo update feed, and `SHA256SUMS`.
- `make package-macos PLATFORM=darwin/universal` creates an app and DMG in `.work/native/`.
- `make run` starts the desktop application; the prototype CLI commands are retired.
- `make website-package` creates the static website ZIP.

Before submitting changes, run `make check` and `make build`; verify packaging changes with `make release` or `make package-macos` on macOS.

## Style and Naming

Run `gofmt` on changed Go files. Keep Go package names lowercase and focused. Keep MyGo rendering in `internal/nativeui/`; delegate parsing, persistence, and event behavior to bindings and core packages.

## Testing

Go tests use the standard `testing` package and live beside their code as `*_test.go`. UI tests should exercise MyGo views and interactions with the headless tester. Add or update tests for behavior changes; no repository-wide coverage threshold is configured. For substantial visual changes, include a screenshot in the pull request.

## Commits and Pull Requests

Recent commits use short imperative subjects without a type prefix (for example, “Shorten review copy…”). Follow that style. Pull requests should explain the user-visible behavior and motivation, link a related issue when applicable, and list the checks run. Include screenshots for substantial UI changes and note any compatibility or data-format impact.

## Privacy

AgentLens reads local session logs, which can contain prompts, commands, and file paths. Do not add real session data to fixtures, screenshots, or pull requests; use sanitized examples.

## Product Roadmap

For work covered by `docs/evolution-roadmap.md`, follow `.agents/skills/roadmap-maintenance/SKILL.md` and update `docs/TODO.md` in the same change when an item is completed or scope changes.
