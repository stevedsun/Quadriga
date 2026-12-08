---
id: BUG-25
kind: bug
status: fixed
severity: medium
area: docs/features
found_in: fdfcf5f
feature: F-04
verify: go test ./internal/repocheck -run TestMergeVetoClaimRemoved
---
# BUG-25 The Document Says a Merge Re-Runs the F-03 Vetoes; Nothing Does

## 1. Summary

F-04 states twice that a merge re-runs the F-03 hard vetoes. The planning
package never calls `analysis.Veto` or `analysis.Analyze`. A merge is checked
for R2/R6 boundaries and artifacts only.

## 2. Reproduction

```
$ grep -rn "Veto" core/spec/planning cmd/quad/plan.go
core/spec/planning/planning.go:157:  // ... merge vetoes (R2, R6) ...
$ grep -n "veto" docs/features/F-04-harness-planning.md
102: Merging also re-runs the F-03 veto rules; both nodes must survive them ...
142: A merge re-runs F-01 validation and the F-03 hard vetoes.
```

The only analysis calls in the package are `analysis.ParseCost` and
`analysis.WindowBudget`. `quad plan` calls `analysis.Analyze` once, before
suggestions and overrides, and never again.

## 3. Impact

A reviewer who trusts the document believes a merged node has passed the same
two vetoes the analyzer applies to an intake. It has not. A merge can put a
node in the plan that the veto would have refused, and nothing in the output
says the check did not run.

This is the failure mode the feature document itself names: a promise that
reads like a guard, with no code behind it.

## 4. Root cause

No implementation. The sentence arrived with the same pull request that
implements the rest of F-04.

## 5. Fix

Either implement it or remove the claim, and say which in the pull request.

Implementation: build the merged intake view (the steps of `a` and `b`), call
`analysis.Analyze` on it, and reject with `plan.rejected` reason
`merge_fails_veto` when `Veto` fires.

Removal: delete both sentences and state that merges are checked for structural
constraints only, because the veto is defined on a whole intake.

A silent third option — leaving the sentence and the code as they are — is what
this bug exists to stop.

## 6. Test to add

If implemented: a merge whose merged steps trip `D5 = 0 and D1 < 2` is rejected
with an event. If removed: no test, but the document must not contain the word
`veto` outside the R2/R6 paragraph.

## 7. Acceptance criteria

- [x] The document and the code describe the same set of merge checks <!-- verify: go test ./internal/repocheck -run TestMergeVetoClaimRemoved -->
- [x] No sentence claims a check that does not run <!-- verify: go test ./internal/repocheck -run TestMergeVetoClaimRemoved -->
