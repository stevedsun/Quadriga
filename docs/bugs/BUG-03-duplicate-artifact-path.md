---
id: BUG-03
kind: bug
status: fixed
severity: high
area: core/spec
found_in: 9400c5e
verify: go test ./core/spec -run 'TestDuplicateArtifactPathNormalization|TestTwoArtifactsOnePath|TestCounterexamplesAreRejected/ce-24'
---
# BUG-03 Two Nodes May Declare the Same Artifact Path

## 1. Summary

Artifact paths are checked for legality (relative, no `..`, no backslashes) but
not for uniqueness. Two nodes, or two artifacts of one node, may declare the
same path. Validation passes.

## 2. Reproduction

```yaml
apiVersion: quadriga/v1
kind: Workflow
metadata: {name: t}
agents:
  - id: w
graph:
  - id: a
    agent: w
    out:
      r: {path: artifacts/r.md, required: true}
  - id: b
    agent: w
    needs: [a]
    in: {x: $nodes.a.out.r}
    out:
      r: {path: artifacts/r.md, required: true}
```

```
$ quad validate
quadriga.yaml: valid (0 errors, 0 warnings)   # exit 0
```

## 3. Impact

F-06 stores artifacts inside one run directory. Two producers writing one path
means the second silently overwrites the first, or the handoff check compares
the downstream input against the wrong content. The digest recorded for node `a`
no longer describes the file on disk.

The damage is invisible at validation time and appears only as a confusing
validation failure or a wrong result much later, in a run that looked correct.

## 4. Root cause

`core/spec/l2.go:313-351` walks each node independently and never builds a
path → producer index. `validateSemantic` has no cross-node artifact check at
all.

## 5. Proposed fix

Add a check to `validateSemantic`, after `checkOutputs`:

```go
func (l *loader) checkArtifactPaths() {
	owner := map[string]string{} // normalized path -> "graph[i].out.<name>"
	for i, n := range l.wf.Graph {
		for _, name := range sortedOuts(n.Out) {
			p := n.Out[name].Path
			if p == "" {
				continue
			}
			key := path.Clean(p)
			where := fmt.Sprintf("graph[%d].out.%s.path", i, name)
			if prev, dup := owner[key]; dup {
				l.ferr("L2.out.duplicate-path", where,
					"artifact path %q is already produced by %s; every artifact needs its own path", p, prev)
				continue
			}
			owner[key] = where
		}
	}
}
```

`path.Clean` collapses `artifacts//r.md` and `artifacts/./r.md`, which would
otherwise slip past an exact comparison. Keep the reported path as written.

Decision recorded in F-01 §4.3: compare case-insensitively. macOS and Windows
file systems are case-insensitive by default, so folding case makes the verdict
the same everywhere. The cost is stricter behavior on Linux: two paths that
would be distinct there are rejected. That is the intended trade. F-01 already
requires one spec to validate identically on every platform.

## 6. Test to add

A counterexample fixture with two nodes writing the same path, expecting
`L2.out.duplicate-path` on the second declaration. A second fixture with one
node declaring two artifacts at the same path. A unit test for the normalizing
cases: `a/./b`, `a//b`, and `a/b/`.

## 7. Acceptance criteria

- [ ] Two producers for one path are rejected, located at the second declaration
- [ ] Two artifacts in one node at one path are rejected
- [ ] Equivalent spellings of one path collide
- [ ] Distinct paths under the same directory remain valid
