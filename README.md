<p align="center"><img src="assets/brand/agentlens-icon.png" alt="AgentLens" width="96"></p>

<h1 align="center">AgentLens</h1>

<p align="center"><strong>看清 Agent 做了什么。</strong></p>

<p align="center">中文 | <a href="README.en.md">English</a></p>

<p align="center">
  <a href="https://github.com/amlun/agentlens/releases/latest"><img src="https://img.shields.io/github/v/release/amlun/agentlens?label=Release&color=188438" alt="Release"></a>
  <a href="https://github.com/amlun/agentlens/actions/workflows/main-macos.yml"><img src="https://github.com/amlun/agentlens/actions/workflows/main-macos.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/macOS-Apple%20%E8%8A%AF%E7%89%87%20%7C%20Intel-1f2023?logo=apple" alt="macOS">
  <img src="https://img.shields.io/badge/Go-1.27.3%2B-00ADD8?logo=go&logoColor=white" alt="Go">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-188438.svg" alt="MIT"></a>
</p>

<p align="center">
  <a href="https://awesomemygo.dev/apps/agentlens"><img src="https://awesomemygo.dev/badge.svg" alt="Listed on Awesome MyGo"></a>
</p>

AgentLens 是用 Go 和 [MyGo](https://github.com/egoist/mygo) 做的 macOS 会话查看器，用来查看 Codex、Claude Code 和 Cursor 的会话。需要 macOS 13 及以上。

默认读取 `~/.codex/sessions`、`~/.claude/projects` 和 `~/.cursor/projects`。Claude Code 的目录可以用 `CLAUDE_CONFIG_DIR` 指定。Cursor 日志只有工具请求，执行结果会显示为未知，格式见[日志格式](docs/log-formats.md)。

<p align="center"><img src="website/assets/monitor-light.png" alt="AgentLens 浅色主题，示例数据"></p>

<p align="center"><img src="website/assets/monitor-dark.png" alt="AgentLens 深色主题，示例数据"></p>

## 下载

安装包在 [Releases](https://github.com/amlun/agentlens/releases)。从源码构建见[从源码构建](#从源码构建)。

## 功能

| | |
| --- | --- |
| **会话** | 按项目浏览会话，搜索消息、命令和文件路径。 |
| **日志** | 实时跟随日志，查看历史记录、工具输入输出和原始日志。 |
| **审查** | 查看 Token 用量、估算费用、验证结果和文件热点，并导出审查报告。 |
| **事中提醒** | 出现破坏性命令、估算费用超出预算，或任务结论需要核查时，发送 macOS 通知。点击通知打开对应的会话证据。 |
| **后台运行** | 关闭窗口后继续跟随日志并发送提醒。点 Dock 图标重新打开窗口，用 Cmd+Q 或菜单退出。 |
| **界面** | 支持浅色和深色主题、键盘操作，时间按本地时区显示。 |

## 从源码构建

需要 Go **1.27.3+**。`make dev` 和打包还需要 Bun，或 Node.js 22.6 及以上。macOS 打包需要 Python 3 和 Xcode 命令行工具。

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

本地执行 `make release` 会生成 ad-hoc 签名的 ZIP。正式发布时的签名和公证见[发布指南](.github/RELEASING.md)，官网部署见 [website/README.md](website/README.md)。

## 持续集成与发布

| 工作流 | 作用 |
| --- | --- |
| [CI](.github/workflows/main-macos.yml) | 打开指向 `main` 或 `dev` 的 Pull Request，或手动运行时，检查格式、运行测试并构建可执行文件。推送到分支时不运行。 |
| [Website](.github/workflows/website.yml) | `website/` 有改动时检查静态页面。官网由 Vercel 部署。 |
| [Release](.github/workflows/release.yml) | 推送 `v*` 标签时，为 Apple Silicon 和 Intel 签名并公证，然后发布 DMG 和更新清单。 |

Apple 凭据和完整发布步骤见[发布指南](.github/RELEASING.md)。

## License

[MIT](LICENSE)
