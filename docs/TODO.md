# AgentLens TODO

中文 | [English](TODO.en.md)

按 [演进路线图](evolution-roadmap.md) 维护，更新于 2026-12-17。完成或调整范围时同步修改本文件。

状态：`[ ]` 未完成，`[-]` 进行中，`[x]` 已验证完成，`[!]` 来源限制或待决策，`[~]` 已取消。取消不表示原缺陷已修复。

## 当前事项

- [x] 补齐英文界面与导出中的组合文案、附件占位、审查报告和五份文档翻译；保留中文源数据与脱敏语义，中英文合成回归通过；完整测试仅排除两项已记录的紧凑列表布局失败，详见验证记录。

- [x] 修正 Codex Script failed 与 session_id / CommandExecution process_id 退出证据关联；保留 PID 复用歧义、缺失退出码和空输出为 unknown，不改 Claude Code / Cursor 规则。

- [x] 补齐 Codex 调用与结果之间的运行时退出关联，以及空 JSON / 非进程元数据数组旁的退出证据；保留未知非空子结果与未完成会话的保守判定，聚焦回归通过。

- [-] 事中系统提醒实现已加入，核心合成回归、点击定位和窗口生命周期回调测试通过；`make check` 与 `make build` 通过。`go test ./...` 仅剩两处紧凑列表布局失败，干净的 origin/main 上同样失败。macOS 实机验收尚未完成，见第 6 节及本次验证记录。

- [!] Cursor 工具结果关联：当前只读 transcript 缺少输出、退出码及明确调用 ID，工具状态继续 unknown，影响跨消息关联与 Turn 调用结论。Hooks / SDK 为独立来源候选；接入前需明确产品范围，并验证对应版本的会话/任务/调用身份、成功/失败/拒绝/超时、并行/子代理及截断语义。不按时间或参数相似合并，不回填历史输出，不自动配置采集。调研和来源见 [日志格式说明](log-formats.md)。

## 已完成范围

### 0. 边界和数据基础

- [x] 三适配器的 Turn 边界、确定性事件 ID、任务归属、原始行/字节/digest 引用和本地时间展示；12 场景边界矩阵及快照不可变回归通过。行号回退 ID 不保证跨日志编辑稳定。
- [x] 每格式最小、异常、未知及全 canonical 类别的合成 fixture；记录未知/忽略/降级口径，不将内容块计数冒充记录覆盖率。
- [x] Cursor 源结构独立审计、工具结果协议调研及任务结束错误证据保留；详情、聚合审计数据和 opt-in 命令集中于 [日志格式说明](log-formats.md)。解析器版本 16，结果关联限制见当前事项。

### 1. Turn 级分析

- [x] 纯分析模型和任务审查状态：已验证、已失败、等待结果、缺少证据、无法判断；目标、起止时间、消息数、检查项和来源引用齐全。
- [x] 文件触碰、验证命令/参数范围/退出码/输出、失败/重试/恢复及未完成调用；成功与失败先后、验证后修改、无验证写入、缺少结果、解析降级和证据上限均有回归。文件触碰不等于落盘，命令范围不等于代码覆盖率。
- [x] 桌面、索引、护栏和报告共用恢复语义；工作目录与命令范围隔离，子执行仍运行时等待，未知目录不跨任务匹配。分析版本 6，旧索引按处理指纹重算，进度写入不能绕过版本升级。Cursor 调用结果继续受当前来源限制。

### 2. 现有会话 UI

- [x] Bindings 暴露任务列表和审查结果；会话总览展示会话级指标与检查结论，时间线和任务记录展示任务边界、执行状态及导航；逐任务审查明细保留于分析与报告，不新增一级导航。
- [x] 按界面简化决策移除右侧总览重复的“当前任务审查”区块，清理专用展示、折叠和结果定位状态；保留会话级总览、时间线任务导航、消息原始证据与报告分析。240/280/360 宽度下未选择、历史/最新任务选择均不再显示该区块，实时更新与键盘回归通过。
- [x] 消息详情保留调用、配对结果及折叠关联证据原文与行号；窄窗口、Tab/Enter/Space/Escape、焦点、tooltip 和屏幕阅读器语义回归通过。
- [x] 实时更新保留历史阅读位置、选中消息和焦点；重复快照不闪烁，返回最新时合并追加。
- [x] MyGo 侧栏长列表、多项目、长标题、200/272 DIP、放大文字与窗口缩放回归通过；顶部固定、末项可达、选中会话保留。生产侧栏代码未因历史截图而修改。

### 3. 性能和统计

- [x] 加载、增量索引、滚动和实时追加的合成基准；有限历史窗口与 live tail 分离。命令、测量及限制见 [性能说明](performance.md)。
- [x] 统计按项目、时间范围和已提交索引版本复用一分钟，手动刷新及索引变化重新查询；无变化扫描、被拒绝/失败写入不使缓存失效，读取版本不扫描日志或 SQLite。
- [x] 清空/重建索引使旧统计、热点、侧栏派生标记和在途响应失效，保留当前会话/时间线；统计与设置状态隔离，索引/维护失败可重试。10 项生命周期回归及 store 版本边界回归通过，清理测试仅使用合成索引。

### 4. 脱敏分享包

- [x] Markdown、JSON、HTML、manifest schema v1 及四文件 ZIP；会话报告复用 Turn 分析，项目报告明确为聚合，来源和 ZIP 同快照校验通过。[契约与脱敏规则](share-package.md) 集中维护。
- [x] 默认省略敏感正文字段、匿名化来源标识，保留状态/退出码/计数；四格式脱敏、HTML 转义和混合快照拒绝回归通过。
- [x] 预览未就绪或脱敏选项不一致时禁止复制/导出；导出捕获报告与格式，弹窗内反馈成功/失败，取消保持安静，写入失败保留预览。重复导出、脱敏切换和关闭/重开的旧响应均受保护。
- [x] 新增 6 项报告流程回归，覆盖失败重试、取消、格式浏览、旧响应、应用关闭、全局状态隔离，以及 760/980 宽度长错误和 Tab/Escape 操作。
- [x] 合成会话的六组 macOS 原生导出验收通过：四种单文件和 ZIP 与预览逐字节一致，取消、覆盖确认、真实写入失败和重试、保存面板打开时关闭/重开预览及退出均通过。修复覆盖写入失败截断原文件：同目录私有临时文件完整写入并关闭后再替换目标，保留旧报告并清理临时文件；普通回归覆盖权限、替换失败和清理。[验收命令与边界](share-package.md#原生验收)。
- [x] 加固验收自身的退出判定：保留父窗口直到退出子场景完成，仅接受事件循环返回且测试成功后生成的对应进程完成凭据。故障注入先复现提前零码退出误判，通过拒绝回归和完整原生场景复验。

### 5. 原型退役

- [x] CLI 专属入口/渲染/测试已删除，桌面无参数启动和核心包保留，旧参数返回迁移提示；见 [CLI 退役说明](cli-migration.md)。退役变更已通过完整测试及本地 arm64/amd64 ZIP 验证。
- [x] Wails 原型、旧前端调查副本/依赖/构建已清理，历史文档标记退役；当前入口、Go 依赖、构建和 CI 不依赖 Wails。
- [~] 旧 Wails/WebView 截图缺陷复现与验收按产品决策取消，不作为当前发布门槛；当前侧栏只验收 MyGo。历史取消不宣称原截图缺陷已修复。

### 6. 事中提醒与后台运行

- [x] 独立于当前选中会话与派生索引的增量观察；逐条捕获明确结束记录，保留同一轮询中多个 Turn 的结束结论；隐式边界、EOF、未完成行和 Freshness 不作完成证据。运行中的新破坏性证据及单会话估算成本预算提醒使用内置规则，停用规则不重放。
- [x] 启动历史基线、逐 Turn/证据去重、0600 原子本机记录和重启后的通知点击映射；正文使用固定 Agent/结论文案，不含日志原文。Cursor 工具结果保持未知；权限拒绝记录在本机，磁盘失败时本进程也停止授权尝试。
- [-] MyGo v0.10.0 通知、现有设置开关、权限说明和通知到 `openSessionAt` 的定位已接入；启动时独立读取系统授权状态并在尚未决定时请求 alert/sound/badge 权限，不展示占位通知。系统授权后清除本机拒绝标记；待授权及瞬时发送失败的提醒保留并重试，关闭提醒时清除待发送项。360/760 宽度、Tab/Space、点击定位、Linux 假权限后端与重试回归通过。macOS 原生授权及打包应用实机验收仍待完成。无新增一级导航或菜单栏图标。
- [-] 关闭窗口改为隐藏并继续观察；Dock 激活恢复窗口，Cmd+Q/菜单/App.Quit 允许真正关闭，OnQuit 取消通知等待后停止监听与索引。关闭、激活、退出及取消退出的真实回调单元测试通过；macOS 原生事件、授权允许/拒绝、打包应用通知、冷启动点击及退出清理仍需实机验收。
- [x] README 的下载说明指向已发布的 Releases，并链到从源码构建。功能表写明事中提醒和关闭窗口后的后台运行。

## 验证记录

- 先前提交：`19aff8e`（Turn 证据审查与分享包）、`ec90953`（统计缓存与索引维护刷新）、`f0ec11a`（导出流程修复、原生验收和文档对齐）。
- [x] 2026-12-07：六组原生验收、`go test ./... -count=1`、`go test -race ./internal/nativeui -run 'TestReport|TestAuditReport|TestWorkbenchReport|TestWriteReportFile' -count=1`、`make check`（含 40 项 Python 测试）、`make build`、本地文档链接及 `git diff --check` 通过。报告导出实现的独立静态 review 未发现新的实质问题。
- [x] `make release` 生成并校验本地 0.1.0 arm64/amd64 ZIP，验证架构、ad-hoc 签名、包元数据及归档；中间 app 已由脚本清理。未上传、未进行正式签名公证发布，也未替换已安装应用。
- [x] 2026-12-07 总览简化：先用旧实现复现区块残留，再通过更新后的 UI 回归、`go test ./... -count=1`、`make check`（含 40 项 Python 测试）和 `make build`；提交前再次运行上述完整检查均通过。独立静态 review 未发现新的实质问题或残留专用调用；浅色/深色 1440 宽度合成截图确认布局。截图位于 `.work/previews/right-v2/`，本次未重新打包发布。
- 验证仅使用合成数据与独立内存索引；截图仅含合成会话或报告。原生验收方法和限制集中于 [分享包说明](share-package.md#原生验收)。

- 2026-12-09 事中提醒（Linux，仅合成数据）：`make check`、`make build` 通过。`go test ./... -count=1` 中 `internal/attention` 及除 `internal/nativeui` 外的包通过；新增的 `TestNotificationColdClickRoutesToStoredEvidence`、设置开关和窗口生命周期回调测试通过。`internal/nativeui` 仍有 `TestCompactListOutcomeRailAndPassiveRegions` 与 `TestCompactListLongSummaryRecoveryAndConnections` 失败，这两项在干净的 origin/main 上同样失败。macOS 通知权限、点击、冷启动、Dock 和原生退出未做实机验收。
- 2026-12-10 通知授权与待发送重试修复：`internal/attention` 通过；权限/设置/通知定位聚焦测试通过；Linux CGO 关闭构建及 Darwin arm64 CGO 关闭交叉编译通过。完整 `internal/nativeui` 与 `go test ./internal/attention ./internal/nativeui -count=1` 仅复现 `TestCompactListOutcomeRailAndPassiveRegions`、`TestCompactListLongSummaryRecoveryAndConnections` 两项既有布局失败。macOS 授权弹窗与通知投递仍需在打包应用实机验收。

- 2026-12-11 Codex 退出判定：合成回归覆盖 Script failed 优先、邻块零码隔离、session_id / process_id 延迟关联、PID 复用与歧义、截断和纯文本轮询、缺失退出证据、空输出、Unknown process id 及 wait 完成；adapter/model/correlate 测试通过。解析器版本 17 使旧索引重算。容器缺少 make；直接执行等价的 gofmt 检查、go vet ./...、41 项 Python 测试、scripts Go 测试、bash -n 和生产构建均通过。随后用本机真实 Codex 会话核对了判定结果；Claude Code / Cursor 判定规则不变。

- 2026-12-11 Codex 剩余退出关联修复：`go test ./internal/adapter/ ./internal/model/ ./internal/correlate/ -count=1` 通过；`make` 不可用，直接运行等价 gofmt 检查、`go vet ./...`、41 项 Python 测试、scripts Go 测试、`bash -n` 和生产构建均通过，`git diff --check` 通过。仅在本机重解析所列 7 个真实会话的 8 个目标调用，结果均符合预期（1 个 exit 1 失败、7 个 exit 0 成功）；仅输出文件名、行号、状态和退出码，未保存会话内容或加入 fixture。

- 2026-12-17 英文漏译修复：指定 i18n/guardrails/attention/audit/adapter 测试通过；中英文 headless UI、组合文案、脱敏及切换语言后 ZIP 快照回归通过。完整 `go test ./... -count=1` 复现两项已记录布局失败（`TestCompactListOutcomeRailAndPassiveRegions`、`TestCompactListLongSummaryRecoveryAndConnections`）；报告标题断言改为当前语言后，`go test ./... -skip '^(TestCompactListOutcomeRailAndPassiveRegions|TestCompactListLongSummaryRecoveryAndConnections)$' -count=1` 全部通过。容器无 make，直接运行其等价 gofmt 检查、`go vet ./...`、41 项 Python 测试、scripts Go 测试、`bash -n` 和生产构建均通过；本地链接、文档标题/状态、catalog key/新增格式占位和 `git diff --check` 通过。原有中文 catalog 文案不变，`website/` 与 `internal/testdata/` 相对 HEAD 无改动；未执行 macOS 原生 GUI 验收，未提交、推送或合并。
