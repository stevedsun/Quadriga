---
id: F-05
kind: feature
status: draft
depends_on: [F-01, F-06, F-07]
milestone: v1
---
# F-05 Orchestration Runtime

## 1. Problem

Orchestrating work across harnesses is a distributed systems problem. Processes
die, messages get lost, and partial failure is normal. Giving scheduling
authority to a model produces an execution path that cannot be audited. Hard-coding
the schedule cannot express heterogeneous tasks.

## 2. Goals

- Scheduling decisions belong to the runtime. Semantic judgment belongs to the model.
- Deterministic admission before scheduling. A node does not start if any check fails.
- A global budget shared across the graph, plus recursion protection
- A complete node state machine and failure propagation rules
- Replay, interruption, and human intervention

## 3. Non-goals

- No cross-machine distributed scheduling (v1 is one machine with many processes. Distributed support is an interface only.)
- No priority preemption
- No sub-second real-time scheduling

## 4. Design

### 4.1 Three-axis state

Split "how is the task", "how is this attempt", and "is the process alive" into
three independent axes. A single merged state causes two typical errors: a process
exit is read as a task failure, and a worker's self-reported success is read as
task completion.

| Axis | Values | Writer |
|---|---|---|
| task | pending / admitted / running / completed / exception / failed / cancelled / skipped / rejected | Scheduler |
| attempt | succeeded / failed / cancelled / superseded, plus the attempt number | Adapter and validator |
| process | running / exited / lost / unverifiable | Liveness probe |

Merge rules:

- A task reaches `completed` only when `attempt = succeeded` **and** artifact validation passes. Neither alone is enough.
- When `attempt = failed`, the task returns to admitted for a retry, or moves to failed (retries exhausted or circuit breaker).
- `process = lost` does not mean the attempt failed. It may be a failed liveness probe. Check the node's attempt record first (`quad logs --node`).
- When `process = unverifiable`, automatic retry is forbidden. Send it to a human, so one node does not start two processes.
- Each axis writes its own events. A change on one axis does not rewrite the record of the other two.

The diagram below shows the task axis. The attempt axis and the process axis are
stored as independent fields on each event.

```mermaid
stateDiagram-v2
    [*] --> pending
    pending --> admitted: admission passed
    pending --> rejected: admission failed
    admitted --> running
    running --> completed: attempt succeeded + artifact validation passed
    running --> exception: recoverable error
    running --> failed: unrecoverable / retries exhausted
    running --> cancelled: user or policy stop
    exception --> running: retry after host repair
    exception --> failed: repair failed or over budget
    completed --> [*]
    failed --> [*]
    cancelled --> [*]
```

`exception` and `failed` must stay apart. The first means the runtime can still
intervene. The second means the branch ends. That distinction decides whether the
host gets a repair window. It is also what keeps long tasks alive.

### 4.2 Admission checks

These run per node before scheduling. All of them are deterministic:

| Category | Check | On failure |
|---|---|---|
| Structure | Upstream completed, references resolve, output schema is compatible | rejected |
| Capability | The adapter's declared capability tags cover the node's needs | rejected |
| Environment | Work directory is writable, sandbox can start, network policy is loaded | rejected |
| Credentials | The declared secret exists and has not expired | rejected |
| Budget | Remaining budget ≥ the node estimate's lower bound | deferred (wait or stop) |

An admission failure does not clear the whole run. Other branches continue. The
failed node goes to rejected and reports upward.

### 4.3 Scheduling

- The ready queue pops in topological order, up to the parallelism limit
- Concurrency for one agent defaults to 1. Declare `concurrency` on the agent to change it.
- With fewer than 2 nodes, skip the graph and dispatch directly. This saves one layer of overhead.
- Long nodes support a heartbeat. A missed heartbeat moves the node to exception.
- Cancellation is cooperative: send a signal, wait for the grace period, then kill.

### 4.4 Budget

Four hard limits apply to the whole run:

| Dimension | Default | Note |
|---|---|---|
| nodes | 32 | Maximum node count, to stop graph explosion |
| tokens | 2,000,000 | Sum across all child processes |
| wall | 60m | Wall-clock time |
| tool_calls | 2,000 | Sum across all tool calls |

Delegations share one budget pool. A child's consumption counts against its
parent. **Recursive delegation is forbidden.** When a child node starts another
orchestration, a depth above 1 is rejected with a clear error code.

This limit comes from the premise of composition theory: coverage only grows when
agents share a budget. Without a global gate, "more agents are stronger" does not
hold.

### 4.5 Failure propagation

| Upstream state | Downstream handling |
|---|---|
| completed | Schedule normally |
| failed | Set skipped and record `blocked_by` |
| cancelled | Set cancelled |
| exception | Wait for a host decision. Do not propagate automatically. |
| rejected | Set skipped |

The host has four decisions: local retry, re-plan the graph (within budget),
degrade to a human, or stop the run. Each decision writes a `host.decision` event
with the reason and the affected scope.

### 4.6 Circuit breaker

`retry.max` in the spec is a per-node retry budget. The circuit breaker is the
global safety net above it. A node that fails three consecutive attempts moves to
`failed` and stops dispatching.

| Counts toward the breaker | Does not count |
|---|---|
| Process exits abnormally | The worker reports `failed` itself |
| Timeout, liveness lost | Deferred for budget reasons |
| Artifact validation fails | The user cancels |

- A trip writes a `node.circuit_broken` event with a summary of the three failures and their event sequence numbers
- The count is per node and does not accumulate across nodes
- `quad retry --force` resets the count explicitly and writes an audit event
- After a trip, successors follow the 4.5 rules and become skipped

Why separate the two failures: a worker report is a task conclusion. A runtime
fault is a system problem. Counting system problems as task failures makes the
scheduler abandon work that could still succeed.

### 4.7 Collaboration channel

Delegation cannot be one-way. During a long task, a worker meets an irreversible
decision that a human must make. Without a channel, the worker guesses, or stops
until the timeout.

Three messages, relayed through the host:

| Message | Direction | Content |
|---|---|---|
| `node.question` | worker → host | node_id, question, 2 to 8 options, default option, timeout |
| `host.answer` | host → worker | Chosen value, answer source (host judgment or human) |
| `node.blocked` | Runtime record | Wait start and end time |

Rules:

- A question must carry options. Free text is supplementary only, so a machine can process the answer.
- The host answers directly when it can decide. Otherwise the question moves up to a human (approval policy in F-11).
- Waiting consumes wall-clock budget and no tokens.
- The timeout behavior is declared in the spec: `fail`, `use_default`, or `wait`.
- The answer is injected into the next turn. The session does not restart, and the worker keeps its context.
- Every question and answer goes into the event stream. A replay shows who asked what, when, and who answered.

This channel is also the smallest unit of human intervention. It is finer than a
whole-node approval and safer than letting the worker guess.

### 4.8 Idempotency and replay

- Artifacts use content addressing. A rerun with the same input produces the same path, so the design is idempotent by construction.
- External side effects (database writes, messages) require the node to declare an `idempotency_key`. The runtime passes it through at dispatch and reuses it on a rerun.
- `run_id` plus `node_id` plus `attempt` forms the execution identity. The event stream can deduplicate against it.

## 5. Failure modes

- **Scheduling depends too much on the model**: a planner decides what to call next, so the path becomes unpredictable. Keep scheduling authority in the runtime.
- **Budget leak**: a child process dies but a grandchild stays alive. Manage process groups and kill the whole group.
- **Orphan run**: a process crashes and leaves state files behind. Scan for orphans at startup and mark them interrupted.
- **Retries amplify side effects**: a retry without an idempotency key writes twice. Require an idempotency key for external side effects.
- **Swallowed exception**: an exception waits too long and the run hangs. Set a limit on time spent in exception.
- **Mixed state axes**: a process exit is read as a task failure, or a worker's self-report is read as completion. Record the three axes separately. `completed` requires both a successful attempt and a passing validation.
- **Double-started agent**: an automatic retry after `unverifiable` liveness starts two processes for one node. Always send `unverifiable` to a human. Never recover automatically.

## 6. Acceptance criteria

- [ ] Unit tests cover every legal state transition. Illegal transitions are rejected.
- [ ] All grandchild processes exit within 10 seconds after the parent is killed
- [ ] On a budget overrun, the run stops dispatching within 5 seconds and records the final state
- [ ] Resume from a checkpoint: manifest plus event stream rebuild node state completely
- [ ] Recursive delegation is rejected at depth 2 with a readable error
- [ ] The three axes are stored separately. A change on one axis does not rewrite the other two.
- [ ] Three consecutive attempt failures trip the breaker. A worker's self-reported failure does not count.
- [ ] A worker question reaches the host within 2 seconds. Injecting the answer does not restart the session.

## 7. Open questions

- The relationship between the default parallelism limit and the hardware. Should the runtime probe it?
- Whether the human intervention window for exception can be configured as an unlimited wait
- Whether long tasks need a lease, so two processes cannot take over one run
