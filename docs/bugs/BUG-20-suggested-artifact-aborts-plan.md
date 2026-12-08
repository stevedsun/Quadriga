---
id: BUG-20
kind: bug
status: fixed
severity: medium
area: core/spec/planning
found_in: fdfcf5f
feature: F-04
verify: go test ./core/spec/planning -run 'TestSuggestedArtifactRejectedAcrossNodes|TestRequiredArtifactDowngraded'
---
# BUG-20 A Suggested Artifact Name Can Abort the Whole Plan

## 1. Summary

Stage ② may add artifacts to a node. The uniqueness check looks only inside
that node. A suggested name that another node already produces creates a second
artifact with the same path, the deterministic re-check fails, and the command
exits 1 with no plan written and no `plan.rejected` event.

The constraint layer is meant to contain model output. Here model output
destroys the run.

## 2. Reproduction

Base intake: `core/spec/intake/testdata/plannable.yaml` (s1 produces `rows`).

```json
{"nodes": [{"node": "s2", "artifacts": [
  {"name": "rows", "format": "json", "schema": "schemas/rows.json", "required": true}
]}]}
```

```
$ quad plan --file plannable.yaml --out out-dup --suggestions sug-json
workflow.yaml:49:19  error  L2.out.duplicate-path  graph[1].out.rows.path:
  artifact path "artifacts/rows.json" is already produced by
  graph[0].out.rows.path; every artifact needs its own path
quad plan: refusing to write a spec that fails --strict
exit 1
```

No `plan.json` is written, so the event stream that should explain the refusal
does not exist either.

## 3. Impact

One bad suggestion from a model discards the deterministic skeleton that was
already computed. The user sees a raw F-01 diagnostic about a path, not a
statement about the suggestion that caused it, and cannot tell which model
output to fix.

F-04 4.2 says: "A rejection records a `plan.rejected` event. The user can see
what the model tried to do and why the layer stopped it." That contract does not
hold for this input.

## 4. Root cause

`core/spec/planning/suggest.go`, `applyNodeSuggestion`:

```go
if n.hasOutput(as.Name) { ... reject ... }
```

`hasOutput` walks `n.Outputs` only. The check has no view of other nodes.

`dedupeOutputPaths` runs inside `Skeleton`, before suggestions arrive, so
suggested outputs never pass through it.

## 5. Fix

Check global uniqueness in `applyNodeSuggestion`:

```go
owner := p.outputOwner(name)
if owner != "" {
	p.reject(n.ID, "artifact_exists",
		"node %q cannot add artifact %q: node %q already produces it",
		n.ID, name, owner)
	continue
}
```

Add `outputOwner(name string) string` to `Plan`, walking every node.

## 6. Test to add

A unit test: suggest an artifact name that another node produces; assert one
`plan.rejected` event with reason `artifact_exists`, assert the plan still
renders and still passes `Check`, and assert the suggested artifact is absent.

## 7. Acceptance criteria

- [x] A duplicate artifact suggestion is rejected with a `plan.rejected` event <!-- verify: go test ./core/spec/planning -run TestSuggestedArtifactRejectedAcrossNodes -->
- [x] The plan is still written after the rejection <!-- verify: go test ./core/spec/planning -run TestSuggestedArtifactRejectedAcrossNodes -->
- [x] The event names the node that already produces the artifact <!-- verify: go test ./core/spec/planning -run TestSuggestedArtifactRejectedAcrossNodes -->
