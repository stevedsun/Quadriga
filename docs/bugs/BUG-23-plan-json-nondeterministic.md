---
id: BUG-23
kind: bug
status: fixed
severity: low
area: core/spec/planning
found_in: fdfcf5f
feature: F-04
verify: go test ./core/spec/planning -run 'TestPlanJSONDeterministic|TestSkeletonDeterministic'
---
# BUG-23 plan.json Is Not Byte-Identical Across Runs

## 1. Summary

`ApplyOverrides` iterates a map of agents. Go randomizes map order, so the
`warnings` array in `plan.json` can arrive in a different order on each run,
even when the intake, suggestions and overrides are identical.

## 2. Reproduction

Two nodes, two conflicting overrides:

```yaml
agents:
  s1: {backend: over-a}
  s2: {backend: over-b}
```

Run the same command fifteen times into fresh directories:

```
distinct plan.json hashes: 2
distinct warning orders: 2
 - ('node "s2": ...', 'node "s1": ...')
 - ('node "s1": ...', 'node "s2": ...')
```

## 3. Impact

The skeleton is byte-identical, which is what criterion 1 measures. `plan.json`
is not, and `plan.json` is the file the backlog item B-06 (plan-to-plan diff)
compares. Every diff would show warning churn that has no meaning.

The same randomness makes any future test that hashes `plan.json` flaky.

## 4. Root cause

`core/spec/planning/override.go`:

```go
for id, ov := range o.Agents {
```

Map iteration order is unspecified. Warnings are appended in that order.

## 5. Fix

Sort the keys first:

```go
ids := make([]string, 0, len(o.Agents))
for id := range o.Agents {
	ids = append(ids, id)
}
sortStrings(ids)
for _, id := range ids {
	ov := o.Agents[id]
	...
}
```

Check the rest of the package for the same pattern: `sortedKeys` already
exists and should be the only way a map reaches output.

## 6. Test to add

A test that applies two conflicting overrides a hundred times and asserts the
rendered `plan.json` and the warnings slice are identical every time. A
byte-comparison of two runs is enough.

## 7. Acceptance criteria

- [x] Two identical runs produce byte-identical `plan.json` <!-- verify: go test ./core/spec/planning -run TestPlanJSONDeterministic -->
- [x] Warnings are ordered by node id <!-- verify: go test ./core/spec/planning -run TestPlanJSONDeterministic -->
