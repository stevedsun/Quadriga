---
id: F-04
kind: feature
status: draft
depends_on: [F-01, F-02, F-03]
milestone: v1
---
# F-04 Harness Planning

## 1. Problem

There is a gap between a process and a spec. The process uses human language.
The spec is a machine-executable graph. Pure model generation invents
permissions, misses dependencies, and merges boundaries that must stay apart.
Pure rule generation writes weak responsibility text and weak tool suggestions.

## 2. Goals

- Two-stage generation: a deterministic skeleton, then model completion
- Every suggestion carries a reason and points back to a source step
- The result must pass F-01 validation and a set of deterministic re-checks
- The user can override any part. An override beats a suggestion.

## 3. Non-goals

- No promise that one generation is usable. The plan output is an editable starting point.
- No automatic change to the user's intake
- No decision about budget or vendors on the user's behalf

## 4. Design

### 4.1 Two stages

```
F-02 intake + F-03 analysis report
        │
        ├─ ① deterministic skeleton (pure function)
        │     boundaries → nodes
        │     step dependencies → edges
        │     verify → out.validator
        │     permissions → policies
        │
        └─ ② model completion (constrained generation)
              node naming, responsibility text
              tool and skill suggestions
              merge suggestions (weak boundaries only)
              budget draft
        │
        ▼
   deterministic re-check → spec + rationale
```

**Stage ① does not call a model.** Boundaries come from the F-03 rule output.
Dependencies come from intake `in` and `out`. Validators map directly. This part
is reproducible and testable.

**Stage ② fills structural slots only.** The input is the skeleton plus a list of
constraints. The output is constrained JSON. The model may not add nodes, add
permissions, or change the graph.

### 4.2 Hard constraints on model completion

| Constraint | On violation |
|---|---|
| Must not introduce a permission absent from the intake | Reject and fall back to the skeleton |
| Must not merge R2 (permission domain) or R6 (human point) boundaries | Reject that suggestion |
| Must not add a required artifact with no schema in `out` | Downgrade it to optional |
| A suggested skill or tool must exist in the capability registry | Mark it unresolved and keep it out of the spec |
| Budget must not fall below the skeleton estimate's lower bound | Raise it to the bound |

A rejection records a `plan.rejected` event. The user can see what the model tried
to do and why the layer stopped it.

### 4.3 Attaching rationale

Each generated field can carry `because`:

```yaml
agents:
  - name: extractor
    responsibilities: Extract structured rows from the source data
    because: [s1, s2]          # source step ids
    skills: [team/excel-parse]
    because: [s1]
```

The rationale does not affect execution. It supports review and later
re-planning. When rendered as a table, group it by source step. The user can then
check in one pass why a step became this agent.

### 4.4 User overrides

```yaml
overrides:
  agents:
    extractor:
      backend: codex            # override the default backend
      skills: {mode: replace, list: [team/excel-parse-v2]}
  graph:
    - op: merge                 # merge two nodes explicitly
      nodes: [extract, normalize]
    - op: drop
      node: summarize
```

Rules: an override always wins. When an override conflicts with a suggestion, the
tool prints an `override_conflict` warning. It does not accept the override
silently. A merge re-runs F-01 validation and the F-03 hard vetoes. A user who
forces a merge across an R2 boundary needs `--force`, and the merge goes into the
audit log.

### 4.5 Output

One directory, easy to diff and review:

```
<out>/
  workflow.yaml         # final spec
  rationale.md          # for humans: why the split looks this way
  analysis.json         # raw F-03 output
  plan.json             # for machines: skeleton, suggestions, rejected suggestions
```

## 5. Failure modes

- **The model cements a process error**: the intake itself has redundant steps, and the skeleton copies them into nodes. The response is that `quad plan` also prints the F-03 process review, so the problem shows up first.
- **Over-merging**: the model prefers fewer nodes to reduce complexity. Merging accepts weak boundaries only (R1, R3, R5). Strong boundaries (R2, R6) are blocked in code.
- **Non-reproducible generation**: two runs on the same intake name things differently. That is acceptable. The skeleton, however, must be byte-identical.
- **Budget underestimate**: models systematically undercount tokens. The skeleton lower bound is the floor, and the output marks the number as an estimate.

## 6. Acceptance criteria

- [ ] The skeleton is byte-identical for the same intake (the model part is excluded from the comparison)
- [ ] Every permission-violating suggestion is rejected, with a matching event
- [ ] 100% of generated results pass `quad validate --strict`
- [ ] Rationale covers at least 90% of agents and edges
- [ ] After a user override, every conflict produces a warning

## 7. Open questions

- Whether to diff successive plans and explain the change
- Whether the model vendor is configurable, or fixed to one model for stable output style
