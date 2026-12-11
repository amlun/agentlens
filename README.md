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

用 Go 和 [MyGo](https://github.com/egoist/mygo) 构建的 macOS 会话查看器，支持 Codex、Claude Code 和 Cursor。需要 macOS 13 及以上。默认读取 `~/.codex/sessions`、`~/.claude/projects`（可用 `CLAUDE_CONFIG_DIR` 改位置）和 `~/.cursor/projects`。Cursor 日志仅记录工具请求，执行结果显示为未知，详见[日志格式](docs/log-formats.md)。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="website/assets/monitor-dark.png">
  <img src="website/assets/monitor-light.png" alt="AgentLens 工作台，示例数据">
</picture>

## 下载

安装包见 [Releases](https://github.com/amlun/agentlens/releases)。源码构建见[从源码构建](#从源码构建)。

## 功能

| | |
| --- | --- |
| **会话** | 按项目浏览会话，搜索消息、命令和文件路径。 |
| **日志** | 实时跟随日志，查看历史记录、已记录的工具输入输出和原始日志。 |
| **审查** | 查看 Token、估算费用、验证结果和文件热点，导出审查报告。 |
| **事中提醒** | 通过 macOS 通知提醒破坏性命令、估算成本超预算和待核查的任务结论。点击通知查看会话证据。 |
| **后台运行** | 关闭窗口后继续跟随日志和发送提醒。点击 Dock 图标打开窗口，Cmd+Q 或菜单退出应用。 |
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

本地 `make release` 生成 ad-hoc 签名的 ZIP。正式发布的签名和公证步骤见 [发布指南](.github/RELEASING.md)，官网部署见 [website/README.md](website/README.md)。

## 持续集成与发布

| 工作流 | 作用 |
| --- | --- |
| [CI](.github/workflows/main-macos.yml) | `main` 和 `dev` 有提交、有 Pull Request，或手动运行时，检查格式、跑测试并构建可执行文件。 |
| [Website](.github/workflows/website.yml) | `website/` 有改动时检查静态页面。线上官网由 Vercel 部署。 |
| [Release](.github/workflows/release.yml) | 推送 `v*` 标签时，为 Apple Silicon 和 Intel 签名、公证，并发布 DMG 和更新清单。 |

Apple 凭据和完整发布步骤见 [发布指南](.github/RELEASING.md)。

## License

[MIT](LICENSE)
