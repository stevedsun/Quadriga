---
id: BUG-12
kind: bug
status: fixed
severity: medium
area: core/spec
found_in: 9400c5e
feature: F-01
verify: go test ./core/spec -run 'TestCounterexamplesAreRejected/ce-27'
---
# BUG-12 An Agent May Omit Its Adapter

## 1. Summary

L1 requires an agent `id` and nothing else. An agent with no `adapter` passes
validation, although F-07 defines an agent as a `(model, harness)` pair and the
adapter is how the harness is reached.

## 2. Reproduction

```yaml
apiVersion: quadriga/v1
kind: Workflow
metadata: {name: t}
agents:
  - id: w
graph:
  - id: a
    agent: w
    out: {r: {path: artifacts/r.md, required: true}}
```

```
$ quad validate
quadriga.yaml: valid (0 errors, 0 warnings)   # exit 0
```

## 3. Impact

The defect moves from a static check to admission (L3), where it appears as a
runtime failure on the first dispatch, after the user has already started a run.
F-01's premise is that structural mistakes are caught before execution.

The current test fixtures contain agents with no adapter (`- id: worker`), so
the gap is already in the corpus rather than being a theoretical case.

## 4. Root cause

`core/spec/l1.go` (`walkAgents`) reads `id`, `adapter`, `model`,
`concurrency`, and `config`, and checks only `id`. `checkAgentRefs` in
`l2.go:105-126` validates that nodes point at known agents, not that an agent is
dispatchable.

## 5. Fix

In the agent walk, report a missing adapter:

```
L2.agent.no-adapter  graph reference is valid but the agent cannot be dispatched
```

Use L2 rather than L1: `adapter` may be supplied by a profile or a future
default in F-07, and L2 is where cross-field rules already live. If the decision
is that an adapter is always explicit, use L1 and make it required.

Leave `model` optional: some adapters choose a default.

## 6. Test

A counterexample fixture with an adapter-less agent, expecting
`L2.agent.no-adapter` on the `agents[i]` line. Update the existing fixtures that
rely on adapter-less agents (`cli_test.go`, and any counterexample where the
agent is incidental).

## 7. Acceptance criteria

- [ ] A spec with an adapter-less agent is rejected with a located diagnostic
- [ ] The error names the agent id
- [ ] `model` remains optional
- [ ] All fixtures declare an adapter
