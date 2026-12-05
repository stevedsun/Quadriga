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
| F-02 … F-11 | Design documents only |

`quad` currently understands one spec version (`quadriga/v1`) and runs the
commands that do not need the later features: `init`, `validate`, `explain`,
`migrate`. The rest of the command surface (`run`, `analyze`, `plan`, …)
exists as placeholders that exit 69 and name their owning feature.

## Build and test

```sh
go build ./...
go test ./...
go build -o quad ./cmd/quad
```

## Layout

```
cmd/quad/    CLI entry point, thin shell
core/spec/   spec schema, L1/L2 validation, static analysis, diagnostics
docs/        architecture and feature design documents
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
`col`) whose shape and ordering are a stable CI contract. Exit codes:
`0` success, `1` invalid spec, `2` admission, `3` run failure, `4` budget
exceeded, `5` gate failure.
