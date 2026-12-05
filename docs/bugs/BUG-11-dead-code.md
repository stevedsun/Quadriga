---
id: BUG-11
kind: bug
status: fixed
severity: low
area: core/spec
found_in: 9400c5e
feature: F-01
verify: go test ./internal/repocheck -run TestValidatorHasNoDeadMaps
---
# BUG-11 Dead Code in the Validator

## 1. Summary

Three pieces of state are computed and never read. Each one suggests a check
that exists and does not, which is worse than an empty function.

## 2. Evidence

```
$ grep -n 'indeg' core/spec/l2.go
136:	indeg := map[string]int{}
158:			indeg[need]++

$ grep -n 'indexOf' core/spec/l2.go
176:	indexOf := map[string]int{}
178:		indexOf[n.ID] = i
```

Both maps are written and never read. `indeg` looks like the standard
Kahn-algorithm in-degree for cycle detection, but `findCycle` uses a DFS over
`edges` instead, so the map has no role.

`spec.Load` returns `Positions` as its second value. All three call sites
discard it (`wf, _, diags := spec.Load(...)`), and every diagnostic already
carries `line` and `col`.

## 3. Impact

A reader of `checkNeedsAndDAG` sees an in-degree map and concludes the function
uses topological sorting. It does not. When F-05's scheduler needs a topological
order, someone will reuse this and find that half the algorithm is missing.

The returned `Positions` is public API with no consumer, so it cannot be changed
without checking callers that do not exist.

## 4. Root cause

`core/spec/l2.go:130-221` was written with two approaches to cycle detection and
only one survived. `core/spec/load.go:53` exposes the position map for a
hypothetical caller that never arrived.

## 5. Fix

- Delete `indeg` and its writes.
- Delete `indexOf` and its writes.
- Change `Load` to return `(*Workflow, []Diagnostic)`. Keep `Positions` private.
- Add a comment at `findCycle` stating the direction of the edges: the map goes
  node → its dependencies, so a cycle in it is a cycle in the graph.

If a caller later needs positions, return them then, with a stated use.

## 6. Test

No new behavioral test. The compiler enforces the signature change. Add a
`staticcheck` (or `golangci-lint`) job so unused assignments of this shape are
caught in CI, since `go vet` does not report them.

## 7. Acceptance criteria

- [ ] No variable in `core/spec` is written and never read
- [ ] `Load` returns only what its callers use
- [ ] The edge direction is documented where `edges` is built
- [ ] `go build ./... && go test ./...` pass after the signature change
