# F-06 确定性交付

> 状态：草案 · 依赖：F-01 · 里程碑：v0

## 1. 问题

LLM 的输出永远不确定。想要可交付的结果，唯一可行的路径是把不确定性关在验收环节之外：
每份交付物都有机器可判定的契约，交接前必须通过。

没有这一层，多 Agent 编排只是把不确定性放大了 N 倍。

## 2. 目标

- 每个节点的产出有路径、schema、校验器
- 校验分级，模型判官不能作为唯一门
- 交付物内容寻址，可追溯、可重放、可比对
- 交接前强制检查，不合格不流向下一节点
- 覆盖率可度量：让用户知道哪些交付物其实没被验证

## 3. 非目标

- 不保证 LLM 输出可复现
- 不替代业务方的验收标准；框架只执行，不发明
- 不做数据质量平台

## 4. 设计

### 4.1 交付物契约

```yaml
out:
  report:
    path: artifacts/report.md
    schema: schemas/report.json
    validator: ./checks/report.py
    required: true
    nondeterministic: false     # 是否允许内容每次不同
```

四条约束：
- `path` 相对 run 目录，禁止越界
- `required: true` 的交付物缺失 → 节点不得 completed
- 有 `schema` 则做结构化校验，无 schema 则至少检查存在性与非空
- `validator` 为外部可执行文件，协议见 4.3

### 4.2 校验分级

| 级别 | 内容 | 判定者 | 可否作为唯一门 |
|---|---|---|---|
| L0 | 存在性、非空、路径合法、JSON 可解析 | 运行时 | 可以 |
| L1 | schema、编译通过、lint、快照 diff | 确定性工具 | 可以 |
| L2 | 单测、不变量（行数、字段、权限、敏感词）| 项目自带测试 | 可以 |
| L3 | 表达完整性、推理连贯、与需求的相关性 | 模型判官 | 不可以 |

L3 只能作为补充信号。规则：节点通过判定要求「所有 required 交付物的 L0–L2 全通过」，
L3 只影响告警与报告，不影响 gate。

### 4.3 Validator 协议

执行方式：

```
validator <artifact-path> --manifest <manifest.json>
```

- stdin：可选，传交付物内容（大文件走路径即可）
- stdout：JSON

```json
{
  "passed": false,
  "findings": [
    {"level": "error", "code": "MISSING_FIELD", "path": "$.rows[3].amount", "message": "金额缺失"},
    {"level": "warn",  "code": "SUSPICIOUS",    "path": "$.rows[9].date",   "message": "日期早于合同起始"}
  ],
  "meta": {"duration_ms": 120, "version": "1.2.0"}
}
```

- 退出码：0 通过，1 未通过，2 执行错误（视为未通过）
- 超时默认 60s，可配置
- 输出超过 256KB 截断并告警
- validator 崩溃不得被视为通过

### 4.4 交接检查

上游 completed 后、下游 admitted 之前执行：

1. 上游 validator 重跑一次（防止存储后被篡改）
2. schema 兼容性：下游 `in` 声明的字段是否都能从上游 `out` 解析
3. 引用完整性：路径存在、可读、大小在限制内
4. 溯源记录：把 `(node, artifact, sha256)` 写入下游的输入清单

任一项失败 → 下游 rejected，等待 host 决策。

### 4.5 存储与 manifest

```
<run>/
  manifest.json
  events.jsonl
  artifacts/
    rows.json
  objects/            # 内容寻址，硬链接或复制
    ab/cd/abcd...ef
```

manifest 记录：

```json
{
  "run_id": "01J...",
  "spec_sha256": "...",
  "started_at": "...",
  "nodes": {
    "extract": {
      "status": "completed",
      "attempts": 1,
      "artifacts": [
        {"name": "rows", "path": "artifacts/rows.json", "sha256": "...", "validators": [{"passed": true}]}
      ],
      "inputs": [{"from": "s1", "sha256": "..."}]
    }
  },
  "budget": {"nodes_used": 3, "tokens_used": 412000}
}
```

内容寻址让「同一交付物」有唯一身份：跨 run、跨图都能判断是不是同一份东西，
F-09 的记忆引用也依赖这个哈希。

### 4.6 覆盖率的度量

`quad verify --coverage` 输出：

| 指标 | 含义 |
|---|---|
| 契约覆盖率 | 有 schema 或 validator 的 required 交付物占比 |
| 强验证覆盖率 | 至少有一个 L1/L2 校验的占比 |
| 人工兜底率 | 仅靠 human_check 的节点占比 |

覆盖率低于阈值时给出明确警告。这是产品诚实的部分：没验证的东西，
框架不该假装它被验证了。

### 4.7 防篡改

- validator 与 schema 对执行 Agent 只读（见 F-11）
- 每次运行记录 validator 的哈希与版本
- 交付物在 storage 层只写不改，重跑产生新 run 目录

## 5. 失败模式

- **校验器写得太松**：永远通过，等于没有。用 mutation testing 抽样验证校验器有效性
- **校验器依赖网络**：离线环境下不可用。要求 validator 声明网络需求，准入时检查
- **L3 被当作唯一门**：模型判官可以被说服。代码层禁止 L3-only 配置
- **覆盖率虚高**：一个空 schema 也算有 schema。要求 schema 至少约束一个字段类型
- **validator 执行任意代码**：本质是执行用户代码，必须进沙箱，与 agent 同权限域

## 6. 验收标准

- [ ] L0–L2 全部通过的节点，才可能进入 completed（状态机层强制）
- [ ] validator 崩溃/超时 100% 判为未通过
- [ ] 交付物篡改后，交接检查能检出
- [ ] `verify --coverage` 与人工审计结果一致
- [ ] 一个 run 目录可直接打包移交，无需外部依赖即可审计

## 7. 开放问题

- 二进制交付物（图片、PDF）如何做版本比对
- 是否内置常用 validator（JSON schema、Markdown 结构、Python 语法、diff 阈值）
- L1 的「快照 diff 阈值」需要可配置，默认值如何定
