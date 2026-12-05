---
id: BUG-04
kind: bug
status: fixed
severity: medium
area: core/spec
found_in: 9400c5e
verify: go test ./core/spec -run TestL2SkippedReported
---
# BUG-04 An L1 Error Hides Every L2 Finding

## 1. Summary

When L1 finds at least one error, L2 never runs and the output says nothing
about it. A user who fixes the L1 problem discovers the L2 problems only on the
next run.

## 2. Reproduction

A spec with one unknown top-level field and one dangling `needs` reference:

```yaml
apiVersion: quadriga/v1
kind: Workflow
metadata: {name: t}
agents: [{id: w}]
templat: x
graph:
  - id: a
    agent: w
    needs: [ghost]
    out: {r: {path: artifacts/r.md, required: true}}
```

```
$ quad validate
quadriga.yaml:8:1  error  L1.field.unknown  templat  unknown top-level field "templat"
quadriga.yaml: invalid (1 errors, 0 warnings)   # exit 1
```

`L2.needs.unknown` exists but is not reported. Remove the unknown field and it
appears.

## 3. Impact

Fixing one error at a time is the normal loop, and for a large spec it turns one
review pass into three or four. It also hides the more interesting class of
problem: semantic errors are the ones that change behavior, and they are the
ones postponed.

This is not a correctness defect in the same sense as BUG-01. It is a
diagnostics defect: the validator knows more than it says.

## 4. Root cause

`core/spec/load.go:59-66`

```go
l.parse(src)
if l.root != nil {
	l.walkDocument()
	if !HasErrors(l.diags) {
		l.validateSemantic()
	}
}
```

The guard is deliberate and correct in one respect: a document whose shape is
broken cannot be reasoned about semantically. The defect is that the output
never states the consequence.

## 5. Proposed fix

Two options, in order of preference:

**Option A (recommended): report that L2 did not run.** Add an informational
level that `--strict` does not promote, and emit one diagnostic:

```
L2.skipped  info  semantic checks did not run because L1 found errors
```

This requires a third `Level` value. Do not use `warning`: `--strict` promotes
warnings to errors, which would make every L1-broken spec exit 1 for a second
reason and confuse the count. A distinct level keeps the `--strict` contract
intact.

**Option B: run the L2 checks that survive a partial decode.** Reference
resolution, duplicate ids, and artifact-path uniqueness only need the decoded
values. Cycle detection needs complete edges and must not run. This reports more,
but risks noisy follow-on errors caused by an L1 failure, so it needs a real
test corpus before it is switched on.

Do A now. Evaluate B after the F-02 intake adds larger specs.

## 6. Test to add

A fixture with one L1 error and one L2 error. Assert that the L1 error is
reported, that an `L2.skipped` informational diagnostic is present, and that
`--strict` still exits 1 because of the L1 error alone (not because the
informational diagnostic was promoted).

## 7. Acceptance criteria

- [ ] A spec with an L1 error states that semantic checks did not run
- [ ] `--strict` does not promote the informational diagnostic
- [ ] The error and warning counts stay accurate
- [ ] Output remains byte-identical for the same input
