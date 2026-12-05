# F-02 结构化 Intake

> 状态：草案 · 依赖：F-01 · 里程碑：v1

## 1. 问题

用户最清楚的是「我平时怎么做这件事」，最不清楚的是「哪些环节可以交给机器」。
这两者之间的差距，无法靠自然语言描述补上：口头流程几乎总是漏掉产物格式、
验收标准和权限边界，而边界判定恰好全部依赖这三项。

intake 是这个框架的入口。它的质量决定了后面每一步的上限。

## 2. 目标

- 定义一份可校验、可 diff、可分阶段细化的流程描述格式
- 用户能在 10 分钟内从零填完一个 5 步流程
- 校验错误精确到步骤与字段，并给出补全建议
- 把「人能凭经验判断」和「机器需要可判定条件」的差异显式暴露出来
- 分析结论可追溯到具体版本的 intake

## 3. 非目标

- 不做流程挖掘（从运行日志自动还原，见 BACKLOG B-01）
- 不做 BPMN 级建模，不表达组织架构与审批链条
- 不直接作为运行时契约（见 4.6）

## 4. 设计

### 4.1 文件与命令

- 默认文件名 `intake.yaml`，可用 `--file` 指定
- 与 spec 分开存放，进版本控制，运行时只读

| 命令 | 作用 |
|---|---|
| `quad intake init` | 生成带注释的骨架 |
| `quad intake validate` | 三级校验，输出当前细化级别与缺口 |
| `quad intake show --tree` | 表格展示步骤、产物、依赖 |
| `quad intake diff <a> <b>` | 比对两个版本，标注新增/删除的步骤与产物 |

### 4.2 完整格式

```yaml
apiVersion: quadriga/v1
kind: Intake
metadata:
  name: price-audit
  owner: steve
  version: 3

context:                       # 可选，给分析器的背景
  domain: 国际货运运价
  constraints: [不允许外网, 单次处理不超过 500 行]
  known_failures: [源表列名每季度变化]

steps:
  - id: s1
    title: 读取源表
    actor: tool                # human | tool | llm | external
    action: 从 Excel 读出人员、航班、联程信息
    in:
      - {name: sheet, type: file, format: xlsx, required: true}
    out:
      - {name: rows, type: json, schema: schemas/rows.json, required: true}
    verify:
      kind: schema             # schema | test | manual | none
      ref: schemas/rows.json
    human_check: false
    permissions: [fs:read]
    tools: [python]
    context_cost: 12k
    duration: 5m
    notes: null
```

### 4.3 字段说明

| 字段 | 必填 | 说明 | 影响 |
|---|---|---|---|
| `id` | 是 | `s1` 形式，进程内唯一 | 引用锚点 |
| `title` | 是 | 一句话概括 | 生成的节点名候选 |
| `actor` | 是 | 谁执行：人/工具/模型/外部系统 | `human` 会转成人工 gate，不计入 Agent 分工 |
| `action` | 是 | 动词开头，具体动作 | 写职责描述的依据 |
| `in` | 分析级必填 | 输入及来源 | 决定依赖边 |
| `out` | 分析级必填 | 产物、格式、schema | 决定边界与交接契约 |
| `verify` | 分析级必填 | 怎么判断这步做对了 | 决定该步骤能否自动化 |
| `human_check` | 否 | 是否需要人工核对 | 天然边界，且不可自动化 |
| `permissions` | 分析级必填 | 需要的最小权限 | 权限域变化即边界 |
| `tools` | 否 | 用到的工具 | 工具集差异即边界候选 |
| `context_cost` | 否 | 该步大致上下文消耗 | 判断单窗口是否放得下 |
| `duration` | 否 | 大致耗时 | 关键路径与并行度估算 |

`actor` 的四种取值决定了后续处理方式：

| actor | 去向 |
|---|---|
| `human` | 人工 gate，不参与 Agent 分工 |
| `tool` | 确定性节点，直接调外部命令或脚本 |
| `llm` | Agent 节点，需要 harness |
| `external` | 外部系统，需要适配器 |

### 4.4 三种细化级别

| 级别 | 要求 | 能做什么 |
|---|---|---|
| draft | `id` `title` `actor` `action` | 只能看结构草图 |
| analyzable | 再加 `in` `out` `verify` `permissions` | 可跑 F-03 的打分与边界提取 |
| plannable | 再加 `context_cost` `duration` 与偏好 | 可跑 F-04 生成 spec |

`quad intake validate` 明确输出当前级别与升到下一级缺什么：

```
level: analyzable
blockers for plannable:
  - steps[3].context_cost: missing (needed for window split estimate)
  - steps[5].duration: missing (needed for critical path)
```

### 4.5 校验规则

| 级别 | 检查 | 处理 |
|---|---|---|
| L1 结构 | 必填字段、类型、枚举、id 唯一 | 拒绝，定位到 `steps[i].字段` |
| L2 引用 | `in` 能追溯到上游 `out` 或全局 `inputs`；schema 文件存在且可解析 | 拒绝 |
| L3 可分析 | 无环、每条 `out` 有类型、`verify.kind` 与 `actor` 相容 | 降级为 draft 并提示 |

相容性规则举例：`actor: llm` 且 `verify.kind: none` → 警告「该步骤无法判定完成，
建议补 schema 或转为 human」；这项不拒绝，但会让 F-03 的 D5 维度直接归零。

### 4.6 与运行时契约的关系

intake 描述**人现在怎么做这件事**。Agent 之间的交接格式定义在 spec 的节点
`out` 与 F-06 的交接检查里。字段有映射关系，约束强度不同：

| intake 字段 | 运行时对应 | 转换规则 |
|---|---|---|
| `out` | 节点 `out` | 保留 name/format；schema 必须可执行 |
| `verify` | `validator` | `kind: none` 或 `manual` 不得进入 spec：补校验，或标为人工节点 |
| `permissions` | `policies` | 只作边界信号，运行时权限另行求交集 |
| `human_check` | human gate | 转为阻塞式 gate，带超时策略 |

映射发生在 F-04 的骨架阶段。把 intake 直接当运行时契约会出两个问题：

1. 人的流程允许「凭经验判断」，机器执行必须有可判定的完成条件
2. intake 里还没有 Agent 的边界，交接双方要等分析之后才确定

交接的完整契约由三部分组成：交付物的形状（schema）、位置与身份（路径 + 内容哈希）、
验收（validator + 交接检查）。intake 只贡献第一项的一部分。

### 4.7 作者流程

从零填写的最短路径：

1. 先只写 `action`，把步骤列出来（5 步流程约 5 分钟）
2. 补 `out`：每步产出什么、什么格式。想不出来的步骤通常是 exploratory，先标 `actor: human`
3. 补 `verify`：怎么确认这步没做错。想了 30 秒想不出来的，写 `manual`
4. 补 `permissions` 与 `tools`
5. `quad intake validate`，按提示补到 `analyzable`

建议拿**最近一次真实做完的任务**照着填。凭空回忆会系统性地简化流程，
漏掉的往往正是最需要自动化的那几步。

### 4.8 版本与追溯

- `metadata.version` 手工递增，配合 git diff 看变更
- 大改另存文件，不覆盖历史
- 分析结果记录 intake 的 `sha256`，`analysis.json` 里有 `intake_digest` 字段，
  保证「这个结论对应哪份输入」可查

## 5. 失败模式

- **intake 造假**：`verify` 一律写 `manual` 掩盖没有验收标准。F-03 会把这类步骤
  计入「人工兜底率」，比率过高时直接给出警告
- **过度建模**：把 intake 写成 BPMN，字段越加越多，用户填不动。字段表保持封闭，
  新字段必须证明它影响某个具体判定
- **粒度过细**：20+ 步导致边界噪声过多。超过 15 步时提示合并相邻步骤
- **照抄模板**：`quad intake init` 的示例字段与真实业务不符。示例只用占位符，
  不放虚构业务内容
- **与 spec 两套真相**：用户手改 spec 后 intake 没同步。spec 里记录 `intake_digest`，
  不一致时提示重新生成

## 6. 验收标准

- [ ] 5 步流程从零填到 `analyzable` 用时 ≤ 10 分钟（3 人实测）
- [ ] L1/L2 错误 100% 定位到 `steps[i].字段`
- [ ] 三种细化级别的判定与阻塞项输出准确
- [ ] 同一 intake 的确定性分析结果可复现（`intake_digest` 相同则打分相同）
- [ ] `actor` 四类在 F-03/F-04 中均有明确去向，无遗漏分支
- [ ] intake 变更后，能从 `analysis.json` 的 digest 查出对应版本

## 7. 开放问题

- 是否需要领域模板库（货运、审计、内容生产各一套骨架）
- 是否支持子流程嵌套（`steps[].steps`），当前用平铺 + 命名前缀代替
- `context_cost` 的用户估算偏差很大，是否改为由 tokenizer 对样本文件实测
