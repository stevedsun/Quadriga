---
id: BUG-26
kind: bug
status: fixed
severity: low
area: cmd/quad
found_in: fdfcf5f
feature: F-04
verify: go test ./cmd/quad -run 'TestFlagSwallowsFlag|TestPlanFlagValueIsFlag'
---
# BUG-26 A Flag Can Swallow the Next Flag as Its Value

## 1. Summary

`parsePlanFlags` treats the next argument as a value flag's value without
checking whether it starts with `--`. `quad plan --out --force` writes the plan
into a directory literally named `--force`, and `--force` is never set.

## 2. Reproduction

```
$ quad plan --file plannable.yaml --out --force
exit 0
wrote --force/workflow.yaml, --force/rationale.md, --force/analysis.json, --force/plan.json
next: quad validate --strict --file --force/workflow.yaml
```

The directory `--force` exists. The printed next command cannot run: `--file`
receives `--force` as its value.

## 3. Impact

The user believes the run was forced. It was not: a merge that needs `--force`
still fails, or the plan silently takes the default path. The leftover
directory is confusing and easy to miss under a project root.

The printed next step is broken, which is the exact moment a user is meant to
run it.

## 4. Root cause

`cmd/quad/plan.go`, `parsePlanFlags`:

```go
if !hasValue {
	if i+1 >= len(args) { ... }
	i++
	value = args[i]
}
```

No check that `value` is not itself a flag.

## 5. Fix

```go
if strings.HasPrefix(value, "--") {
	return pf, nil, fmt.Errorf("--%s needs a value, got the flag %s", name, value)
}
```

Apply the same guard to the other command-specific parsers, and to the global
flag parser if it shares the pattern.

## 6. Test to add

A unit test: `parsePlanFlags(["--out", "--force"])` returns an error. A command
test asserting exit 64 and that no directory named `--force` is created.

## 7. Acceptance criteria

- [x] A flag token is never accepted as a value <!-- verify: go test ./cmd/quad -run 'TestFlagSwallowsFlag|TestPlanFlagValueIsFlag' -->
- [x] The error names both the flag and the token <!-- verify: go test ./cmd/quad -run TestFlagSwallowsFlag -->
- [x] No directory is created on that input <!-- verify: go test ./cmd/quad -run TestPlanFlagValueIsFlag -->
