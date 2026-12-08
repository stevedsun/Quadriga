---
id: BUG-22
kind: bug
status: fixed
severity: medium
area: core/spec/planning
found_in: fdfcf5f
feature: F-04
verify: go test ./core/spec/planning -run TestGateArtifactBecomesOneInput
---
# BUG-22 One Human-Gate Artifact Becomes Two Workflow Inputs

## 1. Summary

When two nodes consume the same artifact from a human gate, the planner declares
one workflow input per consumer instead of one per artifact. The first input is
orphaned; both consumers reference the second.

## 2. Reproduction

Intake: s1 (tool) produces `rows`; s2 (human gate) produces `approval`; s3 and
s4 both read `approval`.

```
$ quad plan --file two-consumers.yaml --out out-two
exit 0

inputs:
  - id: src
  - id: approval       desc: produced at the human gate "s2"; the run waits for it
  - id: approval-x     desc: produced at the human gate "s2"; the run waits for it

graph:
  s3  in: {approval: $inputs.approval-x}
  s4  in: {approval: $inputs.approval-x}
```

`approval` is declared and never referenced. `plan.json` lists the same gate
twice:

```json
{"id": "approval",   "source": "human-gate:s2"}
{"id": "approval-x", "source": "human-gate:s2"}
```

## 3. Impact

The workflow declares a required input that no node reads. A runner that
resolves every input will ask the person for the same approval twice, or block
on a value that can never be produced. `plan.json`, the file a reviewer reads to
check the plan, reports two inputs and one gate — the counts do not add up.

The spec still passes `--strict`, so nothing warns the user.

## 4. Root cause

`core/spec/planning/skeleton.go`, `addInputs`, second loop:

```go
for _, e := range intake.Edges(in) {
	...
	id := sanitizeID(e.Artifact, "input")
	for used[id] { id = id + "-x" }
	used[id] = true
	inputID[e.Artifact] = id
	p.Inputs = append(p.Inputs, Input{...})
}
```

The loop is over edges, not over distinct artifacts. The second edge for the
same artifact allocates `-x` and overwrites `inputID[artifact]`, so the first
input becomes unreachable.

## 5. Fix

Deduplicate by artifact name before appending:

```go
if id, ok := inputID[e.Artifact]; ok {
	// already declared by the first consumer
	continue
}
```

Keep the `used` guard for genuine id collisions between different names.

## 6. Test to add

A unit test with one gate artifact read by two nodes: assert `len(p.Inputs) == 2`
(one global, one gate), assert both `In` references point at the same input id,
and assert `Check` reports no unused input.

## 7. Acceptance criteria

- [x] One human-gate artifact produces exactly one workflow input <!-- verify: go test ./core/spec/planning -run TestGateArtifactBecomesOneInput -->
- [x] Every consumer references that input <!-- verify: go test ./core/spec/planning -run TestGateArtifactBecomesOneInput -->
- [x] No declared input is unreferenced <!-- verify: go test ./core/spec/planning -run TestGateArtifactBecomesOneInput -->
