---
id: BUG-16
kind: bug
status: fixed
severity: medium
area: cmd/quad
found_in: 9400c5e
feature: F-01
verify: go test ./cmd/quad -run 'TestUsageExitCodes|TestUsageVersusSpecInvalid'
---
# BUG-16 Usage Errors Reuse the "Spec Invalid" Exit Code

## 1. Summary

An unknown command, an unknown flag, and an unreadable file all return exit
code 1. The contract says 1 means "the spec is invalid".

## 2. Reproduction

```
$ quad bogus; echo $?
quad: unknown command "bogus"
1

$ quad validate --strict=true; echo $?
quad validate: unexpected argument "--strict=true"
1

$ quad validate --file missing.yaml; echo $?
quad: cannot read missing.yaml: ...
1
```

None of these is a spec validation failure. All three are indistinguishable from
a spec that failed L1 or L2.

## 3. Impact

A CI job that branches on the exit code cannot tell "the user typed the command
wrong" from "the workflow they wrote is broken". The first is a pipeline
configuration bug and should page differently from the second, which is the
user's own input.

The conflation also hides parser defects: `--strict=true` is rejected as an
unexpected argument because the flag parser strips only the exact suffix
`=true`, and the resulting exit code looks like a spec problem.

## 4. Root cause

`cmd/quad/main.go:27-62` returns `exitSpecInvalid` for argument-parsing failures.
`exitSpecInvalid` is the only non-zero, non-run code defined, so it became the
default error code.

## 5. Fix

Add a distinct constant and use it for command-line misuse:

```go
exitUsage = 64 // EX_USAGE: the command line is malformed
```

Return it from: unknown command, unknown flag, unexpected positional argument,
a flag with a missing or empty value, and an unreadable spec file.

This changes the public contract. Record it in the F-01 table (see BUG-15) and
note it as a breaking change for scripts that match on 1.

`--strict=false` should be accepted and mean "not strict" rather than rejected;
handle it in `parseCommandFlags` while touching this area.

## 6. Test

A table test over each misuse path asserting exit 64. Update
`TestInitThenValidate` and any other test that expects 1 for a usage error.
Keep the spec-invalid path at 1 and assert both codes in one test to make the
distinction explicit.

## 7. Acceptance criteria

- [ ] Every command-line misuse returns 64
- [ ] Every spec validation failure returns 1
- [ ] The F-01 table documents both
- [ ] `--strict=false` is accepted
