---
id: BUG-05
kind: bug
status: fixed
severity: low
area: core/spec
found_in: 9400c5e
feature: F-01
verify: go test ./core/spec -run TestAnalyzeWallLimitMS
---
# BUG-05 `explain --json` Omits the Wall-Clock Limit

## 1. Summary

`BudgetReport` records whether a wall-clock limit is declared, but not its
value. The human output prints `60m`; the JSON output prints only
`"wall_declared": true`.

## 2. Reproduction

With `budget: {wall: 60m}` in the spec:

```
$ quad explain --json
{
  ...
  "budget": {
    "nodes_declared": true,
    "nodes_limit": 8,
    "nodes_used": 2,
    "tokens_declared": true,
    "tokens_limit": 2000000,
    "wall_declared": true,
    "tool_calls_declared": true,
    "tool_calls_limit": 2000
  }
}
```

There is no key holding `60m` or its equivalent.

## 3. Impact

A CI check or a report generator cannot read the declared wall limit from the
machine output. It has to parse `spec.yaml` again, which defeats the point of
`--json`. Three of the four budget dimensions are readable; one is not.

## 4. Root cause

`core/spec/analyze.go:23-32`. `BudgetReport` has `WallDeclared bool` and no
value field. `cmd/quad/explain.go:68-72` prints `wf.Budget.Wall` directly,
bypassing the report.

## 5. Fix

Add the value to the report:

```go
WallLimitMS int64 `json:"wall_limit_ms"`
```

Set it in `Analyze` from `wf.Budget.Wall.Milliseconds()`. Do not use
`time.Duration` in the struct: `encoding/json` marshals it as an integer count
of nanoseconds, which reads as a meaningless large number. Milliseconds are
lossless for spec-sized values.

## 6. Test

Load the valid fixture, call `Analyze`, marshal the result, and assert
`budget.wall_limit_ms` equals `3600000` for `wall: 60m`. Add a case with no wall
limit declared, asserting the field is `0` and `wall_declared` is `false`.

## 7. Acceptance criteria

- [ ] `explain --json` reports the declared wall limit in milliseconds
- [ ] The value matches the human output for the same spec
- [ ] An undeclared limit reports `0` with `wall_declared: false`
- [ ] The JSON key set is stable and documented in F-01 §4.5
