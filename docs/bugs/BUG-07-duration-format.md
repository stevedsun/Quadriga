---
id: BUG-07
kind: bug
status: fixed
severity: low
area: cmd/quad
found_in: 9400c5e
feature: F-01
verify: go test ./cmd/quad -run TestFormatDuration
---
# BUG-07 `formatDuration` Drops Seconds

## 1. Summary

Durations of 60 seconds or more lose their seconds part. The function comment
claims `90s` renders as `90s`; it renders as `1m`.

## 2. Reproduction

```yaml
budget: {wall: 90s}
```

```
$ quad explain
  wall:       limit 1m, enforced at admission (F-05)
```

`1h30m15s` renders as `1h30m`.

## 3. Impact

The tool reports a limit that is not the one in the spec. It is a display-only
defect, but this output is the one a user checks before running a job, and a
truncated wall limit reads as a smaller budget than declared.

## 4. Root cause

`cmd/quad/explain.go:89-102`. The switch has no branch that includes seconds
together with hours or minutes. Any value with a non-zero seconds remainder
silently loses it.

## 5. Fix

```go
case h > 0 && m > 0 && s > 0: return fmt.Sprintf("%dh%dm%ds", h, m, s)
case h > 0 && m > 0:          return fmt.Sprintf("%dh%dm", h, m)
case h > 0:                   return fmt.Sprintf("%dh", h)
case m > 0 && s > 0:          return fmt.Sprintf("%dm%ds", m, s)
case m > 0:                   return fmt.Sprintf("%dm", m)
default:                      return fmt.Sprintf("%ds", s)
```

`time.Duration.String()` already does the right thing (`1h30m15s`, `1m30s`).
Use it unless the output needs to differ from Go's format.

## 6. Test

A table test: `45s -> 45s`, `90s -> 1m30s`, `1h -> 1h`, `90m -> 1h30m`,
`1h30m15s -> 1h30m15s`, `30m -> 30m`.

## 7. Acceptance criteria

- [ ] No rendered duration is shorter than the value it represents
- [ ] The comment above the function matches the implementation
- [ ] `explain` output for the valid fixture is unchanged (`60m -> 1h`)
