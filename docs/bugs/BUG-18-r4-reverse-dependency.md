---
id: BUG-18
kind: bug
status: fixed
severity: medium
area: core/spec/analysis
found_in: fd7dd96
feature: F-03
verify: go test ./core/spec/analysis -run 'TestR4|TestOutOfOrder|TestMinimalSplit'
---
# BUG-18 R4 Calls a Reverse Dependency a Parallel Branch

## 1. Summary

R4 fires when the next step does not depend on the current one. It never checks
the opposite direction. When a consumer is listed before its producer, R4
reports "parallel branch" for two steps that are strictly ordered, and
`minimal_split` then cuts between them, giving the consumer to the earlier
segment.

## 2. Reproduction

Two steps in reverse dependency order: `consume` reads `rows`; `produce` writes
`rows`. Different permissions and tools so the verdict is not vetoed.

```
$ quad analyze --file intake.yaml
verdict: multi_agent_recommended  (score 10.0 / 14.0)

boundaries:
  after consume  [R1 R2 R3 R4]
      · produce does not depend on consume: parallel branch

minimal split:
  [consume | produce]  0 artifact handoffs across the cut; strongest boundary after consume (R1+R2+R3+R4)
```

Every claim in that output is misleading:

- `consume` and `produce` are not parallel. `consume` cannot start until
  `produce` finishes.
- The cut puts the consumer in the first segment and its producer in the second.
- The note reports zero handoffs, while one handoff crosses the cut backwards.

## 3. Impact

`minimal_split` is a recommendation, not a candidate: the doc calls it "the
minimal viable split". A user who follows it creates two agents that deadlock:
the first waits for the second. F-04 planning on the same boundaries produces
the same inverted order.

The handoff count understates the cost in the one direction that matters, so the
note makes the bad split look cheap.

Out-of-order listing is allowed by intake validation. Steps are often written by
role rather than by execution order, so this is reachable without a malformed
file.

## 4. Root cause

- `core/spec/analysis/boundaries.go`, R4: `if !dependsOn(pred, i+1, i)` checks
  one direction only. A dependency from `a` to `b` is treated exactly like no
  dependency at all.
- `core/spec/analysis/review.go`, `MinimalSplit`: counts edges that cross from
  left to right and ignores edges that cross back. It never checks that the cut
  is legal.

## 5. Fix

R4 must require no dependency in either direction:

```go
if !dependsOn(pred, i+1, i) && !dependsOn(pred, i, i+1) {
	// parallel branch
}
```

`MinimalSplit` must reject an illegal cut and fall back to the next strongest
candidate:

```go
// A cut is legal only when no left step consumes from a right step.
for _, e := range stepEdges(in) {
	if leftIDs[e.To] && !leftIDs[e.From] {
		illegal = true
	}
}
```

Count both directions in the note, or state the backward edge explicitly
(`1 backward handoff`), so the number cannot hide it.

## 6. Test to add

A unit test with the reversed pair above: assert no R4 after `consume`, and
assert `MinimalSplit` returns no split (or a different, legal cut) instead of
`[consume | produce]`. A second test with a legal cut, asserting the handoff
count includes every crossing edge.

## 7. Acceptance criteria

- [x] R4 fires only when neither step depends on the other <!-- verify: go test ./core/spec/analysis -run TestR4RequiresNoDependencyEitherDirection -->
- [x] `minimal_split` never places a producer after its consumer <!-- verify: go test ./core/spec/analysis -run 'TestMinimalSplitRejectsIllegalCut|TestMinimalSplitFallsBackToLegalCut' -->
- [x] The handoff note accounts for edges crossing in both directions <!-- verify: go test ./core/spec/analysis -run 'TestMinimalSplitCountsEveryCrossingEdge|TestMinimalSplitRejectsIllegalCut' -->
- [x] An out-of-order intake produces the same boundary set as its topologically
      sorted equivalent <!-- verify: go test ./core/spec/analysis -run TestOutOfOrderIntakeMatchesSorted -->

The chosen cut is always legal, so its backward count is always zero; the note
says so explicitly (`0 backward`) rather than leaving the direction unsaid.
