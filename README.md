# Quadriga

A harness of harnesses. Quadriga treats each `(model, harness)` pair as a
composable unit and orchestrates, validates, and traces them through artifact
contracts.

The design lives in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and
[docs/features/](docs/features/README.md). The documents are the decisions;
this code is their implementation.

## Status

| Feature | Status |
|---|---|
| F-01 Declarative Spec and CLI | Implemented |
| F-02 Structured Intake | Implemented |
| F-03 … F-11 | Design documents only |

`quad` currently understands one spec version (`quadriga/v1`) and runs the
commands that do not need the later features: `init`, `validate`, `explain`,
`migrate`, and the `intake` group (`init`, `validate`, `show`, `diff`). The
rest of the command surface (`run`, `analyze`, `plan`, …) exists as
placeholders that exit 69 and name their owning feature.

## Build and test

```sh
go build ./...
go test ./...
go build -o quad ./cmd/quad
```

## Layout

```
cmd/quad/            CLI entry point, thin shell
core/spec/           spec schema, L1/L2 validation, static analysis, diagnostics
core/spec/intake/    intake schema, three validation levels, refinement levels,
                     digest, diff (F-02, contract-tested)
docs/                architecture and feature design documents
```

## The spec

One YAML file describes the whole orchestration:

```yaml
apiVersion: quadriga/v1
kind: Workflow
metadata:
  name: example-workflow

agents:
  - id: worker
graph:
  - id: produce
    agent: worker
    out:
      result:
        path: artifacts/result.md
        required: true
```

`quad init` writes a complete example. `quad validate --json` prints
structured diagnostics (`level`, `code`, `message`, `field`, `file`, `line`,
`col`) whose shape and ordering are a stable CI contract.

## The intake

A structured description of how the work is done today (F-02). It does not
run; analysis (F-03) and planning (F-04) read it.

```sh
quad intake init                     # annotated skeleton, placeholders only
quad intake validate                 # level + blockers for the next level
quad intake show --tree              # steps, artifacts, dependency edges
quad intake diff old.yaml new.yaml   # structural changes between versions
```

For intake commands `--file` defaults to `intake.yaml`. Exit codes follow the
F-01 contract: `0` success, `1` invalid document.

Refinement levels: `draft` → `analyzable` → `plannable`. L1 (structure) and
L2 (references) errors reject the file; L3 (analyzability) failures downgrade
the level to draft and are explained as blockers. `quad intake validate
--json` prints the report (including the `intake_digest`) as a stable CI
contract.

### Intake implementation decisions

The feature document leaves a few rules open; these are the choices made
here, all enforced by contract tests in `core/spec/intake/intake_test.go`:

- **Dependency edges** come from name matching: a step's `in` entry resolves
  to the unique `out` artifact (or global `inputs` entry) with the same name.
  Two producers, or a global input shadowed by a step output, is an L2 error.
- **`verify.kind` vs `actor` (L3)**: a machine-executed step (`tool`, `llm`,
  `external`) whose only completion proof is `manual` judgment contradicts
  its actor and downgrades the level to draft. `verify.kind: none` on such a
  step stays a warning, exactly as the F-02 example in section 4.5 specifies.
- **Digest** is `sha256:` over the raw file bytes. `analysis.json` will carry
  it as `intake_digest` so every verdict traces back to its exact input.
- **Warnings** name the F-02 failure modes: human fallback rate above 50%
  ("fake intake"), more than 15 steps ("too fine-grained"), and
  `actor: llm` with `verify.kind: none`.
- **Closed field set**: unknown fields anywhere are L1 errors ("over-modeling"
  backstop). The `plannable` level requires `context_cost` and `duration`;
  the "preferences" mentioned in F-02 4.4 are not defined yet and are not
  required.
- **`quad intake init` never overwrites** an existing file, and the skeleton
  contains placeholders only — no fictional business content.
