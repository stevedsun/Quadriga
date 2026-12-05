# Quadriga Architecture

> Status: Draft · Scope: whole project · Related: [features/](features/README.md)

This document answers one question: **which code must a human review, and which
code can AI maintain over the long term.** Implementation details belong to the
feature documents. This document defines boundaries only.

## 1. Three design principles

**Principle 1: verdict authority stays in the core.**
Only one place decides whether a delivery counts. Plugins can compute. Plugins
cannot decide.

**Principle 2: the core contains no business nouns.**
Core code does not mention Excel, freight rates, expenses, or customers.
Business meaning in the core means the code should be a plugin. CI can scan for
this rule, so it works as an early alarm for architecture drift.

**Principle 3: a plugin failure must degrade, not corrupt.**
A missing adapter produces a clean rejection at admission. A missing validator
lowers coverage and raises a warning. No plugin failure can distort the run
record or make unverified results look verified.

## 2. Layers

```mermaid
flowchart TB
    subgraph IN["Input side · plugins"]
        IMP[Importers<br/>Jira / GitHub / spreadsheets]
        TPL[Intake template packs]
    end

    subgraph CORE["CORE · contracts and verdicts"]
        SPEC[Spec / Intake<br/>schema and validation]
        ANALYZE[Analysis and planning<br/>scoring rules · deterministic skeleton]
        SCHED[Scheduler runtime<br/>admission · three-axis state · budget]
        GATE[Delivery verdict<br/>contracts · gates · content addressing]
        EVENT[Event stream and run record]
        POLICY[Policy kernel<br/>permissions · read-only · credentials]
        REG[Plugin registry and capability negotiation]
    end

    subgraph EXEC["Execution side · plugins"]
        AD[Adapters<br/>Claude Code / Codex / ACP]
        VAL[Validators<br/>schema / tests / diff]
        ANA[Domain analyzer rule packs]
        SBX[Sandbox drivers<br/>bwrap / containers]
    end

    subgraph OUT["Output side · plugins"]
        REP[Reports and notifications]
        UI[Web UI / replay]
        EXP[Export]
    end

    IMP --> SPEC
    TPL --> SPEC
    SPEC --> ANALYZE --> SCHED
    ANA -.-> ANALYZE
    SCHED --> AD --> GATE
    VAL --> GATE
    SBX -.-> AD
    AD --> EVENT
    GATE --> EVENT
    EVENT --> REP
    EVENT --> UI
    EVENT --> EXP
    POLICY -.-> SCHED
    REG -.-> AD
```

The important part is not the layering. The important part is that **the arrows
point in one direction**: plugins depend on core contracts, and the core never
imports a plugin. A dependency check enforces this rule.

## 3. Core modules

The core must stay **small, stable, and boring**. Each module has a contract
test. The test is the specification.

| Module | Responsibility | Why it must be in the core |
|---|---|---|
| Spec / Intake validation | Schema, reference checks, refinement level for both documents | Defines the global data contract. One change affects every plugin. |
| Analysis and planning skeleton | Suitability scoring, hard vetoes, boundary rules, deterministic skeleton | It produces the verdict that tells the user whether to use multiple agents |
| Scheduler runtime | Admission, task graph, three-axis state, budget, circuit breaker | A wrong state model makes every higher-level conclusion unreliable |
| Delivery verdict | Artifact contracts, gate policy, content addressing, handoff checks | The only holder of verdict authority |
| Event stream and run record | Typed events, manifest, rebuild check | The only source of truth for audit and replay |
| Policy kernel | Permission intersection, read-only protection, credential broker, audit | A security boundary cannot be defined by the constrained party |
| Plugin registry | ABI version, capability declarations, lockfile, capability negotiation | The single entry point to the plugin ecosystem |

One deliberate trade-off: **the core makes no model calls.** The model parts of
analysis and planning live in plugins. The core receives structured results and
does a deterministic re-check. Unit tests can then cover the core fully, and the
core does not drift when models change.

## 4. Non-core modules

Four plugin types. Each one is a separate program or script behind a process
boundary. The language is free.

| Type | Examples | Output |
|---|---|---|
| `adapter` | Claude Code, Codex, HTTP models, ACP implementations | Execution result + artifacts |
| `validator` | JSON schema, test suites, snapshot diff, document structure | Structured findings |
| `analyzer` | Domain boundary rule packs, cost estimators | Structured signals |
| `surface` | Web UI, reports, notifications, importers | Read or write events and inputs |

AI can generate and iterate plugins directly, because contract tests can judge
their correctness. There is only one criterion:

> **Whether AI can maintain a module depends on whether tests can exhaust its
> correctness, not on how important the module is.**

Validators matter, but their correctness is testable. Give a validator a set of
known good and bad samples, then check the classification. Add mutation tests,
then check whether it catches injected defects. If the tests hold, AI can change
the validator.

## 5. Boundary rules

Five criteria. Apply them in order. The first match sends the code to the core.

1. **Can it change a verdict?** Yes → core. Validators are plugins, but the
   policy that says which validators must pass, and that a model judge cannot be
   the only gate, lives in the core.
2. **Can its error distort the run record?** Yes → core.
3. **Does it define a contract for others?** Yes → core.
4. **Is it a translation to the outside world?** Yes (protocols, formats, vendor
   APIs) → plugin.
5. **Is it only presentation or input?** Yes → plugin.

## 6. Plugin ABI

The ABI defines four interfaces only. All of them use a process boundary or HTTP.
The design does not use Go plugins. Each plugin ships a `plugin.yaml` that
declares its type, API version, capabilities, and permission needs.

```yaml
name: claude-code
kind: adapter
apiVersion: quadriga/plugin-v1
capabilities: [stateful, file_access, cancellation, structured_output]
entry: ./bin/adapter
```

The four interfaces stay as narrow as possible:

| Interface | Input | Output |
|---|---|---|
| adapter | Dispatch order (node, input paths, output contract, limits) | Result state, artifact locations, usage |
| validator | Artifact path + manifest | `passed` + findings list |
| analyzer | intake + context | Signal list with evidence pointers |
| surface | Read-only event stream / write-only input | No side effects, or controlled side effects |

A narrow interface raises the success rate of AI generation and rewriting. That
is the practical benefit of the plugin design.

## 7. Repository layout

```
quadriga/
├── cmd/quad/              # CLI entry point, thin shell
├── core/                  # Core, maintained by humans and AI together
│   ├── spec/              # spec and intake schema, validation
│   ├── analyze/           # scoring, hard vetoes, boundary rules
│   ├── sched/             # admission, scheduling, three-axis state, budget, breaker
│   ├── gate/              # delivery verdict, content addressing, handoff checks
│   ├── event/             # events, manifest, rebuild
│   ├── policy/            # permissions, read-only, credentials, audit
│   └── plugin/            # ABI, registry, capability negotiation, lockfile
├── plugins/               # Non-core, maintained by AI
│   ├── adapters/<name>/
│   ├── validators/<name>/
│   ├── analyzers/<name>/
│   └── surfaces/<name>/
├── sdk/                   # Plugin SDK and protocol documents
└── docs/
```

Each plugin directory holds three fixed items: `plugin.yaml`, an entry program,
and contract tests. A plugin without contract tests cannot enter `plugins/`.
This rule matters more than code style.

## 8. Governance

| | Core | Plugins |
|---|---|---|
| Who changes it | AI drafts, a human finalizes | AI changes directly, CI checks |
| Change gate | Design doc + contract test + review | Contract test passes |
| Release rhythm | Follows the version number, breaking changes go major | Independent version, released at any time |
| Failure impact | Blocks the whole system | One capability is unavailable, the rest continues |

AI-maintained plugins pass through three gates:

1. **Contract tests**: interface behavior, error handling, timeouts, crash recovery
2. **Lockfile pinning**: each plugin's content hash goes into `quadriga.lock`, so a run's dependencies are reproducible
3. **Capability re-check**: admission compares declared capabilities with probe results and warns on a mismatch

High-risk plugins (validators, sandbox drivers, credential backends) also need a
conformance test. The test covers **what the plugin must reject**. AI may change
these plugins, but every change must pass that test.

## 9. Mapping to features

| Feature | Core | Plugin |
|---|---|---|
| F-01 Spec/CLI | schema, validation, commands | — |
| F-02 Intake | schema, level checks, digest | Template packs (data) |
| F-03 Analysis | scoring rules, hard vetoes, verdict | Domain rule packs |
| F-04 Planning | deterministic skeleton, constraint re-check | Naming and suggestions (model side) |
| F-05 Runtime | state, admission, budget, breaker, channel | — |
| F-06 Deterministic delivery | contracts, gate policy, addressing, handoff | Validator implementations |
| F-07 Adapters | lifecycle, error mapping, capability negotiation | Vendor drivers |
| F-08 Capability registry | registry, resolution order, lockfile | Skill packs, MCP servers |
| F-09 Shared memory | provenance schema, scope, injection format | Storage backend, retrieval strategy |
| F-10 Observability | event schema, manifest, rebuild | Exporters, UI |
| F-11 Policy and safety | permission intersection, read-only, credentials, audit | Sandbox drivers, secret backends |

## 10. Main risks

- **Core bloat**: every "put it in the core for now" adds up. The CI scan from
  principle 2 is the backstop. A business noun in the core fails the build.
- **Uneven plugin quality**: the lockfile and contract tests set the floor.
  Conformance tests control the high-risk plugins.
- **Frequent ABI changes**: freeze `plugin-v1`, then only add. Deprecation goes
  through a two-version transition.
- **Hidden behavior in AI-written plugins**: plugins interact only through the
  ABI. They cannot write the event stream or the run directory directly.
- **Homogeneous validators**: one model writes every validator, so it misses the
  same class of defect. A human must maintain the mutation test samples.
