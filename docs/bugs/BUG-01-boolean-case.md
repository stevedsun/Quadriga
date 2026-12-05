---
id: BUG-01
kind: bug
status: fixed
severity: high
area: core/spec
found_in: 9400c5e
verify: go test ./core/spec -run 'TestBooleanDecoding|TestCounterexamplesAreRejected/ce-2[12]'
---
# BUG-01 Boolean Values Are Case-Sensitive

## 1. Summary

`required: True` (capital T) and `required: TRUE` are accepted by the YAML
library as booleans, then compared against the literal string `"true"`. They
decode as `false` without any diagnostic.

## 2. Reproduction

```yaml
apiVersion: quadriga/v1
kind: Workflow
metadata: {name: t}
agents:
  - id: w
graph:
  - id: a
    agent: w
    out:
      main:   {path: artifacts/main.json, required: true}
      report: {path: artifacts/report.md, required: True}
```

```
$ quad validate
quadriga.yaml: valid (0 errors, 0 warnings)   # exit 0
```

The same file with `required: TRUE` behaves identically. Change `report` to the
only output of its node and the validator reports `L2.out.no-required`, a
message that points at the missing `required: true` even though the line
contains one.

## 3. Impact

The artifact is silently downgraded to optional. F-06 treats `required: true` as
the condition that a node cannot reach `completed` without the artifact. A spec
that looks complete passes validation, then a run accepts a node that produced
nothing.

This is the worst failure shape in the product: no error, no warning, and a
weaker contract than the author wrote.

The same code path handles `inputs[].optional`, so `optional: True` silently
means "required".

## 4. Root cause

`core/spec/load.go:239-249`

```go
func (l *loader) boolean(field string, n *yaml.Node) (bool, bool) {
	if l.alias(n, field) { return false, false }
	if n.Kind != yaml.ScalarNode || n.Tag != "!!bool" {
		l.err("L1.field.type", n, field, "expected a boolean (true/false), got %s", nodeKindName(n))
		return false, false
	}
	l.record(field, n)
	return n.Value == "true", true   // <- assumes lowercase
}
```

yaml.v3 assigns the `!!bool` tag to `true`, `True`, and `TRUE`. The doc comment
above the function claims only `true`/`false` are accepted, which is not what
the library does. The code therefore accepts a value it cannot interpret and
returns a wrong answer instead of an error.

## 5. Proposed fix

Decode the scalar instead of comparing strings:

```go
v, err := strconv.ParseBool(strings.ToLower(n.Value))
if err != nil {
	l.err("L1.field.type", n, field, "invalid boolean %q", n.Value)
	return false, false
}
```

Alternative: `var v bool; if err := n.Decode(&v); err != nil { ... }`. This uses
the same YAML resolver that produced the tag, so the two cannot disagree.

Correct the doc comment at the same time: `True` and `TRUE` are legal YAML
booleans and are accepted.

`required` is mandatory (F-01 §4.3). The parser therefore also needs a presence
check: an artifact with no `required` key is an `L1.field.required` error, not a
silent `false`. `l.pos` already distinguishes "absent" from "present with value
false".

## 6. Test to add

Extend the counterexample corpus with the failure shape that matters: two
outputs, one `required: true`, one `required: True`, asserting the spec is
rejected with `L1.field.type` on the capital-T line. Also add a table test over
`true`/`True`/`TRUE`/`false`/`False`/`FALSE` asserting the decoded value, and
one over `yes`/`no`/`1`/`"true"` asserting a type error.

## 7. Acceptance criteria

- [ ] `required: True` and `required: TRUE` decode as true
- [ ] `required: yes`, `required: 1`, and `required: "true"` are rejected with `L1.field.type`
- [ ] An artifact that omits `required` is rejected with `L1.field.required`
- [ ] A node with one valid and one capital-T required output is valid, and both are required
- [ ] The same behavior applies to `inputs[].optional`
