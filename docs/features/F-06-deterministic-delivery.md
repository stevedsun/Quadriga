---
id: F-06
kind: feature
status: draft
depends_on: [F-01]
milestone: v0
---
# F-06 Deterministic Delivery

## 1. Problem

LLM output is never deterministic. The only workable path to a deliverable result
is to keep uncertainty outside the acceptance step. Every artifact needs a
machine-judgeable contract, and it must pass before any handoff.

Without this layer, multi-agent orchestration only multiplies uncertainty by the
number of agents.

## 2. Goals

- Every node output has a path, a schema, and a validator
- Staged validation, with a model judge barred from being the only gate
- Content-addressed artifacts that are traceable, replayable, and comparable
- A mandatory handoff check. A failing artifact does not reach the next node.
- Measurable coverage, so users know which artifacts are not actually verified

## 3. Non-goals

- No guarantee that LLM output is reproducible
- No replacement for the business acceptance criteria. The framework executes them. It does not invent them.
- Not a data quality platform

## 4. Design

### 4.1 Artifact contract

```yaml
out:
  report:
    path: artifacts/report.md
    schema: schemas/report.json
    validator: ./checks/report.py
    required: true
```

Four constraints:

- `path` is relative to the run directory. Escaping it is forbidden.
- A missing artifact with `required: true` blocks the node from `completed`.
- With a `schema`, run structural validation. Without one, at least check existence and non-emptiness.
- `validator` is an external executable. The protocol is in 4.3.

Determinism belongs to the check, not to the artifact. The spec carries no
`nondeterministic` flag. An artifact that must stay stable across runs is
guarded by a snapshot-diff validator; an artifact that legitimately varies is
guarded by a schema or an invariant validator. The artifact contract states what
the object is. The validator states how it is judged. One decision, one place.

### 4.2 Validation levels

| Level | Content | Judge | Can be the only gate |
|---|---|---|---|
| L0 | Existence, non-emptiness, legal path, JSON parses | Runtime | Yes |
| L1 | Schema, compile pass, lint, snapshot diff | Deterministic tool | Yes |
| L2 | Unit tests, invariants (row count, fields, permissions, banned words) | Project test suite | Yes |
| L3 | Expression completeness, reasoning coherence, relevance to the request | Model judge | No |

L3 is a supplementary signal only. The rule: a node passes when L0 through L2
pass for every required artifact. L3 affects warnings and reports, never the gate.

### 4.3 Validator protocol

Invocation:

```
validator <artifact-path> --manifest <manifest.json>
```

- stdin: optional, carries artifact content (large files pass by path)
- stdout: JSON

```json
{
  "passed": false,
  "findings": [
    {"level": "error", "code": "MISSING_FIELD", "path": "$.rows[3].amount", "message": "amount is missing"},
    {"level": "warn",  "code": "SUSPICIOUS",    "path": "$.rows[9].date",   "message": "date precedes the contract start"}
  ],
  "meta": {"duration_ms": 120, "version": "1.2.0"}
}
```

- Exit codes: 0 passed, 1 failed, 2 execution error (treated as failed)
- Default timeout is 60s, configurable
- Output above 256KB is truncated with a warning
- A validator crash never counts as a pass

### 4.4 Handoff checks

These run after the upstream node completes and before the downstream node is
admitted:

1. Re-run the upstream validator once, to catch storage tampering
2. Schema compatibility: every field the downstream `in` declares resolves from the upstream `out`
3. Reference integrity: the path exists, is readable, and its size is within limits
4. Provenance record: write `(node, artifact, sha256)` into the downstream input list

Any failure sends the downstream node to rejected and waits for a host decision.

### 4.5 Storage and manifest

```
<run>/
  manifest.json
  events.jsonl
  artifacts/
    rows.json
  objects/            # content addressed, hard link or copy
    ab/cd/abcd...ef
```

The manifest records:

```json
{
  "run_id": "01J...",
  "spec_sha256": "...",
  "started_at": "...",
  "nodes": {
    "extract": {
      "status": "completed",
      "attempts": 1,
      "artifacts": [
        {"name": "rows", "path": "artifacts/rows.json", "sha256": "...", "validators": [{"passed": true}]}
      ],
      "inputs": [{"from": "s1", "sha256": "..."}]
    }
  },
  "budget": {"nodes_used": 3, "tokens_used": 412000}
}
```

Content addressing gives one identity to one artifact. Across runs and across
graphs, you can tell whether two artifacts are the same object. The memory
references in F-09 also depend on this hash.

### 4.6 Measuring coverage

`quad verify --coverage` prints:

| Metric | Meaning |
|---|---|
| Contract coverage | Share of required artifacts with a schema or validator |
| Strong validation coverage | Share with at least one L1 or L2 check |
| Human fallback rate | Share of nodes that rely on `human_check` alone |

A coverage value below the threshold raises a clear warning. This is the honest
part of the product. The framework must not pretend that unverified work is
verified.

### 4.7 Tamper resistance

- Validators and schemas are read-only for the executing agent (see F-11)
- Every run records the validator hash and version
- The storage layer writes artifacts once and never edits them. A rerun creates a new run directory.

## 5. Failure modes

- **A validator that is too loose**: it always passes, which is the same as no validator. Use mutation testing on samples to check that it works.
- **A validator that needs the network**: it fails offline. Require the validator to declare network needs, and check that at admission.
- **L3 treated as the only gate**: a model judge can be persuaded. Block L3-only configurations in code.
- **Inflated coverage**: an empty schema still counts as a schema. Require a schema to constrain at least one field type.
- **A validator runs arbitrary code**: it is user code by nature. Run it in the sandbox with the same permission scope as the agent.

## 6. Acceptance criteria

- [ ] Only nodes that pass L0 through L2 can reach completed (enforced by the state machine)
- [ ] A validator crash or timeout counts as a failure 100% of the time
- [ ] A tampered artifact is caught by the handoff check
- [ ] `verify --coverage` agrees with a manual audit
- [ ] One run directory can be packaged and handed over, and audited with no external dependency

## 7. Open questions

- How to compare versions of binary artifacts (images, PDFs)
- Whether to ship common validators (JSON schema, Markdown structure, Python syntax, diff threshold)
- The L1 snapshot diff threshold must be configurable. What should the default be?
