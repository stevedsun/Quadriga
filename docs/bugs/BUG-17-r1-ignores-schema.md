---
id: BUG-17
kind: bug
status: fixed
severity: medium
area: core/spec/analysis
found_in: fd7dd96
feature: F-03
verify: go test ./core/spec/analysis -run TestR1ComparesArtifactSchema
---
# BUG-17 Rule R1 Ignores the Artifact Schema

## 1. Summary

R1 is documented as "adjacent steps have different artifact schemas". The
implementation compares only `type/format`. Two adjacent steps that both emit
JSON but with different schema files produce no boundary, although the artifact
contract changed.

## 2. Reproduction

Use the repository fixture `core/spec/intake/testdata/analyzable.yaml`: `s1`
emits `rows` (`json`, `schemas/rows.json`), `s2` emits `anomalies` (`json`,
`schemas/anomalies.json`).

```
$ quad analyze --file intake.yaml
boundaries:
  after s2  [R1]
  after s3  [R2]
```

There is no boundary after `s1`, although `s1` and `s2` declare different
schemas. R1 fires only later, where the contract changes from `json` to `md`.

The document is self-contradictory on this point: the rule table still says
"different artifact schemas", while the "deterministic readings" note added by
the same pull request says R1 compares `type/format`.

## 3. Impact

The most common contract change in a real process — same format, different
schema — is invisible to boundary extraction. F-04 builds its skeleton from
these candidates, so a missing boundary lets the planner merge two steps that
should stay apart, which is the failure R1 exists to prevent.

The contradiction also makes the verdict unarguable: a user reading the table
expects a boundary the tool does not report.

## 4. Root cause

`core/spec/analysis/boundaries.go`, `contractSet`:

```go
c := o.Type
if o.Format != "" {
	c += "/" + o.Format
}
m[c] = true
```

`intake.ArtifactDecl` carries `Schema`, and the field is never read here.

## 5. Fix

Include the schema in the contract key:

```go
c := o.Type
if o.Format != "" {
	c += "/" + o.Format
}
if o.Schema != "" {
	c += "@" + o.Schema
}
```

Update the F-03 rule table and the deterministic reading so they state the same
thing. If the narrower reading is intended, delete "schemas" from the table and
say why schema changes are not boundaries; do not leave the two statements side
by side.

## 6. Test to add

A unit test in `core/spec/analysis` with two adjacent steps, same `type` and
`format`, different `schema`: assert a boundary with rule R1. A second case with
identical schemas asserting no boundary, so the rule does not fire on every
pair.

## 7. Acceptance criteria

- [x] A schema change between adjacent steps produces an R1 boundary <!-- verify: go test ./core/spec/analysis -run TestR1ComparesArtifactSchema -->
- [x] Two steps with identical contracts produce no R1 boundary <!-- verify: go test ./core/spec/analysis -run TestR1ComparesArtifactSchema -->
- [x] The F-03 table and the deterministic readings describe the same rule <!-- verify: none -->

`verify: none` on the last criterion: the agreement of two prose statements is
a human judgment; the unit test proves the behavior both statements describe.
