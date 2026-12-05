# F-08 能力注册（Skill 与 MCP）

> 状态：草案 · 依赖：F-01 · 里程碑：v2

## 1. 问题

多个 Agent 需要共用一部分能力，又必须能各自维护私有能力。如果每个 Agent
各连各的 MCP、各装各的 skill，会出现三件事：授权面失控、版本漂移、审计无单点。

## 2. 目标

- Skill 三层作用域，解析顺序确定，同名冲突显式处理
- MCP 由控制平面统一代理，避免各子进程直连
- 版本锁定，可复现
- 能力按需加载，控制上下文成本

## 3. 非目标

- 不做 skill 市场（v3 再议）
- 不做 MCP server 的实现，只做接入与治理
- 不保证所有 skill 对所有后端可用

## 4. 设计

### 4.1 Skill 作用域

| 层 | 位置 | 生命周期 | 典型用途 |
|---|---|---|---|
| private | `agents/<name>/skills/` | 随 Agent 定义 | 该角色的专门流程 |
| team | `<project>/.quadriga/skills/` | 随项目 | 项目内共享约定 |
| global | `~/.quadriga/skills/` | 跨项目 | 个人常用能力 |

解析顺序：`private → team → global`，命中即停。

同名策略必须显式声明，默认 `reject`：

```yaml
skills:
  mode: extend          # replace | extend | reject
  list: [team/excel-parse]
```

| 模式 | 行为 |
|---|---|
| reject（默认）| 同名出现在多个层级即报错，要求用户消歧 |
| replace | 高层完全覆盖低层 |
| extend | 高层在前、低层在后拼接，存在冲突指令时告警 |

默认拒绝的理由：静默覆盖是这类系统最难排查的一类问题。

### 4.2 加载与披露

两级加载：

1. **索引**：只注入 name + description + 触发条件，进 system prompt
2. **正文**：命中触发条件后按需读取

索引体积目标 < 4KB，超出时按使用频次裁剪并告警。

Skill 是文件，不是代码：Markdown + 可选的脚本目录。脚本通过进程调用，
不在控制平面内执行。

### 4.3 MCP 代理

```yaml
mcp:
  servers:
    - name: s3
      transport: stdio
      command: mcp-server-s3
      secrets: [AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY]
      allow_tools: [list_objects, get_object]
      rate_limit: 30/m
```

控制平面持有连接，Agent 通过控制平面发起的工具调用间接使用：

```
Agent 进程 ──tool.call──▶ 控制平面 ──▶ MCP Server
                            │
                            ├─ 工具白名单校验（按 agent）
                            ├─ 限流
                            ├─ 审计日志（谁、何时、参数摘要）
                            └─ 结果裁剪与截断
```

好处是授权、限流、审计都有单点。代价是控制平面成为转发瓶颈，
用并发转发与流式透传缓解。

### 4.4 版本锁定

`quadriga.lock` 固定：

- 每个 skill 的内容哈希
- 每个 MCP server 的版本与工具清单哈希
- 适配器版本

`quad validate --frozen` 时锁文件与 spec 不一致即失败。这让一次 run 的关键依赖
可复现，也避免上游 skill 静默变更导致行为漂移。

### 4.5 能力与 Agent 的匹配

Agent 声明需要的工具与 skill，准入阶段检查：

- 引用的 skill 能解析到且版本满足
- 引用的 MCP 工具在该 agent 的 allowlist 内
- 适配器能力足以承载（例如需要 tool_allowlist 的 agent 不能接只有文件访问的后端）

不满足的检查在调度前拒绝，不进入执行。

## 5. 失败模式

- **Skill 膨胀**：全局库越来越大，索引超预算。定期清理 + 使用频次统计
- **MCP 单点故障**：控制平面转发挂了所有 Agent 都挂。超时、熔断、失败降级为「工具不可用」
- **凭据泄漏**：Agent 进程能读到 secrets。凭据只在控制平面持有，注入发生在调用瞬间
- **版本漂移**：团队共享 skill 被改动，历史 run 无法复现。靠 lock 文件与内容哈希
- **工具描述注入**：MCP server 返回的工具描述可能包含恶意指令。工具描述进上下文前做来源标记

## 6. 验收标准

- [ ] 三层同名默认报错，三种模式行为有单测
- [ ] 所有 MCP 调用有审计记录，可追溯到 agent 与 run
- [ ] 索引体积超限时告警并给出裁剪建议
- [ ] `--frozen` 能检出任意 skill 内容变更
- [ ] Agent 进程无法直接读取 secrets（用进程环境检查验证）

## 7. 开放问题

- Skill 之间是否允许声明依赖，形成组合
- 是否需要「能力评分」：同一能力多个实现时的自动选择
- MCP 代理的流式透传在 stdio 传输下的实现方式
