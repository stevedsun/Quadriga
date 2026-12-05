# Quadriga Feature Index

Quadriga is a harness of harnesses. It treats each `(model, harness)` pair as a
composable unit and orchestrates, validates, and traces them through artifact
contracts.

This directory holds the design documents for each feature. Each document answers
four questions: what problem it solves, where the boundary is, what the interface
looks like, and how we know it is done.

The module split (core and plugins) is in [ARCHITECTURE.md](../ARCHITECTURE.md).

## Document conventions

Every feature document starts with YAML front matter. It is the machine-readable
status; the prose below it is the argument.

```yaml
---
id: F-03
kind: feature
status: draft          # draft | in-review | final | implemented
depends_on: [F-01, F-02]
milestone: v1
---
```

- **Status** is checked, not asserted: `go run ./tools/doccheck` runs the
  acceptance commands and rejects `implemented` when one fails or is missing.
- **Depends on**: prerequisite features. Until those land, this feature builds the interface layer only.
- **Milestone**: v0 / v1 / v2 / v3, see below
- An acceptance criterion carries its command inline:
  `- [ ] the statement <!-- verify: go test ./pkg -run TestName -->`. A
  criterion that needs human judgment is marked `<!-- verify: none -->` and is
  reported separately.
- A design document describes the current decision. Changes go through a PR that edits the document. We do not keep a changelog.

## Feature list

| ID | Name | Summary | Depends on | Milestone |
|---|---|---|---|---|
| F-01 | Declarative Spec and CLI | YAML describes the whole graph, three validation levels, kubectl-style commands | — | v0 |
| F-02 | Structured Intake | Process description format, three validation levels, staged refinement, authoring flow | F-01 | v1 |
| F-03 | Workflow Analysis and Suitability | Extract boundaries from a process and decide whether multi-agent is justified | F-01 F-02 | v1 |
| F-04 | Harness Planning | Synthesize an executable spec from a process, with rationale and overrides | F-02 F-03 | v1 |
| F-05 | Orchestration Runtime | Admission, DAG scheduling, global budget, complete failure semantics | F-01 F-06 F-07 | v1 |
| F-06 | Deterministic Delivery | Artifact contracts, staged validation, content addressing, handoff checks | F-01 | v0 |
| F-07 | Execution Adapters | ACP, CLI, and HTTP drivers on a process boundary, plus capability negotiation | — | v0 |
| F-08 | Capability Registry | Layered skill resolution and a single MCP proxy | F-01 | v2 |
| F-09 | Shared Memory | run, team, and user layers with author and source | F-01 F-06 | v2 |
| F-10 | Observability and Run Records | Typed event stream, run manifest, replay | F-01 | v0 |
| F-11 | Policy and Safety | Permission attenuation, read-only validators, sandbox, audit | F-05 F-07 | v0–v2 |

## Layers

```mermaid
flowchart TB
    subgraph L1["Input layer"]
        I[Intake F-02]
        S[Workflow YAML]
    end
    subgraph L2["Control plane (Go)"]
        A[Analysis F-03]
        P[Planning F-04]
        R[Runtime F-05]
        V[Validation F-06]
        E[Events F-10]
        SEC[Policy F-11]
    end
    subgraph L3["Capability layer"]
        SK[Skill / MCP F-08]
        MEM[Memory F-09]
    end
    subgraph L4["Execution plane (process boundary)"]
        AD[Adapters F-07]
        W1[Claude Code]
        W2[Codex]
        W3[HTTP models]
    end
    I --> A --> P --> S
    S --> R
    R --> V --> E
    R --> AD
    AD --> W1 & W2 & W3
    R -.-> SEC
    W1 & W2 & W3 -.-> SK
    W1 & W2 & W3 -.-> MEM
```

Key constraint: **the control plane uses Go only for deterministic duties. All
dynamic parts sit behind a child process.** Go handles admission, scheduling,
validation, storage, and events. User-written validators, adapters, and skill
scripts connect through a process or a protocol. This avoids the weak plugin
support in Go.

## Data flow

```
intake → analyze → plan → admit → dispatch → judge → handoff
   │        │       │       │        │         │        │
  F-02     F-03    F-04    F-05     F-07      F-06     F-06
```

## Milestones

| Version | Content | Done when |
|---|---|---|
| v0 | F-01 F-06 F-07 (minimal) F-10 (minimal) | Single-agent path closes: declare a spec, start a process, produce, validate, record |
| v1 | F-02 F-03 F-04 F-05 | Write intake, get "split or not" and "how to split", then run it |
| v2 | F-08 F-09 F-11 complete | Agents share capabilities and memory, permissions are auditable |
| v3 | Experience capture, Web UI | Successful paths become reusable skills |

v0 deliberately has no orchestration. First make deterministic artifact
validation stand. That is the foundation of the product. A weak foundation
spreads errors faster as orchestration improves.

## Decided

| Decision | Result | Note |
|---|---|---|
| Implementation language | Go control plane + process-boundary execution plane | All dynamic parts stay outside, which avoids the Go plugin gap |
| CLI binary name | `quad` | Decided 2026-12-05 |
| v0 sandbox | bubblewrap | No root, millisecond startup. Unprivileged userns verified on the local WSL2 host |
| Reverse-generated intake | Postponed | Wait for real run samples in v1. See B-01. |

## Deferred work

Postponed items and items that need an external condition live in [BACKLOG](../backlog.md).
The "Open questions" section in each feature keeps only the items under active work.

## Glossary

| Term | Definition |
|---|---|
| harness | The runtime scaffolding around a model: state, tools, context, control policy, delivery constraints |
| intake | A structured description of the user's current process. Input to analysis and planning. It does not run. |
| composable unit | One `(model, harness)` pair. Two harnesses from the same vendor are not interchangeable, because tool sets and permission semantics differ. |
| artifact | A deliverable with a path, a schema, and a validator. Stored by content address. |
| gate | A declarative pass condition that a machine can judge |
| validator | An external command that reads an artifact and prints a structured verdict. Read-only for the executing agent. |
| admission | Deterministic checks before scheduling. A node does not start if any check fails. |
| run | The complete record of one execution: manifest, event stream, and every artifact |

## Global non-goals

- Not a general workflow engine (it does not replace Temporal or Airflow)
- Not a prompt management platform
- No built-in model. Models and harnesses always connect from outside.
- No promise that LLM output is deterministic. The promise is that acceptance is deterministic.
