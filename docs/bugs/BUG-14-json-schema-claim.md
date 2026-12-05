---
id: BUG-14
kind: bug
status: fixed
severity: low
area: docs
found_in: 9400c5e
feature: F-01
verify: go test ./internal/repocheck -run TestDocsDoNotClaimJSONSchema
---
# BUG-14 F-01 Claims L1 Uses a JSON Schema

## 1. Summary

`docs/features/F-01-spec-and-cli.md` §4.4 describes L1 as "JSON Schema, required
fields, enums, patterns". No JSON Schema exists in the repository. L1 is a
hand-written walker over `yaml.Node`.

## 2. Evidence

```
$ grep -n "JSON Schema" docs/features/F-01-spec-and-cli.md
87:| L1 syntax | JSON Schema, required fields, enums, patterns | ...

$ find . -name "*.json" -not -path "./.git/*"
(no schema file)
```

## 3. Impact

A reader implementing against the document looks for a schema file, or assumes
the rules are declarative and machine-readable. They are not. The document is
the entry point to the feature, so this misleads on the first read.

It also raises a false expectation: that the validation rules can be reused by
an editor or another implementation, which a hand-written walker cannot offer.

## 4. Root cause

The table was written before implementation, when a schema was one option. The
implementation chose a walker, and the table was not updated.

## 5. Fix

Replace the cell with an accurate description:

```
| L1 syntax | Hand-written structural check: required fields, types, enums, patterns, unknown and duplicate keys | ...
```

Do not add a JSON Schema file now. It would be a second source of truth for the
same rules, and this project's stated rule is one source per decision. If editor
support is wanted later, generate the schema from the Go types and mark the file
as derived and unmaintained by hand.

## 6. Test

No code test. Add a documentation check to CI: `grep -q "JSON Schema"
docs/features/F-01-spec-and-cli.md` must fail, or simply keep the wording
review-owned.

## 7. Acceptance criteria

- [ ] The L1 row describes what the code does
- [ ] No document claims a schema file exists
- [ ] If a schema is added later, it is generated from the Go types and marked
      as derived
