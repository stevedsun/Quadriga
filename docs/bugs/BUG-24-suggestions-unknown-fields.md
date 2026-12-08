---
id: BUG-24
kind: bug
status: fixed
severity: medium
area: cmd/quad
found_in: fdfcf5f
feature: F-04
verify: go test ./cmd/quad -run 'TestPlanSuggestionsUnknownField|TestPlanSuggestionsAndOverrides'
---
# BUG-24 Unknown Fields in the Suggestions File Are Silently Ignored

## 1. Summary

The stage ② file is decoded with `json.Unmarshal`, which ignores unknown
fields. A typo in a field name drops the whole intention without a warning, an
event, or a non-zero exit code. Every other document in the project decodes
with closed fields and fails loudly.

## 2. Reproduction

```json
{"nodes": [{"node": "s1", "permisions": ["net"], "responsibilities": "x"}]}
```

```
$ quad plan --file plannable.yaml --out out-typo --suggestions sug-typo.json
exit 0
plan.json: s1 permissions = null, events = 0
```

The permissions were silently dropped. Compare `ParseOverrides`, which sets
`KnownFields(true)` and rejects a misspelled key.

## 3. Impact

Stage ② output comes from a model, the component most likely to emit a
near-miss field name. The planner then reports success while quietly ignoring
what the model said. A reviewer reading `plan.json` cannot tell whether the
model omitted the field or the planner threw it away.

This also removes the only feedback loop a model author has: a rejected field
would at least surface in `plan.rejected`.

## 4. Root cause

`cmd/quad/plan.go`, `readSuggestions`:

```go
var s planning.Suggestions
if err := json.Unmarshal(data, &s); err != nil { ... }
```

`json.Unmarshal` has no strict mode. The fix must not reuse `Unmarshal`.

## 5. Fix

```go
dec := json.NewDecoder(bytes.NewReader(data))
dec.DisallowUnknownFields()
if err := dec.Decode(&s); err != nil {
	return nil, fmt.Errorf("suggestions: %v", err)
}
```

A strict decode is a usage problem, so keep the existing exit code 64 for it.

## 6. Test to add

A command test with a misspelled field: assert exit 64 and a message naming the
unknown field, and assert no output directory is created.

## 7. Acceptance criteria

- [x] An unknown field in the suggestions file is an error <!-- verify: go test ./cmd/quad -run TestPlanSuggestionsUnknownField -->
- [x] The error names the offending field <!-- verify: go test ./cmd/quad -run TestPlanSuggestionsUnknownField -->
- [x] A valid file still decodes <!-- verify: go test ./cmd/quad -run TestPlanSuggestionsAndOverrides -->
