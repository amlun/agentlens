<p align="center"><img src="assets/brand/agentlens-icon.png" alt="AgentLens" width="96"></p>

<h1 align="center">AgentLens</h1>

<p align="center"><strong>看清 Agent 做了什么。</strong></p>

<p align="center">
  <a href="https://github.com/amlun/agentlens/releases/latest"><img src="https://img.shields.io/github/v/release/amlun/agentlens?label=Release&color=188438" alt="Release"></a>
  <a href="https://github.com/amlun/agentlens/actions/workflows/main-macos.yml"><img src="https://github.com/amlun/agentlens/actions/workflows/main-macos.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/macOS-Apple%20%E8%8A%AF%E7%89%87%20%7C%20Intel-1f2023?logo=apple" alt="macOS">
  <img src="https://img.shields.io/badge/Go-1.27.3%2B-00ADD8?logo=go&logoColor=white" alt="Go">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-188438.svg" alt="MIT"></a>
  <a href="https://awesomemygo.dev/apps/agentlens"><img src="https://awesomemygo.dev/badge.svg" alt="Listed on Awesome MyGo"></a>
</p>

AgentLens 是用 Go 和 [MyGo](https://github.com/egoist/mygo) 写的本机会话查看器，支持 Codex、Claude Code 和 Cursor。支持 macOS 13+，默认读取 `~/.codex/sessions`、`~/.claude/projects`（支持 `CLAUDE_CONFIG_DIR`）和 `~/.cursor/projects`。只读日志，不上传会话内容。Cursor 日志不一定包含工具输出或命令退出码，AgentLens 不会据此推断执行结果。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="website/assets/monitor-dark.png">
  <img src="website/assets/monitor-light.png" alt="AgentLens 工作台，示例数据">
</picture>

## 下载

仓库还没有 GitHub Release。正式发布之后，安装包列在 [Releases](https://github.com/amlun/agentlens/releases)。

正式的 Developer ID 签名和 Apple 公证包，由推送 `v*` 标签触发 [Release 工作流](.github/workflows/release.yml)。标签须是严格的数字稳定版本，例如 `v1.2.3`。缺少签名或公证凭据时工作流直接失败，不会改发未签名包。步骤和凭据见 [发布指南](.github/RELEASING.md)。

在此之前可以在 macOS 上从源码构建。`make release` 生成的 ZIP 只做 **ad-hoc 本地签名**，未经 Apple 公证，也不创建 GitHub Release，不能当作已通过 Gatekeeper 的正式包。

## 功能

| | |
| --- | --- |
| **会话** | 按项目浏览会话，搜索消息、命令和文件路径。 |
| **日志** | 实时跟随日志，查看历史记录、已记录的工具输入输出和原始日志。 |
| **审查** | 查看 Token、估算费用、验证结果和文件热点，导出审查报告。 |
| **界面** | 支持深浅主题、键盘操作和本地时间显示。 |

## 从源码构建

需要 Go **1.27.3+**。`make dev` 和打包还需要 Bun 或 Node.js 22.6+；macOS 打包需要 Python 3 和 Xcode 命令行工具。

```sh
git clone https://github.com/amlun/agentlens.git
cd agentlens
make run          # 启动应用
make dev          # 开发模式
make test         # 测试
make check        # 格式与静态检查、打包脚本测试
make build        # 生成 .work/bin/agentlens
make release      # 在 build/ 生成 Apple Silicon 和 Intel ZIP
```

本地包使用 ad-hoc 签名，未经 Apple 公证。正式发布见 [发布指南](.github/RELEASING.md)，官网部署见 [website/README.md](website/README.md)。

## 命令行

```sh
go run ./cmd/agentlens list
go run ./cmd/agentlens list --source claude
go run ./cmd/agentlens list --source cursor
go run ./cmd/agentlens inspect /path/to/rollout.jsonl
go run ./cmd/agentlens watch /path/to/rollout.jsonl
go run ./cmd/agentlens --help
```

分享截图或报告前，请检查是否包含提示词、命令、路径等私人信息。

## 持续集成与发布

| 工作流 | 作用 |
| --- | --- |
| [CI](.github/workflows/main-macos.yml) | `main` / `dev` 的 push、Pull Request 和手动运行时检查格式、运行测试并构建，再打包 ad-hoc 签名的 Apple 芯片和 Intel ZIP 作为 Artifact。不创建标签或 GitHub Release，也不做 Apple 公证。 |
| [Website](.github/workflows/website.yml) | `website/`、官网打包脚本或该工作流有改动时，用 Python 3 检查静态页面。不上传产物，也不部署；线上官网由 Vercel 部署。 |
| [Release](.github/workflows/release.yml) | 推送 `v*` 标签时校验稳定版本号和 Apple 凭据，为两种架构签名、公证，并发布 GitHub Release。凭据不全时直接失败，不会降级成未签名包。 |

Apple 凭据和完整发布步骤见 [发布指南](.github/RELEASING.md)。

## License

[MIT](LICENSE)
