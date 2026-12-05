---
id: BUG-08
kind: bug
status: fixed
severity: low
area: cmd/quad
found_in: 9400c5e
feature: F-01
verify: go test ./cmd/quad -run TestEmptyFlagValues
---
# BUG-08 An Empty `--file=` Produces an Unreadable Error

## 1. Summary

`--file=` with no value sets the file name to the empty string. The next step
tries to read a file with no name and prints an OS error that does not mention
the flag.

## 2. Reproduction

```
$ quad validate --file=
quad: cannot read : open : no such file or directory
```

Same for `--run-dir=`.

## 3. Impact

The message names neither the flag nor the mistake. A user copying a command
from a script with an unset variable sees a path-less OS error and has to guess.
The flag parser already rejects a missing value (`--file` at the end of the
line), so this is an inconsistency, not a missing feature.

## 4. Root cause

`cmd/quad/flags.go:33-36`. The `--file=` branch takes `strings.TrimPrefix` and
accepts the result without checking it for emptiness. Only the space-separated
form checks for a following argument.

## 5. Fix

After extracting the value, reject the empty case:

```go
if value == "" {
	return g, nil, fmt.Errorf("%s needs a value", a)
}
```

Use the flag name as written (`--file` or `--run-dir`) so the message points at
the exact token.

## 6. Test

A table test over `--file=`, `--run-dir=`, `--file` at end of args, and
`--file ""`. Assert the error text names the flag, and that the process exit
code is the usage code once BUG-16 lands (today it is 1).

## 7. Acceptance criteria

- [ ] `--file=` and `--run-dir=` fail with a message naming the flag
- [ ] The error is printed before any file system access
- [ ] The space-separated and `=`-joined forms behave identically
