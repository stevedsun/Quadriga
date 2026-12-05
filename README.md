# Quadriga

A harness of harnesses: it treats each `(model, harness)` pair as a composable
unit and orchestrates, validates, and traces them through artifact contracts.
Design documents live in [docs/](docs/); the architecture contract is
[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Status

Implemented: **F-02 Structured Intake** ([docs/features/F-02-structured-intake.md](docs/features/F-02-structured-intake.md)).

```
quadriga/
├── cmd/quad/          # CLI entry point, thin shell
└── core/spec/         # intake schema, three validation levels,
                       # refinement levels, digest, diff (contract-tested)
```

Everything else (F-01 spec commands, analysis, runtime, …) is still design
only.

## Build and test

```sh
go build -o quad ./cmd/quad
go test ./...
```

## Usage

```sh
quad intake init                     # annotated skeleton, placeholders only
quad intake validate                 # level + blockers for the next level
quad intake show --tree              # steps, artifacts, dependency edges
quad intake diff old.yaml new.yaml   # structural changes between versions
```

Global flags: `--file <path>` (default `intake.yaml`), `--json` (stable,
CI-friendly output), `--no-color` (or `NO_COLOR=1`). Exit codes: `0` ok,
`1` invalid document, `2` usage error.

Refinement levels: `draft` → `analyzable` → `plannable`. L1 (structure) and
L2 (references) errors reject the file; L3 (analyzability) failures downgrade
the level to draft and are explained as blockers.

## Implementation decisions

The feature document leaves a few rules open; these are the choices made
here, all enforced by contract tests in `core/spec/intake_test.go`:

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
