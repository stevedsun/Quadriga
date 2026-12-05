---
id: BUG-09
kind: bug
status: fixed
severity: low
area: core/spec
found_in: 9400c5e
feature: F-01
verify: go test ./core/spec -run 'TestInKeyHyphenAccepted|TestCounterexamplesAreRejected/ce-2[68]'
---
# BUG-09 `in` Argument Names Are Not Constrained

## 1. Summary

Artifact names, node ids, and agent ids are checked against `IDPattern`. The
argument names in a node's `in` mapping are not. A name containing a dot makes
the diagnostic field path ambiguous.

## 2. Reproduction

```yaml
graph:
  - id: a
    agent: w
    out: {r: {path: artifacts/r.md, required: true}}
  - id: b
    agent: w
    needs: [a]
    in: {"a.b": $nodes.a.out.missing}
    out: {s: {path: artifacts/s.md, required: true}}
```

```
$ quad validate --json
{"code": "L2.ref.out-unknown", "field": "graph[1].in.a.b"}
```

The field path reads as `in` → `a` → `b`, which is not the structure. The same
path would be produced by an argument named `a` whose value is a mapping.

## 3. Impact

Anything that addresses a diagnostic by field path (CI matchers, editor
integrations, a future `--explain-fix` mode) cannot tell argument `a.b` from a
nested object. Two different specs can emit the same field path.

Dots are also the reference separator, so a dotted argument name invites a
second class of confusion in tooling even when validation is correct.

## 4. Root cause

`core/spec/l1.go` (`walkGraph`) reads `in` with `l.strMap`, which collects keys
and values as strings and discards the key's `*yaml.Node`. There is no place to
report a bad key, and no pattern check is applied.

## 5. Fix

Add a map reader that yields the key node:

```go
func (l *loader) refMap(field string, n *yaml.Node) map[string]string
```

For each key: reject it with `L1.field.pattern` when it does not match
`IDPattern`; also reject duplicate keys. Store the value as today.

## 6. Test

A counterexample fixture with `in: {"a.b": $nodes.a.out.r}`, expecting
`L1.field.pattern` located on the key. A second fixture with `in: {a: .., a: ..}`
expecting `L1.field.duplicate-key`. A positive fixture with a hyphenated
argument name (`raw-rows`) staying valid.

## 7. Acceptance criteria

- [ ] `in` keys must match `IDPattern`
- [ ] A bad key is reported on the key's own line
- [ ] Duplicate `in` keys are rejected
- [ ] Every existing valid fixture still passes
