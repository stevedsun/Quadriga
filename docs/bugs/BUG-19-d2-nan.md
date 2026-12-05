---
id: BUG-19
kind: bug
status: fixed
severity: low
area: core/spec/analysis
found_in: fd7dd96
feature: F-03
verify: go test ./core/spec/analysis ./core/spec/intake -run 'TestD2ZeroDurationsFallBackToStepCount|TestL1Rejects'
---
# BUG-19 D2 Reports NaN When Every Duration Is Zero

## 1. Summary

D2 divides total work by the critical path without checking that the critical
path is positive. An intake where every step declares `duration: 0s` produces
`NaN` in the evidence printed to the user.

## 2. Reproduction

Two steps, both `duration: 0s`, both with a schema validator:

```
$ quad analyze --file intake.yaml --json
"dimensions": [
  ...
  {"key": "D2", "score": 0,
   "evidence": ["work 0s / critical path 0s = NaN (duration estimate)"]}
]
```

The step-count fallback does not apply, because `0s` parses as a valid
duration. `NaN` comparisons are all false, so the band function returns 0 by
accident rather than by rule.

## 3. Impact

User-facing evidence contains a value that is not a number. A user cannot tell
whether D2 is 0 because the process is sequential or because the analyzer could
not compute the ratio.

The score itself happens to be right here (no parallelism), so the verdict is
not wrong today. The defect is that the reason is unreadable, and the guard was
never written: any future change that makes `NaN` compare true changes the
score silently.

## 4. Root cause

`core/spec/analysis/score.go`, `parallelism`:

```go
p.work = total
p.crit = longestPath(in, func(i int) float64 { return w[i] })
p.ratio = total / p.crit
```

No guard for `p.crit == 0`.

Intake validation accepts `duration: 0s`; F-02 describes the field as a rough
duration and never requires it to be positive.

## 5. Fix

Guard the ratio and name the reason:

```go
if p.crit <= 0 {
	// fall back to the structural estimate, same as a missing duration
	p.byCount = true
	p.work = float64(n)
	p.crit = longestPath(in, func(int) float64 { return 1 })
	p.ratio = p.work / p.crit
}
```

The better root fix is to reject a non-positive `duration` in intake
validation, since a zero duration is a meaningless estimate and the same value
also feeds the critical path. Do both: validation stops new files, the guard
handles files already written.

The rejection landed in L1, next to the existing duration format check, not
in L2 as first proposed: L2 resolves references, and a meaningless value is a
malformed value — the same check that rejects `5 minuten` rejects `0s`.

## 6. Test to add

A unit test with every duration at `0s`: assert the evidence names the
step-count estimate, contains no `NaN`, and the score matches the all-equal
durations case. An intake test asserting `duration: 0s` is rejected at L2 with
a field path, if that direction is chosen.

## 7. Acceptance criteria

- [x] No evidence string can contain `NaN` <!-- verify: go test ./core/spec/analysis -run TestD2ZeroDurationsFallBackToStepCount -->
- [x] A zero critical path falls back to the step-count estimate or is rejected <!-- verify: go test ./core/spec/analysis ./core/spec/intake -run 'TestD2ZeroDurationsFallBackToStepCount|TestL1Rejects' -->
- [x] The D2 score for all-zero durations equals the score for any other uniform
      duration set <!-- verify: go test ./core/spec/analysis -run TestD2ZeroDurationsFallBackToStepCount -->
