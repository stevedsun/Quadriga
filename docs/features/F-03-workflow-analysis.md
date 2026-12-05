---
id: F-03
kind: feature
status: implemented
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

Deterministic readings, so two analysts see the same candidates:

- A boundary sits between two adjacent steps and is named by the step after
  which it falls (`after: s2`).
- R1 compares the set of `out` contracts (`type/format`, plus the schema file
  when declared) of the two steps. A schema change with the same format is a
  contract change.
- R2 compares permission domains (the part before the colon, `fs` in `fs:read`).
- R3 requires both tool sets non-empty; two empty tool lists are not a
  capability difference.
- R4 walks the dependency graph transitively in both directions: neither of
  the two steps may depend on the other by any path. A consumer listed before
  its producer is an ordered pair, not a parallel branch.
- R5 uses one window budget of 200k tokens (`WindowBudget`, a constant, not a
  configuration: two analysts must score the same process identically). It
  fires once, at the first boundary where the accumulated `context_cost`
  crosses 70%; every later boundary would also cross it, and repeating the
  rule adds noise, not information.
- R6 fires after a step with `human_check: true`.
- R7 counts a missing `verify` and `verify.kind: none` alike: neither is a
  decidable node.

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

Human gates (`actor: human`) are excluded from the agent split, so they do
not score D1, D3, and D5: a gate is not split candidate work.

Deterministic readings of the bands:

- D1/D5: "acceptance criteria" means `verify.kind: schema` or `test`.
- D2: work is the sum of `duration` when every step declares one, otherwise
  the step count; the critical path is the longest dependency chain under
  the same estimate. The evidence names which estimate produced the number.
  Every duration zero makes the ratio undefined, so the step-count estimate
  takes over and the evidence says why; intake L1 rejects a non-positive
  duration on new files (BUG-19).
  A dependency cycle makes D2 zero with an explicit "not estimable" note.
- D3: 2 requires two steps sharing no permission domain and no tool; a
  uniform process is 0; everything else is 1.
- D4: a handoff is one step-to-step edge; global inputs are not handoffs.
  2 when every handoff artifact carries a schema, 0 when one carries no
  declared type (the whole context must travel), 1 between.
- D6: the window is the same 200k budget as R5; missing `context_cost`
  counts as zero and the evidence says how many were missing.

Weighted score:

```
score = 1.5*D1 + 1.2*D2 + 1.0*D3 + 1.0*D4 + 1.5*D5 + 0.8*D6   # maximum 14.0
```

The score is rounded to one decimal, so the printed number is exactly what a
user recomputes by hand. The weight vector is versioned (`weight_version:
f03-w1` in the output): recalibrating on an evaluation set changes the
version, and old verdicts stay explainable.

| Range | Verdict |
|---|---|
| ≥ 9.5 | Multi-agent recommended |
| 6.0 to 9.5 | A split is possible, but give the minimal split and the expected gain |
| < 6.0 | A single agent is enough |

Hard vetoes, which override the score:

- `D5 = 0` and `D1 < 2` → not suitable for automation. Add acceptance criteria first.
- `D2 = 0` and `D3 = 0` → a single agent is enough. A split only adds coordination cost.

The first veto wins when both trip. The human condition — a `human_check`
step with no blocking mechanism yet — is not a verdict override: it is
reported per step in `blockers`, because the blocking mechanism is a runtime
concern of F-05, not a property of the process description.

### 4.4 Output

`quad analyze [--explain-score]` runs the analysis on the intake file
(`--file`, default `intake.yaml`). The verdict is written to `analysis.json`
next to the intake file, so a verdict always traces back to the exact intake
version (F-02 4.8: `intake_digest` is part of the output). `--json` prints the
same object to stdout. Every verdict is an answer, not an error: the exit
code is 0 whatever the verdict says. Below `analyzable` the command refuses
to run, prints the level blockers, and exits 1.

```json
{
  "verdict": "split_possible",
  "score": 8.8,
  "max_score": 14.0,
  "weight_version": "f03-w1",
  "intake_digest": "sha256:60c574...",
  "dimensions": [
    {"key": "D1", "name": "decomposability", "score": 2, "weight": 1.5,
     "evidence": ["every machine-executed step (s1, s2, s3) produces an artifact with a schema or test check"]}
  ],
  "boundaries": [
    {"after": "s2", "rules": ["R1"], "evidence": ["out contracts differ: {json} -> {md}"]}
  ],
  "minimal_split": [
    {"agents": ["s1-s2", "s3-s4"],
     "note": "1 artifact handoffs across the cut, 0 backward; strongest boundary after s2 (R1)"}
  ],
  "blockers": [
    {"step": "s4", "issue": "human_gate", "advice": "solve human intervention before orchestration"}
  ],
  "antipattern_hits": ["strong_sequential_dependency"],
  "review": {
    "redundant_steps": [],
    "missing_acceptance": {"steps": [], "share": 0},
    "work_for_human": [{"step": "s4", "reason": "actor: human — a gate, excluded from the agent split"}]
  }
}
```

The verdict values are `multi_agent_recommended`, `split_possible`,
`single_agent_enough`, and `not_suitable_for_automation` (the hard veto).
`minimal_split` names each segment by its step span (`s1-s2`) and cuts at the
strongest candidate boundary, with the artifact handoff count the cut buys. A
cut is legal only when no left step consumes from a right step — a split that
puts a producer after its consumer deadlocks — so an illegal strongest
boundary is skipped for the next strongest legal one, and the note counts the
crossing edges in both directions.

`--explain-score` prints the evidence behind each dimension and each boundary
in the human output; the JSON output carries the evidence always.

### 4.5 Process review (reported in parallel)

Beyond the score, report three classes of problem:

- **Redundant steps**: every `out` of the earlier step also appears in a later
  step's `out` list
- **Missing acceptance**: machine-executed steps without a validator, and
  their share of the total
- **Work for a human**: steps with `actor: human`, `human_check: true`, or
  `verify.kind: manual` on a machine step

Only machine-detectable markers are listed. Irreversible consequences and
external negotiation stay with the human reader; a marker that cannot be
traced to a field would be a guess dressed as a finding.

## 5. Failure modes

- **False positive**: multi-agent is recommended, but one agent is faster. Calibrate the weights on an evaluation set, and put the weight version in the output.
- **False negative**: the verdict says one agent, but the task exceeds the window. A low D6 weight causes this. Use real long tasks for regression.
- **Fake intake**: a user writes the name of a validator that does not exist. The executability check in F-06 catches it.
- **Black-box weights**: a user disagrees but cannot argue. Every dimension needs evidence, and the score must be recomputable.

## 6. Acceptance criteria

- [ ] On 20 labeled samples, the three-way verdict agrees with human judgment at 80% or better <!-- verify: none -->
- [x] Every verdict prints a complete evidence chain, with no empty fields <!-- verify: go test ./core/spec/analysis -run TestEvidenceChainComplete -->
- [x] The hard veto rules have unit tests that cover every combination <!-- verify: go test ./core/spec/analysis -run 'TestVetoCoversEveryCombination|TestHardVetoEndToEnd' -->
- [x] The scoring function is pure, has no I/O, and is unit-testable <!-- verify: go test ./core/spec/analysis -run 'TestAnalyzeIsPureAndReproducible|TestVerdictFromScore|TestScoreMatchesWeights' -->
- [x] Each boundary rule R1-R7 fires exactly on its documented condition <!-- verify: go test ./core/spec/analysis -run TestBoundaryRules -->
- [x] The analyzer refuses to run below analyzable and reports the blockers <!-- verify: go test ./cmd/quad -run TestAnalyzeRefusesBelowAnalyzable -->
- [x] The verdict is written to analysis.json with the intake digest, and --json prints the same object <!-- verify: go test ./cmd/quad -run 'TestAnalyzeWritesJSONReport|TestAnalyzeJSONOutput' -->

## 7. Open questions

- Whether to report a separate "process quality score", so it does not get mixed up with suitability
- Where the evaluation set comes from: internal real tasks plus public benchmarks, with internal tasks first

The parallelism workload estimate is decided for v1: durations when every
step declares one, step count otherwise, with the estimate named in the
evidence. If sample data shows user durations are noise, `context_cost`
becomes the estimate and the weight version changes.
