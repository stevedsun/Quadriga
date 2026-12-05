# F-01 Declarative Spec and CLI

> Status: Implemented · Depends on: none · Milestone: v0

The 20 counterexample specs live in
`core/spec/testdata/counterexamples/` and run in `core/spec/load_test.go`.
The `quad validate --json` golden contract is pinned in
`cmd/quad/golden_test.go`.

## 1. Problem

The user has a process. The framework needs a graph. The layer between them must
be versionable, diffable, statically validatable, generatable by a model, and
editable by hand.

## 2. Goals

- One YAML file describes the whole orchestration: inputs, agents, dependency graph, artifacts, budget, policy
- Three validation levels, with errors located to a file line and a field path
- The CLI covers the full loop from generation to review
- The spec is first class: it has an apiVersion, it migrates, it diffs

## 3. Non-goals

- No visual editor (the v3 UI is a view of the spec, not another source of truth)
- No template marketplace
- No embedded template strings or conditional language (keep it data, not a programming language)

## 4. Design

### 4.1 Top-level structure

```yaml
apiVersion: quadriga/v1
kind: Workflow
metadata:
  name: price-audit
  labels: {team: finance}

inputs: []      # external input declarations
agents: []      # composable units and configuration
graph: []       # nodes and dependencies
budget: {}      # global budget
policies: {}    # permissions, network, approvals
```

### 4.2 Reference syntax

| Form | Meaning |
|---|---|
| `$inputs.sheet` | External input |
| `$nodes.extract.out.rows` | Upstream node artifact |
| `$env.FOO` | Environment variable (must be in the policies allowlist) |

A reference can point only to a completed node, and the data dependency edge must
exist. The validator reports two inconsistencies: "referenced but not connected"
and "connected but not referenced".

### 4.3 Node

```yaml
- id: check
  agent: auditor
  needs: [extract]
  in:  {rows: $nodes.extract.out.rows}
  out:
    report:
      path: artifacts/report.md
      schema: schemas/report.json
      validator: ./checks/report.py
      required: true
  retry: {max: 1, backoff: 30s}
  timeout: 20m
```

Constraints:

- `id` is globally unique and matches `[a-z][a-z0-9-]{0,63}`
- `needs` must form a directed acyclic graph
- `required` is mandatory on every artifact. It has no default; omitting it is an
  error. The author states intent for each artifact instead of inheriting one.
- `out` has at least one `required: true`. Without it, the node cannot be judged complete.
- A required artifact must declare `path`. Without a path there is no object to check.
- Artifact paths are unique across the whole graph, compared case-insensitively.
- Paths are relative to the run directory. `..` and absolute paths are forbidden.

### 4.4 Three validation levels

| Level | Checks | When it runs | Effect of failure |
|---|---|---|---|
| L1 syntax | JSON Schema, required fields, enums, patterns | Before `validate` / `run` | Refuse to load |
| L2 semantics | References resolve, DAG is acyclic, budget is non-negative, ids are unique, paths are legal | Before `validate` / `run` | Refuse to load |
| L3 admission | Adapter capabilities, environment availability, credentials exist, sandbox resources | Before scheduling, per node | The node does not start |

L1 and L2 are pure functions and can run in CI. L3 depends on the runtime
environment and runs only before actual scheduling.

### 4.5 CLI

The binary is `quad`.

| Command | Purpose |
|---|---|
| `quad init` | Generate a minimal spec and directory skeleton |
| `quad validate [--strict]` | L1 and L2 checks with structured errors |
| `quad analyze` | Suitability assessment (F-03) |
| `quad plan` | Synthesize a spec from a process (F-04) |
| `quad explain` | Static analysis: graph shape, critical path, budget feasibility |
| `quad run` | Schedule and execute (F-05) |
| `quad status` | Node status table for the current run |
| `quad logs --node` | Node events and output |
| `quad verify` | Re-run validation and report coverage (F-06) |
| `quad memory` / `quad skill` | Capability and memory management (F-08 and F-09) |

Global flags: `--file`, `--run-dir`, `--json` (machine-readable output), and
`--no-color`.

### 4.6 Exit codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | The spec is invalid (L1 or L2) |
| 2 | Admission failed (L3) |
| 3 | The run failed (a node failed) |
| 4 | The budget is exceeded |
| 5 | Validation did not pass (a gate failed) |

## 5. Failure modes

- **The spec becomes a Turing-complete DSL**: conditional branches and loops break static analysis. When a request arrives, first ask whether the graph can express it.
- **Ambiguous references**: mixing `$nodes.a.out.rows` and `$nodes.a.out.rows.meta` causes type drift. The schema stops it.
- **Version upgrades break user files**: `apiVersion` must be validated strictly. `quad migrate` does explicit conversion. No implicit compatibility.
- **Errors without a location**: every L1 and L2 error must carry `file:line:col` and the field path.

## 6. Acceptance criteria

- [ ] All 20 counterexample specs are rejected, with the error located to the line
- [ ] `quad validate --json` output is stable and usable by CI
- [ ] One spec validates identically on macOS, Linux, and WSL
- [ ] A spec change reads well in `git diff`, with no generated noise

## 7. Open questions

- Whether to support multi-file specs (`graph` split by node) to keep large graphs manageable
- Whether `out.path` uses a relative path or a logical name plus storage backend resolution. This affects portability.
