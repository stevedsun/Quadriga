---
id: F-04
kind: feature
status: implemented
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
is reproducible and testable. `quad plan` requires the plannable intake level:
context_cost and duration estimates are budget inputs, and a skeleton that
guessed them would be fiction.

**Stage ② fills structural slots only.** The input is the skeleton plus a list of
constraints. The output is constrained JSON. The model may not add nodes, add
permissions, or change the graph. There is no built-in model (a global
non-goal): the completion arrives as a JSON file through
`quad plan --suggestions <file>`, produced by any model the user chooses —
the constraint layer, not the model's good behavior, is what makes this safe.
A pluggable planning-model connection is deferred (B-07).

The skeleton's mapping rules, each traceable to a source step:

| Intake | Plan |
|---|---|
| boundary R1–R7 after step i | node cut between i and i+1 |
| `actor: human` or `human_check: true` | human gate: no node; its consumed outputs become **required** workflow inputs (the run waits for the person) |
| step `out` | node artifact; `verify: schema` → schema ref, `verify: test` → validator ref |
| artifact flow | needs edge plus a `$nodes` reference; global inputs and gate artifacts reference `$inputs` |
| step permissions | `policies.permissions`: default is the intersection, max the union — nothing invented |
| context_cost, duration, tools | budget floor: max(one window, 2× declared context), the summed durations, the tool count |

Ids follow the shared spec grammar. An intake name outside it (an underscore,
say) is adapted and every adaptation is listed in `plan.json` and
`rationale.md`. The skeleton chooses no harness: every agent carries a
placeholder adapter until stage ② or an override names one.

The envelope mirrors the intake exactly, including permissions that cannot
take effect yet: the spec's network policy denies all egress, so a declared
`net:*` grant raises an `ineffective_permission` warning instead of silently
working or silently not working. The vocabulary that connects permissions to
network policy is F-11's to define.

### 4.2 Hard constraints on model completion

| Constraint | On violation |
|---|---|
| Must not introduce a permission absent from the intake | Reject and fall back to the skeleton |
| Must not merge R2 (permission domain) or R6 (human point) boundaries | Reject that suggestion |
| Must not add a required artifact with no schema in `out` | Downgrade it to optional |
| A suggested skill or tool must exist in the capability registry | Mark it unresolved and keep it out of the spec |
| Budget must not fall below the skeleton estimate's lower bound | Raise it to the bound |

A rejection records a `plan.rejected` event. The user can see what the model tried
to do and why the layer stopped it. Two details the table implies:

- Merging two nodes with a human step *between* them crosses R6 the same way a
  named R6 boundary does — swallowing a checkpoint is the defect R6 exists for.
- The capability registry is F-08 and does not exist yet, so today every tool
  or skill suggestion is unresolved by construction and stays out of the spec.

An override merge across R2 or R6 is refused without `--force`; with `--force`
it applies and lands in the audit list. A merge is checked in code for exactly
what a merge can break: the R2/R6 rules above, a duplicate artifact name
across the two nodes, and a cycle through a third node. The F-03 verdict veto
is defined on a whole intake, so it does not re-run on a two-node fragment.

### 4.3 Attaching rationale

The F-01 spec schema is closed: `workflow.yaml` carries contract fields only.
Rationale therefore travels beside the spec, in `plan.json` (for machines) and
`rationale.md` (for humans):

```json
{"nodes": [{
  "id": "extractor",
  "steps": ["s1", "s2"],
  "responsibilities": "Extract structured rows from the source data",
  "in": [{"arg": "rows", "ref": "$nodes.reader.out.raw-rows", "from_step": "s1"}]
}]}
```

`steps` is the node's `because`; every edge carries the producing step in
`from_step`. When `rationale.md` is rendered, the agents are grouped by source
step, so the user can check in one pass why a step became this agent. The
rationale does not affect execution. It supports review and later re-planning.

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
silently. A merge re-runs F-01 validation on the merged spec and is checked
against the same structural rules — R2/R6 boundaries, duplicate artifact names,
cycles. A user who forces a merge across an R2 boundary needs `--force`, and the
merge goes into the audit log. A drop that would break other nodes' references
is refused and names the consumers; the user decides what happens to them, the
tool does not guess. Skills are recorded on the plan and stay out of the spec
until F-08 lands.

### 4.5 Output

One directory, easy to diff and review — `--out`, default `plan/`:

```
<out>/
  workflow.yaml         # final spec
  rationale.md          # for humans: why the split looks this way
  analysis.json         # raw F-03 output
  plan.json             # for machines: skeleton, suggestions, rejected suggestions
```

The plan never overwrites a previous one silently: a second run into the same
directory needs `--overwrite` or a new `--out`. Nothing is written before the
deterministic re-check passes — a spec that fails `quad validate --strict`
does not reach the disk.

## 5. Failure modes

- **The model cements a process error**: the intake itself has redundant steps, and the skeleton copies them into nodes. The response is that `quad plan` also prints the F-03 process review, so the problem shows up first.
- **Over-merging**: the model prefers fewer nodes to reduce complexity. Merging accepts weak boundaries only (R1, R3, R5). Strong boundaries (R2, R6) are blocked in code.
- **Non-reproducible generation**: two runs on the same intake name things differently. That is acceptable. The skeleton, however, must be byte-identical.
- **Budget underestimate**: models systematically undercount tokens. The skeleton lower bound is the floor, and the output marks the number as an estimate.

## 6. Acceptance criteria

- [x] The skeleton is byte-identical for the same intake (the model part is excluded from the comparison) <!-- verify: go test ./core/spec/planning -run TestSkeletonDeterministic -->
- [x] Every permission-violating suggestion is rejected, with a matching event <!-- verify: go test ./core/spec/planning -run TestPermissionViolationRejected -->
- [x] 100% of generated results pass `quad validate --strict` <!-- verify: go test ./cmd/quad -run TestPlanWritesOutputDir -->
- [x] Rationale covers at least 90% of agents and edges <!-- verify: go test ./core/spec/planning -run TestRationaleCoverage -->
- [x] After a user override, every conflict produces a warning <!-- verify: go test ./core/spec/planning -run TestOverrideConflictWarning -->

## 7. Open questions

Both questions that were open here moved to the backlog with their trigger
conditions: plan-to-plan diffing (B-06) and a configurable planning model
(B-07). This section keeps only items under active work; there are none.
