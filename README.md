<p align="center"><img src="assets/brand/agentlens-icon.png" alt="AgentLens" width="96"></p>

<h1 align="center">AgentLens</h1>

<p align="center">看清 Agent 做了什么。</p>

<p align="center">
  <a href="https://github.com/amlun/agentlens/releases">下载</a> ·
  <a href="https://github.com/amlun/agentlens/issues">反馈</a> ·
  <a href="LICENSE">MIT</a>
</p>

用 Go 和 [MyGo](https://github.com/egoist/mygo) 写的本机会话查看器，支持 Codex、Claude Code 和 Cursor。支持 macOS 13+，默认读取 `~/.codex/sessions`、`~/.claude/projects`（支持 `CLAUDE_CONFIG_DIR`）和 `~/.cursor/projects`。只读日志，不上传会话内容。Cursor 日志不一定包含工具输出或命令退出码，AgentLens 不会据此推断执行结果。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="website/assets/monitor-dark.png">
  <img src="website/assets/monitor-light.png" alt="AgentLens 工作台，示例数据">
</picture>

## 功能

- 按项目浏览会话，搜索消息、命令和文件路径。
- 实时跟随日志，查看历史记录、已记录的工具输入输出和原始日志。
- 查看 Token、估算费用、验证结果和文件热点，导出审查报告。
- 支持深浅主题、键盘操作和本地时间显示。

## 开发

需要 Go 1.27.3+。`make dev` 和打包还需要 Bun 或 Node.js 22.6+；macOS 打包需要 Python 3 和 Xcode 命令行工具。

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
