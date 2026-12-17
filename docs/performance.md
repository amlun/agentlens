# 扫描、读取和索引性能

中文 | [English](performance.en.md)

## 已实现的路径

- `discover.Sessions` 使用 WalkDir，只有 JSONL 候选才读取 FileInfo；保留嵌套目录和日志符号链接支持。
- 会话列表的进程内缓存记录文件身份、最后完整记录偏移和完整旧前缀的 SHA-256 摘要。
  冷列表先返回头尾读取的摘要，完整前缀基线由进程内单个后台 worker 建立，待处理任务按路径合并。
  基线尚未就绪时，未变化文件可直接复用摘要，变化文件走保守的头尾／生命周期前缀读取。
  缓存代次与每条记录的 ticket 防止旧任务覆盖新版本；重置、删除或更新会取消旧工作。
  发布前检查打开文件与当前路径的身份、大小和 mtime；校验失败的基线不会进入快速路径。
  文件增长时先顺序校验完整旧前缀，再只对新增记录做生命周期 JSON 解析；中间重写、替换、截断和同大小改写回退到冷路径。
  不再用头尾抽样证明追加。旧前缀校验仍是 O(历史字节数)，但避免重复 JSON 解码和逐行分配。
  仍支持缺少生命周期尾标记的历史日志：首次冷扫描允许回读完整前缀，不能以性能为由误报活动状态。
- `tail.Reader.ReadEach` 在文件打开时的大小范围内逐条回调，不把整段新增文件 ReadAll 后再 Split。
  跨块长行不受 Scanner 默认 token 上限限制，半行留到下一次追加；空行也保留原始行号和字节位置。
- Codex `FeedAt` 捕获原始记录的字节 offset、length 和 SHA-256 前 128 位摘要。
  调用配对和 cell/wait 完成证据保留这些位置；GetEvent 按位置读取并校验确实是原记录。
  无位置的旧模型／其他 adapter 仍按行号读取；位置存在但摘要不匹配时返回日志变化错误，不能回退展示另一条记录。
  单条超长原文流式校验，只保留受限的展示前缀。
- 工具输出、状态或 Outcome 更新但工具输入、路径和时间未变时，复用已有信号。
  `SignalsReady` 区分“已计算且没有信号”与“尚未计算”，避免规则层因空结果再算一遍。
- 信号失效检查按 source sequence 二分定位旧事件，同一行多事件再按 ID 查找；无 sequence 的旧模型走无分配的 ID 扫描。
  不再为一条结果补丁建立全历史 map。
- 无解析、无删除任务的全库同步直接结束，不开启清理事务或更新同步时间。删除仍校验扫描基线 revision；
  来源变化、规则变化和失败重试仍创建相应任务。缓存最多 32 份，时间窗口仍按分钟失效。
- watcher 为事件、Outcome、usage、turn、未知记录、警告和来源元数据维护语义修订。
  只有 records、ignored、解析游标变化时，复用已有摘要及规则结果；以 watcher epoch、语义修订和规则指纹隔离缓存。
  进度写入再验证数据库来源和处理基线，更新 sessions 版本及 session_facts，不重写文件触碰和规则命中表。
  基线冲突回退完整写入，未知记录和规则变化触发完整重算。

## 文件系统通知与跨平台

桌面当前打开的日志使用 fsnotify 父目录通知，监听原子替换并将短时事件合并为 40 ms 唤醒。
默认 500 ms 轮询继续运行，用于通知初始化失败、溢出、网络／虚拟文件系统不可靠等情况。
解析器不依赖通知的事件顺序或完整性；每次实际读取仍检查身份、大小和读取版本。

fsnotify 在 macOS 使用 kqueue，在 Linux 使用 inotify，在 Windows 使用 ReadDirectoryChangesW。
本批不直接集成 FSEvents，也不为每个历史会话创建一个监听句柄。
全库目录发现保持周期性扫描，以免遗漏导入、删除和目录变化；目录级增量清单可在大库实测后演进。
系统通知接入点是桌面实时日志；CLI 原型已退役。

## 索引新增事实

新增可重建的 `session_facts` 表，一行一个会话的受限元数据 JSON，与会话写入处于同一事务：

- 来源大小、mtime、已解析字节偏移与行号。
- 规范事件／turn 数、records／ignored／unknown、unknown_types、解析警告数。
- 观察到的模型集合和事件时间范围。
- cache_write、reasoning、usage_basis。
- parser／analysis／pricing 版本。

规则和费用版本变化仍按处理指纹触发重算。新表通过 CREATE TABLE IF NOT EXISTS 添加，
已存在的索引在 ParserVersion 更新后逐会话补齐，不删除用户规则。
清理、重建、会话删除同步清理附属事实，读取接口为 Store.SessionFacts。
事实 JSON 不复制提示词、命令、代码或工具输出，也不是恢复整个 parser 状态的 checkpoint。

## 本地测量（2026-11-17）

Apple M5 Pro，darwin/arm64，文件缓存通常已热。原文和初始读取每项 benchtime=1x；
完整前缀校验和补丁检查每项 benchtime=3x，均重复两次。
数字为后端耗时／累计分配，不是端到端 UI 耗时，也不是峰值 RSS。

| 项目 | 优化前 | 优化后 |
| --- | --- | --- |
| 100 MB 尾部已有生命周期标记的冷列表 | 同步建立前缀摘要约 38.5 ms | 约 0.23–0.34 ms（摘要基线后台构建） |
| 100 MB 无尾部生命周期标记的日志，追加后列表读取 | 缓存失效回扫约 337–344 ms | 约 37 ms（完整旧前缀校验） |
| 10 万历史工具事件的一条结果补丁失效检查 | 约 8.15 ms / 32.30 MB 分配 | 约 1.3 µs / 0 分配 |
| 100 MB 文件末尾原文定位 | 从头按行扫描约 20–22 ms / 111 MB 分配 | 含摘要校验的定位读取约 0.065–0.134 ms / 34 KB 分配 |
| 100 MB 首次 watch 读取与解析（合成 ignored 记录）累计分配 | 约 1,484 MB | 约 884 MB，降低约 40% |

首轮流式 watch 的耗时没有测得稳定提升：新测约 0.75–0.77 s，先前约 0.65–0.69 s，
受机器负载和新增证据定位校验影响，不宣传吞吐提速；本批主要解决整文件多副本和 GC 压力。
完整 JSON 解析、冷列表首次回扫与规则计算仍有成本。

复现：

```sh
GOCACHE=/tmp/agentlens-review-gocache go test ./internal/session ./internal/bindings \
  -run '^$' -bench 'Benchmark(ColdListWithTailLifecycle|LifecycleAppend|RawEvidenceByOffset|StreamingInitialWatch|OutcomePatchInvalidation)$' \
  -benchtime=1x -count=2 -benchmem

AGENTLENS_BENCH_MB=10,100 AGENTLENS_BENCH_FILES=200,2000 \
GOCACHE=/tmp/agentlens-review-gocache go test ./internal/perf \
  -run '^$' -bench 'Benchmark(Open|ListLarge|List)$' -benchtime=1x -benchmem
```

## Turn 审查与原生时间线（2026-12-04）

Apple M1 Pro，darwin/arm64。全部使用合成数据；后台基准为 `benchtime=3x`，读盘和索引为 `1x`，UI 为 `100ms`。表中分配为累计分配，不是峰值内存；不同负载不直接横向比较。

| 项目 | 耗时/次 | 分配/次 | 范围 |
| --- | --- | --- | --- |
| 单 Turn、1,000 条验证事件 | 13.4 ms | 7.45 MB | 完整任务审查计算 |
| 单 Turn、10,000 条验证事件 | 97.6 ms | 91.9 MB | 完整任务审查计算 |
| 1,000 事件生成会话 DTO | 2.56 ms | 2.61 MB | 每 100 事件一个 Turn，含审查与会话摘要 |
| 10,000 事件生成会话 DTO | 24.0 ms | 25.6 MB | 同上 |
| 8 MB 日志解析 | 343 ms | 146 MB | 现有 ignored 记录合成负载 |
| 8 MB 已解析工具日志索引 | 458 ms | 413 MB | 摘要、规则与 SQLite 写入；不含解析 |
| 120 / 360 条时间线稳定帧 | 3.53 / 11.8 ms | 0.37 / 1.30 MB | MyGo headless，620×640 |
| 360 条时间线滚动 | 12.0 ms | 1.31 MB | headless 鼠标滚动 |
| 已在最新窗口接收新消息 | 0.148 ms | 0.52 MB | 有界合并，不含渲染和解析 |
| 历史窗口接收新消息 | 0.014 ms | 0.014 MB | 只更新已有记录、累计未读，不并入远端 tail |

审查证据去重使用保序集合，明细每组最多 8 项并保留总数。时间线最多保留 360 条已加载事件；历史窗口和 live tail 分开处理。上述 UI 数字只测合成视图，不代表 GPU 绘制、真实日志端到端耗时或帧率承诺。

复现：

```sh
go test ./internal/analyze ./internal/bindings -run '^$' \
  -bench 'Benchmark(ComputeTurnReviews|SessionViewTurnReviews)$' -benchtime=3x -benchmem
go test ./internal/perf -run '^$' \
  -bench 'Benchmark(Open|IndexTick)$' -benchtime=1x -benchmem
go test ./internal/nativeui -run '^$' \
  -bench 'BenchmarkTimeline' -benchtime=100ms -benchmem
```

### 恢复判定统一后的复测（2026-12-04）

分析版本 6，Apple M1 Pro，darwin/arm64，合成数据，`benchtime=3x`。目录上下文预建 Turn 索引，避免每条事件遍历全部任务；任务审查直接复用会话分析，不再二次计算恢复。目录参数按请求内容隔离，未知目录不跨任务匹配。

| 项目 | 耗时/次 | 累计分配/次 |
| --- | --- | --- |
| 单 Turn、1,000 条验证事件 | 18.6 ms | 8.29 MB |
| 单 Turn、10,000 条验证事件 | 97.0 ms | 100 MB |
| 1,000 个任务、2,000 条工具事件的恢复汇总 | 8.82 ms | 6.93 MB |
| 10,000 个任务、20,000 条工具事件的恢复汇总 | 82.7 ms | 82.1 MB |

恢复基准在 128 个已知目录间分配任务，每个任务包含一次失败和一次成功；命令为合成纯文本，不含显式 JSON 目录参数。这里只测分析层，不含解析、数据库或界面；与上表的首次测量相比，不据单次运行声明提速。

```sh
go test ./internal/analyze -run '^$' \
  -bench 'BenchmarkCompute(DigestRecovery|TurnReviews)$' -benchtime=3x -benchmem
```

## 边界与后续方向

列表生命周期游标和事件原文定位目前属于进程内缓存／规范模型；索引保存会话级解析进度，
不声称重启后可直接恢复未配对调用、usage、turn、cell 等 parser 状态。
追加优化现在完整验证旧前缀摘要，回归覆盖 inode、头部和旧边界均不变但中间生命周期被改写的场景。
先前头尾抽样版本约 0.19–0.28 ms 的结果不再作为当前口径；当前约 37 ms 是为修复重写误判作出的取舍。
冷列表延迟不包含后台基线的总 I/O／CPU；首次完整基线仍需顺序读取整份文件，单 worker 用于限制并行资源压力。
原文位置读取仍逐条核验原记录摘要。和原有文件缓存一样，完全保留大小、mtime 的原地修改不会自动失效；
显式重置缓存或重新打开可重读。并发写文件期间只发布已经观测到的版本，不承诺跨多次写操作的原子快照。

后续可引入持久化事件位置表／稀疏行锚点与版本化 summary manifest，进一步减少重启后的冷扫描。
完整增量规则引擎需要先缓存可失效的工具输入事实，处理旧调用结果补丁和失败恢复，
不直接给所有规则套一个只追加计数器。增量缓存不改变工具成功契约；恢复判定随分析版本更新，旧索引自动重算。
