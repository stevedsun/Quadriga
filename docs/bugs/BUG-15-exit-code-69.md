---
id: BUG-15
kind: bug
status: fixed
severity: low
area: docs, cmd/quad
found_in: 9400c5e
feature: F-01
verify: go test ./cmd/quad -run TestExitCodesDocumented
---
# BUG-15 Exit Code 69 Is Missing from the Contract

## 1. Summary

`cmd/quad/main.go` defines `exitNotImplemented = 69` and eight stub commands
return it. The F-01 exit-code table lists 0 through 5 only.

## 2. Evidence

```
$ quad run; echo $?
quad run: not implemented yet; requires F-05 (orchestration runtime)
69

$ sed -n '114,123p' docs/features/F-01-spec-and-cli.md
| 0 | Success |
| 1 | The spec is invalid (L1 or L2) |
...
| 5 | Validation did not pass (a gate failed) |
```

## 3. Impact

A user or a CI script reading the contract does not know that 69 means "not
built yet" and treats it as an unknown failure. The binary's behavior is correct
and documented nowhere, which makes the contract incomplete rather than wrong.

## 4. Root cause

The stub mechanism was added after the table was written. 69 is the BSD
`EX_UNAVAILABLE` value, chosen to avoid colliding with the numbered contract,
and the choice was never recorded.

## 5. Fix

Add the row:

```
| 69 | The command requires a feature that has not landed (BSD EX_UNAVAILABLE) |
```

Also state in the section that the numbered range 0–5 is reserved for
spec and run outcomes, and that 64–78 are reserved for process-level codes.

## 6. Test

Add a test that reads `docs/features/F-01-spec-and-cli.md`, extracts the exit
codes from the table, and compares the set with the constants in
`cmd/quad/main.go`. This catches future drift in both directions without
duplicating the table by hand.

## 7. Acceptance criteria

- [ ] Every exit code the binary can return appears in the F-01 table
- [ ] The table is enforced by a test, not by review
- [ ] Adding a constant without documenting it fails CI
