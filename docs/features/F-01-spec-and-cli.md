# F-01 声明式 Spec 与 CLI

> 状态：草案 · 依赖：无 · 里程碑：v0

## 1. 问题

用户手里是流程，框架需要的是图。中间这层表示必须同时满足：可版本化、可 diff、
可静态校验、能被模型生成、也能被手工修改。

## 2. 目标

- 一个 YAML 文件描述完整编排：输入、Agent、依赖图、交付物、预算、策略
- 三级校验，错误定位到文件行号与字段路径
- CLI 覆盖从生成到复盘的完整闭环
- spec 是一等公民：有 apiVersion，可迁移，可 diff

## 3. 非目标

- 不做可视化编辑器（v3 的 UI 是 spec 的视图，不是另一种真相来源）
- 不做模板市场
- 不内嵌模板字符串与条件分支语言（保持数据，不变成编程语言）

## 4. 设计

### 4.1 顶层结构

```yaml
apiVersion: quadriga/v1
kind: Workflow
metadata:
  name: price-audit
  labels: {team: finance}

inputs: []      # 外部输入声明
agents: []      # 可组合单元与配置
graph: []       # 节点与依赖
budget: {}      # 全局预算
policies: {}    # 权限、网络、审批
```

### 4.2 引用语法

| 形式 | 含义 |
|---|---|
| `$inputs.sheet` | 外部输入 |
| `$nodes.extract.out.rows` | 上游节点交付物 |
| `$env.FOO` | 环境变量（需在 policies 白名单内）|

引用只能指向已完成节点，且必须存在数据依赖边。校验器同时检查
「引用了但没连边」和「连边了但没引用」两种不一致。

### 4.3 节点

```yaml
- id: check
  agent: auditor
  needs: [extract]
  in:  {rows: $nodes.extract.out.rows}
  out:
    report:
      path: artifacts/report.md
      schema: schemas/report.json
      validator: ./checks/report.py
      required: true
  retry: {max: 1, backoff: 30s}
  timeout: 20m
```

约束：
- `id` 全局唯一，`[a-z][a-z0-9-]{0,63}`
- `needs` 必须构成有向无环图
- `out` 至少一项 `required: true`，否则该节点无法被判定完成
- 路径必须是相对于 run 目录的相对路径，禁止 `..` 与绝对路径

### 4.4 三级校验

| 级别 | 检查内容 | 触发时机 | 失败后果 |
|---|---|---|---|
| L1 语法 | JSON Schema、必填、枚举、正则 | `validate` / `run` 前 | 拒绝加载 |
| L2 语义 | 引用可解析、DAG 无环、预算非负、id 唯一、路径合法 | `validate` / `run` 前 | 拒绝加载 |
| L3 准入 | 适配器能力、环境可用性、凭据存在、沙箱资源 | 调度前，逐节点 | 该节点不启动 |

L1/L2 是纯函数，可在 CI 里跑。L3 依赖运行时环境，只在实际调度前判定。

### 4.5 CLI

二进制名 `quad`。

| 命令 | 作用 |
|---|---|
| `quad init` | 生成最小 spec 与目录骨架 |
| `quad validate [--strict]` | L1+L2 校验，输出结构化错误 |
| `quad analyze` | 适合性判定（F-03）|
| `quad plan` | 从流程合成 spec（F-04）|
| `quad explain` | 静态分析：图结构、关键路径、预算可行性 |
| `quad run` | 调度执行（F-05）|
| `quad status` | 当前 run 的节点状态表 |
| `quad logs --node` | 节点事件与输出 |
| `quad verify` | 重新跑校验，输出覆盖率（F-06）|
| `quad memory` / `quad skill` | 能力与记忆管理（F-08/F-09）|

全局参数：`--file`、`--run-dir`、`--json`（机器可读输出）、`--no-color`。

### 4.6 退出码

| 码 | 含义 |
|---|---|
| 0 | 成功 |
| 1 | spec 非法（L1/L2）|
| 2 | 准入失败（L3）|
| 3 | run 失败（有节点 failed）|
| 4 | 预算超限 |
| 5 | 校验未通过（gate 失败）|

## 5. 失败模式

- **spec 变成图灵完备的 DSL**：一旦加入条件分支与循环，静态分析失效。遇到诉求先问能否用图结构表达。
- **引用歧义**：`$nodes.a.out.rows` 与 `$nodes.a.out.rows.meta` 混用导致类型漂移，靠 schema 卡住。
- **版本升级破坏用户文件**：`apiVersion` 必须严格校验，`quad migrate` 做显式转换，不做隐式兼容。
- **错误信息不可定位**：所有 L1/L2 错误必须带 `file:line:col` 与字段路径。

## 6. 验收标准

- [ ] 20 个反例 spec 全部被拒，错误定位准确到行
- [ ] `quad validate --json` 输出稳定，可供 CI 消费
- [ ] 一个 spec 在 macOS / Linux / WSL 上校验结果一致
- [ ] spec 变更可用 `git diff` 阅读，无生成物污染

## 7. 开放问题

- 是否支持多文件 spec（`graph` 按节点拆文件），避免大图难维护
- `out.path` 用相对路径还是逻辑名 + 存储后端解析，影响可迁移性
