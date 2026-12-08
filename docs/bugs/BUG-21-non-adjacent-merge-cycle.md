---
id: BUG-21
kind: bug
status: fixed
severity: medium
area: core/spec/planning
found_in: fdfcf5f
feature: F-04
verify: go test ./core/spec/planning -run TestMergeCycleRejected
---
# BUG-21 Merging Non-Adjacent Nodes Can Abort the Plan with a Cycle

## 1. Summary

A merge suggestion names any two nodes. The constraint check looks only at R2
and R6 boundaries inside the merged span. It never asks whether the merge keeps
the node graph acyclic. Merging two nodes that have another node between them
can make the merged node depend on that node while the node depends on the
merged node, which the re-check reports as `L2.graph.cycle`.

## 2. Reproduction

Base intake: `plannable.yaml`, a chain s1 → s2 → s3.

```json
{"merges": [{"nodes": ["s1", "s3"], "reason": "fewer agents"}]}
```

```
$ quad plan --file plannable.yaml --out out-skip --suggestions sug-skip.json
workflow.yaml:19:7  error  L2.graph.cycle  graph[0]: the graph contains a cycle: s1 -> s2 -> s1
quad plan: refusing to write a spec that fails --strict
exit 1
```

The merged node keeps s1's id, absorbs s3, and still needs s2 — while s2 needs
the merged node.

## 3. Impact

A model suggestion again discards the whole plan, this time with a diagnostic
about a cycle rather than about the merge. The user has to work backwards from
`graph[0]` to the suggestion.

The same path is reachable through an override: merging s1 and s3 raises the
same cycle message, not "these nodes are not adjacent" or "this merge creates a
cycle". The override is refused, so nothing is written, but the reason is not
the one the user needs.

## 4. Root cause

`core/spec/planning/suggest.go`, `crossesHardBoundary`: checks human steps in
the span and R2/R6 boundary rules only.

`core/spec/planning/suggest.go`, `mergeNodes`: removes the internal handoff and
rewires references, but never re-checks the needs graph. A merge can make `a`
depend on an intermediate node `c` (through `b`'s inputs) while `c` depends on
`a` (through `a`'s outputs).

## 5. Fix

After computing the merged node, check the node graph for a cycle and refuse
with a message that names the intermediate nodes:

```go
if cycle := nodeCycle(p); cycle != "" {
	return errf("merging %q and %q would create a cycle through %s", a.ID, b.ID, cycle)
}
```

Call it from `mergeNodes` so both the suggestion and the override path get the
same refusal. In `applyMergeSuggestion`, turn the error into a
`plan.rejected` event with reason `merge_creates_cycle`.

## 6. Test to add

A unit test with the three-node chain above: submit `merge s1+s3`; assert one
`plan.rejected` event, no cycle diagnostic, and a written plan. A second test
asserting that merging two independent nodes is still allowed.

## 7. Acceptance criteria

- [x] A merge that would create a cycle is rejected as a suggestion, with an event <!-- verify: go test ./core/spec/planning -run TestMergeCycleRejected -->
- [x] The plan is still written after the rejection <!-- verify: go test ./core/spec/planning -run TestMergeCycleRejected -->
- [x] An override merge that would create a cycle fails with a message naming the cause <!-- verify: go test ./core/spec/planning -run TestMergeCycleRejected -->
