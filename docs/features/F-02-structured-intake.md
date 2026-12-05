---
id: F-02
kind: feature
status: implemented
depends_on: [F-01]
milestone: v1
---
# F-02 Structured Intake

## 1. Problem

Users know best how they do the work today. They know least about which steps a
machine can take over. A natural language description cannot close that gap.
A verbal process almost always omits artifact formats, acceptance criteria, and
permission boundaries. Boundary detection depends on exactly these three items.

Intake is the entry point to the framework. Its quality sets the ceiling for
every step after it.

## 2. Goals

- Define a process description format that is validatable, diffable, and refined in stages
- Let a user fill in a 5-step process from scratch in 10 minutes
- Report validation errors at the step and field level, with a suggestion
- Make the gap between "a human judges by experience" and "a machine needs a decidable condition" explicit
- Trace every analysis result back to a specific intake version

## 3. Non-goals

- No process mining (automatic recovery from run logs, see BACKLOG B-01)
- No BPMN-level modeling. It does not express org charts or approval chains.
- Not a runtime contract (see 4.6)

## 4. Design

### 4.1 File and commands

- Default file name is `intake.yaml`. Use `--file` to override.
- Stored apart from the spec, kept in version control, read-only at runtime

| Command | Purpose |
|---|---|
| `quad intake init` | Generate an annotated skeleton |
| `quad intake validate` | Three validation levels. Print the current refinement level and the gaps. |
| `quad intake show --tree` | Show steps, artifacts, and dependencies as a table |
| `quad intake diff <a> <b>` | Compare two versions and mark added or removed steps and artifacts |

### 4.2 Full format

```yaml
apiVersion: quadriga/v1
kind: Intake
metadata:
  name: price-audit
  owner: steve
  version: 3

context:                       # optional background for the analyzer
  domain: international freight pricing
  constraints: [no external network, at most 500 rows per run]
  known_failures: [source column names change every quarter]

steps:
  - id: s1
    title: Read the source sheet
    actor: tool                # human | tool | llm | external
    action: Read people, flights, and connections from Excel
    in:
      - {name: sheet, type: file, format: xlsx, required: true}
    out:
      - {name: rows, type: json, schema: schemas/rows.json, required: true}
    verify:
      kind: schema             # schema | test | manual | none
      ref: schemas/rows.json
    human_check: false
    permissions: [fs:read]
    tools: [python]
    context_cost: 12k
    duration: 5m
    notes: null
```

### 4.3 Field reference

| Field | Required | Description | Effect |
|---|---|---|---|
| `id` | Yes | `s1` form, unique within the process | Reference anchor |
| `title` | Yes | One-line summary | Candidate node name |
| `actor` | Yes | Who executes: human, tool, model, or external system | `human` becomes a human gate and is excluded from agent split |
| `action` | Yes | Starts with a verb, describes the concrete action | Basis for the responsibility text |
| `in` | Required at the analysis level | Inputs and their sources | Defines dependency edges |
| `out` | Required at the analysis level | Artifacts, formats, schemas | Defines boundaries and handoff contracts |
| `verify` | Required at the analysis level | How to tell this step was done correctly | Decides whether the step can be automated |
| `human_check` | No | Whether a human must check the result | A natural boundary, and not automatable |
| `permissions` | Required at the analysis level | Minimum permissions needed | A permission domain change is a boundary |
| `tools` | No | Tools used | A tool set difference is a boundary candidate |
| `context_cost` | No | Rough context consumption for the step | Decides whether one context window holds the step |
| `duration` | No | Rough duration, positive (`5m`, `90s`, `1h`) | Used for the critical path and parallelism estimate; zero or negative is rejected at L1 |

The four `actor` values decide how the step is handled later:

| actor | Destination |
|---|---|
| `human` | Human gate, excluded from agent split |
| `tool` | Deterministic node, calls an external command or script |
| `llm` | Agent node, needs a harness |
| `external` | External system, needs an adapter |

### 4.4 Three refinement levels

| Level | Requirements | What it enables |
|---|---|---|
| draft | `id` `title` `actor` `action` | A structural sketch only |
| analyzable | Plus `in` `out` `verify` `permissions` | F-03 scoring and boundary extraction |
| plannable | Plus `context_cost` `duration` and preferences | F-04 spec generation |

`quad intake validate` prints the current level and what the next level needs:

```
level: analyzable
blockers for plannable:
  - steps[3].context_cost: missing (needed for window split estimate)
  - steps[5].duration: missing (needed for critical path)
```

### 4.5 Validation rules

| Level | Checks | Handling |
|---|---|---|
| L1 structure | Required fields, types, enums, unique ids | Reject, and point to `steps[i].field` |
| L2 references | `in` traces back to an upstream `out` or a global `inputs` entry. The schema file exists and parses. | Reject |
| L3 analyzability | No cycles, every `out` has a type, `verify.kind` matches `actor` | Downgrade to draft and explain |

An example compatibility rule: `actor: llm` with `verify.kind: none` produces a
warning. The step has no way to prove completion, so add a schema or mark the
step as human. The validator does not reject it, but the D5 dimension in F-03
drops to zero.

### 4.6 Relationship to the runtime contract

Intake describes **how a human does the work today**. The handoff format between
agents lives in the node `out` of the spec and in the handoff checks of F-06.
The fields map to each other, but the constraints differ:

| intake field | Runtime counterpart | Conversion rule |
|---|---|---|
| `out` | Node `out` | Keep name and format. The schema must be executable. |
| `verify` | `validator` | `kind: none` or `manual` cannot enter the spec. Add a check or mark the node as human. |
| `permissions` | `policies` | A boundary signal only. Runtime permissions are intersected separately. |
| `human_check` | human gate | Becomes a blocking gate with a timeout policy |

The mapping happens in the F-04 skeleton stage. Treating intake as the runtime
contract causes two problems:

1. A human process permits judgment by experience. A machine run needs a decidable completion condition.
2. Intake has no agent boundaries yet. The two sides of a handoff exist only after analysis.

The full handoff contract has three parts: the artifact shape (schema), the
location and identity (path plus content hash), and the acceptance check
(validator plus handoff check). Intake contributes part of the first item only.

### 4.7 Authoring flow

The shortest path from zero:

1. Write `action` only, and list the steps (about 5 minutes for a 5-step process)
2. Add `out`: what each step produces, in which format. A step you cannot describe is usually exploratory, so mark it `actor: human` first.
3. Add `verify`: how to confirm the step was done correctly. If 30 seconds of thought gives nothing, write `manual`.
4. Add `permissions` and `tools`
5. Run `quad intake validate` and fill the gaps up to `analyzable`

Use **the most recent task you actually finished** as the source. Memory
simplifies a process systematically, and the steps it drops are often the ones
that most need automation.

### 4.8 Version and traceability

- Increment `metadata.version` by hand. Use git diff to review changes.
- Save large rewrites to a new file. Do not overwrite history.
- The analysis result records the intake `sha256`. `analysis.json` carries an
  `intake_digest` field, so you can always ask which input produced a verdict.

## 5. Failure modes

- **Fake intake**: every `verify` says `manual`, which hides the missing acceptance criteria. F-03 counts these steps in a "human fallback rate" and warns when the rate is too high.
- **Over-modeling**: the intake becomes BPMN and the field list grows until users stop filling it in. Keep the field table closed. A new field must prove which decision it affects.
- **Too fine-grained**: 20 or more steps create boundary noise. Above 15 steps, suggest merging neighbors.
- **Copying the template**: the example fields in `quad intake init` do not match the real business. Use placeholders only. Do not put fictional business content in the template.
- **Two sources of truth with the spec**: a user edits the spec by hand and the intake drifts. The spec records `intake_digest` and warns when the two disagree.

## 6. Acceptance criteria

- [ ] A 5-step process goes from zero to `analyzable` in 10 minutes or less (tested with 3 people) <!-- verify: none -->
- [x] All L1 and L2 errors point to `steps[i].field` <!-- verify: go test ./core/spec/intake -run 'TestErrorsPointToFieldPaths|TestL1Rejects|TestL2Rejects' -->
- [x] The three refinement levels and their blockers are reported correctly <!-- verify: go test ./core/spec/intake -run 'TestLevels|TestBlockersReportedAtFieldLevel|TestDraftBlockersListAnalysisFields' -->
- [x] Deterministic analysis is reproducible: the same `intake_digest` gives the same score <!-- verify: go test ./core/spec/intake -run 'TestValidationIsDeterministic|TestDigestTracksContent' -->
- [x] All four `actor` values have a defined destination in F-03 and F-04, with no missing branch <!-- verify: go test ./core/spec/intake -run TestAllActorsHaveDestinations -->
- [x] After an intake change, the matching version is recoverable from the digest in `analysis.json` <!-- verify: go test ./core/spec/intake -run 'TestReportCarriesDigestForTraceability|TestDigestTracksContent' -->

## 7. Open questions

- Whether to ship domain template packs (one skeleton each for freight, audit, and content production)
- Whether to nest sub-processes (`steps[].steps`). Today we flatten with a name prefix.
- User estimates of `context_cost` vary widely. Should a tokenizer measure sample files instead?
