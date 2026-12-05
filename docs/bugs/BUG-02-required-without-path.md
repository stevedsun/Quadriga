---
id: BUG-02
kind: bug
status: fixed
severity: high
area: core/spec
found_in: 9400c5e
verify: go test ./core/spec -run 'TestOptionalOutputWithoutPathStaysValid|TestCounterexamplesAreRejected/ce-23'
---
# BUG-02 A Required Artifact May Omit Its Path

## 1. Summary

`checkOutputs` counts `required: true` as satisfying the node completion rule,
but never checks that the required artifact declares where it lands. A required
output with no `path` passes validation.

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
      r: {required: true}
```

```
$ quad validate
quadriga.yaml: valid (0 errors, 0 warnings)   # exit 0
```

## 3. Impact

F-06 gates completion on the artifact existing at a path and passing L0 checks.
With no path there is nothing to check, so the completion condition is
unsatisfiable or, worse, satisfied by whatever the adapter reports. The node
becomes "complete" on the strength of a declaration that names no object.

`explain` counts this output as one of `total_outputs`, so downstream reports
overstate what the spec actually delivers.

## 4. Root cause

`core/spec/l2.go:313-351`. The path checks iterate over `path`, `schema`, and
`validator`, and skip each one when empty:

```go
if pf.path == "" {
	continue
}
```

`hasRequired` is then set from `out.Required` alone. Emptiness is treated as
"not declared, fine" for a field that the contract requires.

## 5. Proposed fix

Inside the same loop, before the path-problem switch:

```go
if pf.label == "path" && pf.path == "" && out.Required {
	l.ferr("L2.out.path-required", subField,
		"artifact %q is required but declares no path; a required artifact must say where it lands", name)
}
```

Keep optional artifacts free to omit `path`. Also decide what an optional
artifact with a `validator` but no `path` means; today it is accepted and does
nothing.

## 6. Test to add

A fixture under `core/spec/testdata/counterexamples/` with one node whose only
output is `{required: true}`, expecting `L2.out.path-required` on the line that
declares the artifact. Add the positive case: an optional artifact without a
path stays valid.

## 7. Acceptance criteria

- [ ] `required: true` with no `path` is rejected, located at the artifact line
- [ ] `required: false` with no `path` remains valid
- [ ] An artifact with `schema` or `validator` but no `path` produces a warning
      (it cannot be validated without an object)
