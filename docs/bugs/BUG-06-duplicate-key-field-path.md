---
id: BUG-06
kind: bug
status: fixed
severity: low
area: core/spec
found_in: 9400c5e
feature: F-01
verify: go test ./core/spec -run 'TestCounterexamplesAreRejected/ce-25'
---
# BUG-06 A Top-Level Duplicate Key Has No Field Path

## 1. Summary

A duplicated key at the top level produces a diagnostic with an empty `field`.
The package comment states that every L1 and L2 diagnostic carries a field path.
The counterexample test asserts the same thing for its fixtures.

## 2. Reproduction

```yaml
apiVersion: quadriga/v1
kind: Workflow
kind: Workflow
metadata: {name: t}
graph: []
```

```
$ quad validate --json
{
  "code": "L1.field.duplicate-key",
  "field": "",
  "line": 3,
  "col": 1
}
```

Nested duplicates (`metadata.name` twice) do carry a path, so the behavior is
inconsistent between levels.

## 3. Impact

CI matchers and editor integrations key on `field`. An empty string makes the
diagnostic unaddressable. It also breaks the invariant the test suite enforces
for every other diagnostic, so adding this case as a fixture would fail the
existing test for the wrong reason.

## 4. Root cause

`core/spec/load.go`, the `mapping` helper. It builds the field path by joining
the parent path with the key. At the top level the parent path is `""`, so the
joined path is also `""`.

## 5. Fix

When the parent path is empty, use the key itself:

```go
loc := key
if field != "" {
	loc = FieldPath(field, key)
}
```

Apply the same rule to unknown-field errors at the top level, which currently
use the key as the path already. One helper for both keeps them consistent.

## 6. Test

Add a counterexample fixture with `kind:` written twice. Assert the diagnostic
code, the line, and a non-empty `field` equal to `kind`. This case also
exercises the test helper's own `Field != ""` invariant.

## 7. Acceptance criteria

- [ ] Top-level duplicate keys report the key as the field path
- [ ] Nested duplicate keys keep their dotted path
- [ ] Every diagnostic in the corpus has a non-empty `field`
- [ ] The existing counterexample invariant check passes unchanged
