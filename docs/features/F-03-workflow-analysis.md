---
id: F-03
kind: feature
status: draft
depends_on: [F-01, F-02]
milestone: v1
---
# F-03 Workflow Analysis and Suitability Assessment

## 1. Problem

Two things happen at the same time:

1. Users struggle to split a process into a sound agent division, and a wrong split is expensive
2. Many tasks do not suit multiple agents at all. Forcing a split adds coordination cost to latency and spend

The framework must give a verdict before any work starts. A user must be able to
challenge and re-check that verdict.

## 2. Goals

- Extract agent boundary candidates deterministically from a structured process description
- Produce one of three verdicts: multi-agent recommended, single agent is enough, or not suitable for automation
- Attach evidence to each verdict, traceable to a specific step
- When a verdict is overturned, offer a minimal viable split

## 3. Non-goals

- No promise that the verdict is always right. A wrong score is worse than no score, so the verdict must be explainable.
- Not an analysis of code structure (that is a different problem)
- No replacement for human review of the process

## 4. Design

### 4.1 Input

The only input is the `intake.yaml` defined by F-02. The analyzer does not read
natural language and does not guess fields. A missing field is reported as a
missing field, and the user goes back to fill it in.

Intake has three refinement levels. This feature requires at least `analyzable`.
Below that level the analyzer refuses to run and does not infer. A forced score
without acceptance criteria is more dangerous than no score.

### 4.2 Boundary extraction (deterministic rules)

| Rule | Condition | Rationale |
|---|---|---|
| R1 | Adjacent steps have different artifact schemas | A change in artifact contract is a natural boundary |
| R2 | Permission domains differ | Permissions cannot pass across agents, so the work must split |
| R3 | Tool sets or MCP servers do not overlap | Context and authorization surface differ |
| R4 | A no-dependency branch exists | Parallel work is the only source of gain |
| R5 | Accumulated `context_cost` exceeds 70% of one window budget | The work must split |
| R6 | `human_check: true` | A human point is a boundary, and cannot be automated |
| R7 | `verify` is empty | The step cannot be a decidable node. Add a check or keep it human. |

The rules produce **candidate boundaries** only. They do not create roles.
Merging adjacent candidates is the job of F-04.

### 4.3 Suitability scoring

Six dimensions, each scored 0 to 2:

| Dimension | 0 | 1 | 2 |
|---|---|---|---|
| D1 Decomposability | No clear artifact edges | Some steps produce artifacts | Every step produces an artifact with acceptance criteria |
| D2 Parallelism | Total work / critical path < 1.3 | 1.3 to 2.0 | > 2.0 |
| D3 Capability complementarity | Same tools and permissions | Partly different | Permission domains and tool sets differ clearly |
| D4 Handoff cost | Must pass the whole context | Structured summary | File plus pointer |
| D5 Acceptance determinism | No machine check | Some steps have a validator | Every step has a validator |
| D6 Scale | One step is enough | 3 to 5 steps | More than 5 steps, and one window does not hold them |

Weighted score:

```
score = 1.5*D1 + 1.2*D2 + 1.0*D3 + 1.0*D4 + 1.5*D5 + 0.8*D6   # maximum 14.0
```

| Range | Verdict |
|---|---|
| ≥ 9.5 | Multi-agent recommended |
| 6.0 to 9.5 | A split is possible, but give the minimal split and the expected gain |
| < 6.0 | A single agent is enough |

Hard vetoes, which override the score:

- `D5 = 0` and `D1 < 2` → not suitable for automation. Add acceptance criteria first.
- `D2 = 0` and `D3 = 0` → a single agent is enough. A split only adds coordination cost.
- A `human_check` exists but no blocking mechanism exists → solve human intervention before orchestration.

### 4.4 Output

```json
{
  "verdict": "multi_agent_recommended",
  "score": 10.4,
  "dimensions": {"D1": 2, "D2": 1, "D3": 2, "D4": 2, "D5": 1, "D6": 2},
  "boundaries": [
    {"after": "s1", "rules": ["R1", "R2"], "evidence": ["schema: rows→confirmed", "fs:read → none"]}
  ],
  "minimal_split": [
    {"agents": ["extractor", "auditor"], "note": "only one file handoff between the two segments"}
  ],
  "blockers": [
    {"step": "s2", "issue": "no_validator", "advice": "add a schema check or keep a human review"}
  ],
  "antipattern_hits": ["strong_sequential_dependency"]
}
```

`--explain-score` prints evidence for each dimension, so a user can challenge a
specific rule.

### 4.5 Process review (reported in parallel)

Beyond the score, report three classes of problem:

- **Redundant steps**: the artifact is fully covered by a later step
- **Missing acceptance**: the list of steps without a validator, and their share of the total
- **Work for a human**: steps with vague criteria, irreversible consequences, or a need for external negotiation

## 5. Failure modes

- **False positive**: multi-agent is recommended, but one agent is faster. Calibrate the weights on an evaluation set, and put the weight version in the output.
- **False negative**: the verdict says one agent, but the task exceeds the window. A low D6 weight causes this. Use real long tasks for regression.
- **Fake intake**: a user writes the name of a validator that does not exist. The executability check in F-06 catches it.
- **Black-box weights**: a user disagrees but cannot argue. Every dimension needs evidence, and the score must be recomputable.

## 6. Acceptance criteria

- [ ] On 20 labeled samples, the three-way verdict agrees with human judgment at 80% or better
- [ ] Every verdict prints a complete evidence chain, with no empty fields
- [ ] The hard veto rules have unit tests that cover every combination
- [ ] The scoring function is pure, has no I/O, and is unit-testable

## 7. Open questions

- Parallelism needs a workload estimate. When users estimate badly, should we use step count times `context_cost` instead?
- Whether to report a separate "process quality score", so it does not get mixed up with suitability
- Where the evaluation set comes from: internal real tasks plus public benchmarks, with internal tasks first
