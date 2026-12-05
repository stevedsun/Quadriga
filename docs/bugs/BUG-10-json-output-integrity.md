---
id: BUG-10
kind: bug
status: fixed
severity: medium
area: cmd/quad
found_in: 9400c5e
feature: F-01
verify: go test ./cmd/quad -run 'TestJSONFailureShape|TestWriteJSONWriteError'
---
# BUG-10 `--json` Can Emit Non-JSON Output

## 1. Summary

Two paths break the `--json` contract: an unreadable spec file prints plain
text, and the encoder error is discarded. A consumer that parses stdout receives
nothing or partial JSON with no signal that it failed.

## 2. Reproduction

```
$ quad validate --json --file missing.yaml
quad: cannot read missing.yaml: open missing.yaml: no such file or directory
$ echo $?
1
```

stdout is empty. A CI step doing `quad validate --json | jq .valid` fails with a
parser error instead of reporting an invalid spec.

## 3. Impact

The documented use of `--json` is a stable machine contract for CI. A failure
mode that produces no JSON is outside that contract and fails in a way that
looks like a tooling bug rather than a spec problem. The same applies to a write
error on stdout (a closed pipe): `writeJSON` ignores the error and still returns
the validity code.

## 4. Root cause

- `cmd/quad/validate.go:34-38`: the read-error branch returns before the output
  format is considered.
- `cmd/quad/output.go:47-53`: `_ = enc.Encode(...)` discards the error.

## 5. Fix

Define the JSON error shape once and use it on every early return when
`g.json` is set:

```json
{"valid": false, "spec": "missing.yaml", "errors": 1,
 "warnings": 0, "diagnostics": [],
 "error": "cannot read missing.yaml: no such file or directory"}
```

Keep the human message on stderr. In `writeJSON`, check the encoder error and
return a non-zero exit code; do not claim validity when the result could not be
written.

Add `Error string \`json:"error,omitempty"\`` to `validateJSON`.

## 6. Test

A CLI test that runs `run([]string{"validate", "--json", "--file", "missing"})`,
captures stdout, and asserts it parses as JSON with `valid: false` and a
non-empty `error`. A unit test that writes to a failing `io.Writer` and asserts
a non-zero exit code.

## 7. Acceptance criteria

- [ ] Every `--json` invocation writes valid JSON to stdout, including failures
- [ ] The `error` field is present only when a non-diagnostic failure occurred
- [ ] A write error returns a non-zero exit code
- [ ] Human mode output is unchanged
