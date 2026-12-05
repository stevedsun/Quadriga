---
id: BUG-13
kind: bug
status: fixed
severity: low
area: CI
found_in: 9400c5e
feature: F-01
verify: go test ./internal/repocheck -run TestCIRunsRaceAndFormat
---
# BUG-13 CI Does Not Run the Race Detector or gofmt

## 1. Summary

The workflow runs `go vet` and `go test` on three platforms. It does not check
formatting and does not enable the race detector.

## 2. Evidence

`.github/workflows/ci.yml`:

```yaml
- run: go vet ./...
- run: go test ./...
```

A file that is not `gofmt`-clean passes CI. A data race in a concurrent test
passes CI.

## 3. Impact

Formatting drift accumulates silently until someone runs `gofmt -w` and produces
a large unrelated diff. The race detector matters more than it looks today:
F-05 introduces a scheduler with concurrent writers to the event stream, and the
first place a race will be caught should not be production.

Cost is low: the current suite runs in under a second, so `-race` adds little.

## 4. Root cause

The workflow was written for build correctness only. No lint or formatting gate
was included.

## 5. Fix

```yaml
- run: test -z "$(gofmt -l .)" || (gofmt -l .; exit 1)
- run: go vet ./...
- run: go test -race ./...
```

`gofmt -l` prints the offending files, so the failure message is actionable.
Keep the check before `vet` so formatting noise does not hide real findings.

Add `staticcheck` when BUG-11 lands; `go vet` does not catch write-only
variables.

## 6. Test

Local verification: introduce a deliberately misformatted file and confirm the
step fails; run `go test -race ./...` and confirm it passes on a clean tree.

## 7. Acceptance criteria

- [ ] CI fails on a non-`gofmt` file
- [ ] CI runs tests with `-race` on all three platforms
- [ ] The steps run in a fixed order: format, vet, test
- [ ] Total CI time stays under five minutes
