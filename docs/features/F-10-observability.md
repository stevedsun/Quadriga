# F-10 可观测性与运行记录

> 状态：草案 · 依赖：F-01 · 里程碑：v0

## 1. 问题

跨多个 harness 的失败极难定位：可能是规划错、准入漏、Agent 输出错、校验器误判、
或者交接时字段丢了。没有统一的事件流，只能靠重放整段对话猜。

## 2. 目标

- 所有状态变化产生类型化事件，单一来源
- 事件带全局单调序号与属主，可重建任意时刻的状态
- run 目录自包含，可离线审计
- 支持按节点、按 Agent、按时间切片查看

## 3. 非目标

- 不做长期指标存储与看板（导出到外部系统）
- 不做分布式追踪的完整实现（保留 OTel 语义映射）
- 不做日志全文检索服务

## 4. 设计

### 4.1 事件格式

JSONL，每行一个事件：

```json
{
  "seq": 142,
  "ts": "2026-12-05T10:12:03.412+08:00",
  "run_id": "01J...",
  "node_id": "check",
  "agent": "auditor",
  "type": "artifact.validated",
  "data": {"name": "report", "passed": true, "validator": "checks/report.py"},
  "trace": {"attempt": 1, "caused_by": 138}
}
```

约定：
- `seq` 单调递增，run 内唯一
- `node_id` 可为空（run 级事件）
- `caused_by` 指向触发本事件的前一事件，用于串因果链
- 事件不可修改，只追加

任务、尝试、进程三条轴各自独立记录（见 F-05 4.1）：事件带 `attempt`（序号）
与 `process`（running / exited / lost / unverifiable）字段，任一轴变化单独成事件，
不去改写另外两轴。

### 4.2 事件类型

| 前缀 | 事件 |
|---|---|
| run | `run.started` `run.paused` `run.resumed` `run.finished` `run.budget_exceeded` |
| node | `node.admitted` `node.rejected` `node.started` `node.completed` `node.exception` `node.failed` `node.skipped` `node.cancelled` `node.retried` `node.circuit_broken` `node.question` `node.blocked` |
| artifact | `artifact.produced` `artifact.validated` `artifact.handoff_checked` |
| host | `host.decision` `host.replanned` `host.answer` |
| plan | `plan.generated` `plan.rejected_suggestion` |
| memory | `memory.written` `memory.injected` `memory.truncated` |
| capability | `skill.loaded` `mcp.called` `mcp.denied` |
| adapter | `adapter.spawned` `adapter.handshake` `adapter.error` `adapter.reaped` |
| policy | `policy.denied` `policy.approval_requested` `policy.approved` |

新增事件类型走版本化：`type` 加后缀 `@2` 表示结构变更，旧解析器忽略未知字段。

### 4.3 run 目录

```
<run>/
  manifest.json      # 最终状态快照
  events.jsonl       # 全量事件
  artifacts/         # 命名的交付物
  objects/           # 内容寻址
  logs/              # 子进程原始输出（可选，按策略裁剪）
  spec.yaml          # 本次运行的 spec 副本
```

复制整个目录即可移交审计，不依赖任何服务。

### 4.4 重建与重放

- `quad status --run <id>` 默认读 manifest；`--rebuild` 从事件流重算，用于校验一致性
- `quad replay <run>` 按事件时间轴重建 UI 状态，支持拖动进度
- 一致性检查：从事件流重建的最终状态必须与 manifest 完全一致，否则报 `state.diverged`

这个检查本身就是对运行时正确性的持续验证。

### 4.5 指标

每个节点记录：tokens 消耗、墙钟时长、重试次数、校验轮次、交接字节数。
run 级汇总：完成率、平均节点耗时、预算使用率、人工介入次数、覆盖率（来自 F-06）。

指标写到 `manifest.metrics`，不单独建库。需要长期趋势时导出 CSV。

### 4.6 日志分级与脱敏

| 级别 | 内容 | 默认 |
|---|---|---|
| summary | 节点级状态变化 | 始终记录 |
| detail | 工具调用、参数摘要 | 记录 |
| raw | 子进程原始输出 | 关闭，`--debug` 开启 |

脱敏在写入前完成：环境变量值、secret 匹配模式、绝对家目录路径。
子进程原始输出可能含敏感数据，默认不入库，只保留尾部若干行。

## 5. 失败模式

- **事件洪流**：高频进度事件撑爆磁盘。对 `node.progress` 类事件采样
- **事件丢失**：进程崩溃导致缓冲区未落盘。每事件同步写 + fsync 策略可配置
- **seq 断号**：并发写入产生空洞。单写入协程保证单调
- **日志泄密**：原始输出含 token。脱敏在写入前，不依赖后处理
- **重建不一致**：状态机与事件流两套真相。重建校验作为常规检查跑

## 6. 验收标准

- [ ] 任意 run 可从事件流完整重建，与 manifest 零差异
- [ ] 每个节点都有 started 与终态事件，成对出现
- [ ] 脱敏规则有单测，覆盖环境变量与常见 token 格式
- [ ] run 目录拷到另一台机器可直接 `quad status` 查看
- [ ] 事件写入吞吐满足 1000 events/s

## 7. 开放问题

- 是否需要把事件流格式直接对齐 OpenTelemetry 的 span 语义，还是保留自有格式再导出
- 原始日志的保留策略与默认值
- 多 run 并发时的目录布局（按日期分桶还是扁平）
