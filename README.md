<p align="center"><img src="assets/brand/agentlens-icon.png" alt="AgentLens" width="96"></p>

<h1 align="center">AgentLens</h1>

<p align="center"><strong>See what your agents did.</strong></p>

<p align="center"><a href="README.zh.md">中文</a> | English</p>

<p align="center">
  <a href="https://github.com/amlun/agentlens/releases/latest"><img src="https://img.shields.io/github/v/release/amlun/agentlens?label=Release&color=188438" alt="Release"></a>
  <a href="https://github.com/amlun/agentlens/actions/workflows/main-macos.yml"><img src="https://github.com/amlun/agentlens/actions/workflows/main-macos.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/macOS-Apple%20Silicon%20%7C%20Intel-1f2023?logo=apple" alt="macOS">
  <img src="https://img.shields.io/badge/Go-1.27.3%2B-00ADD8?logo=go&logoColor=white" alt="Go">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-188438.svg" alt="MIT"></a>
</p>

<p align="center">
  <a href="https://awesomemygo.dev/apps/agentlens"><img src="https://awesomemygo.dev/badge.svg" alt="Listed on Awesome MyGo"></a>
</p>

AgentLens is a macOS session viewer built with Go and [MyGo](https://github.com/egoist/mygo) for Codex, Claude Code, and Cursor sessions. Requires macOS 13 or later.

By default it reads `~/.codex/sessions`, `~/.claude/projects`, and `~/.cursor/projects`. The Claude Code directory can be set with `CLAUDE_CONFIG_DIR`. Cursor logs only contain tool requests, so execution results show as unknown; see [log formats](docs/log-formats.en.md).

<p align="center"><img src="website/assets/en/monitor-light.webp" alt="AgentLens light theme, sample data"></p>

<p align="center"><img src="website/assets/en/monitor-dark.webp" alt="AgentLens dark theme, sample data"></p>

## Download

Installers are on [Releases](https://github.com/amlun/agentlens/releases). For building from source, see [Build from source](#build-from-source).

## Features

| | |
| --- | --- |
| **Sessions** | Browse sessions by project; search messages, commands, and file paths. |
| **Logs** | Follow logs live; inspect history, tool I/O, and raw log lines. |
| **Review** | See token usage, estimated cost, verification results, and file hotspots; export a review report. |
| **In-progress alerts** | Get macOS notifications for destructive commands, estimated cost over budget, or turn conclusions that need review. Click a notification to open the matching session evidence. |
| **Background** | Keep following logs and sending alerts after the window is closed. Click the Dock icon to reopen; quit with Cmd+Q or the menu. |
| **UI** | Light and dark themes, keyboard navigation, and times shown in the local timezone. Follows the system language for Chinese and English. |

## Build from source

Requires Go **1.27.3+**. `make dev` and packaging also need Bun, or Node.js 22.6+. macOS packaging needs Python 3 and Xcode Command Line Tools.

```sh
git clone https://github.com/amlun/agentlens.git
cd agentlens
make run          # start the app
make dev          # development mode
make test         # tests
make check        # format, static checks, packaging script tests
make build        # write .work/bin/agentlens
make release      # Apple Silicon and Intel ZIPs under build/
```

Local `make release` produces ad-hoc signed ZIPs. Signing and notarization for formal releases are in the [release guide](.github/RELEASING.en.md). Website deploy notes are in [website/README.md](website/README.md) (Chinese).

## Continuous integration and releases

| Workflow | Role |
| --- | --- |
| [CI](.github/workflows/main-macos.yml) | Tests and checks on pull requests and `main` |
| [Release](.github/workflows/release.yml) | Tagged releases: DMG, update feed, checksums |
| [Website](.github/workflows/website.yml) | Checks the static pages when `website/` changes. The website is deployed by Vercel. |

## Privacy

AgentLens only reads local session logs. Prompts, commands, and paths stay on your Mac. Do not put real session data into fixtures, screenshots, or pull requests.

## License

[MIT](LICENSE)
