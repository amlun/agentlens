# CLI 原型退役

中文 | [English](cli-migration.en.md)

AgentLens 只保留 MyGo 桌面应用。原有 `list`、`inspect`、`replay`、`watch` 和 `--help` 入口不再支持；带参数启动会退出并提示使用桌面应用。开发时运行 `make run` 或 `make dev`。

| 原命令 | 桌面端对应操作 |
| --- | --- |
| `list --source …` | 左侧会话列表及 Agent 筛选 |
| `inspect --turn …` / `--call …` | 会话时间线、任务定位、工具详情和原始日志 |
| `watch` | 会话内实时跟随；滚动阅读历史后可返回最新 |
| `replay --format …` | 会话审查报告的预览与导出 |

删除范围为 `internal/cli/`、仅被 CLI 引用的 `internal/render/text/` 和 `internal/render/html/`，以及 Makefile/README 中的原型命令。适配器、session、tail、analyze、store 和 audit 仍由桌面端使用，继续保留。

旧 CLI 的 HTML replay 是完整事件转储；桌面端导出采用任务证据报告，不再提供未脱敏的逐条日志转储。此变更不修改本地源日志、索引目录或应用配置。
