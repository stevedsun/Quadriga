---
id: F-10
kind: feature
status: draft
depends_on: [F-01]
milestone: v0
---
# F-10 Observability and Run Records

## 1. Problem

A failure across several harnesses is hard to locate. The cause may be a wrong
plan, a missed admission check, a bad agent output, a wrong validator verdict, or
a field lost during handoff. Without one event stream, the only option is to
replay a long conversation and guess.

## 2. Goals

- Every state change produces a typed event from a single source
- Events carry a global monotonic sequence number and an owner, so any point in time can be rebuilt
- The run directory is self-contained and can be audited offline
- Slicing by node, by agent, and by time

## 3. Non-goals

- No long-term metric storage or dashboards (export to an external system)
- No complete distributed tracing implementation (keep the OTel semantic mapping)
- No full-text log search service

## 4. Design

### 4.1 Event format

JSONL, one event per line:

```json
{
  "seq": 142,
  "ts": "2026-12-05T10:12:03.412+08:00",
  "run_id": "01J...",
  "node_id": "check",
  "agent": "auditor",
  "type": "artifact.validated",
  "data": {"name": "report", "passed": true, "validator": "checks/report.py"},
  "trace": {"attempt": 1, "caused_by": 138}
}
```

Conventions:

- `seq` increases monotonically and is unique inside the run
- `node_id` may be empty for run-level events
- `caused_by` points to the event that caused this one, which builds the causal chain
- Events are immutable and append-only

The task, attempt, and process axes are recorded independently (see F-05 4.1).
Events carry `attempt` (the number) and `process` (running / exited / lost /
unverifiable). A change on one axis is its own event and never rewrites the other
two.

### 4.2 Event types

| Prefix | Events |
|---|---|
| run | `run.started` `run.paused` `run.resumed` `run.finished` `run.budget_exceeded` |
| node | `node.admitted` `node.rejected` `node.started` `node.completed` `node.exception` `node.failed` `node.skipped` `node.cancelled` `node.retried` `node.circuit_broken` `node.question` `node.blocked` |
| artifact | `artifact.produced` `artifact.validated` `artifact.handoff_checked` |
| host | `host.decision` `host.replanned` `host.answer` |
| plan | `plan.generated` `plan.rejected_suggestion` |
| memory | `memory.written` `memory.injected` `memory.truncated` |
| capability | `skill.loaded` `mcp.called` `mcp.denied` |
| adapter | `adapter.spawned` `adapter.handshake` `adapter.error` `adapter.reaped` |
| policy | `policy.denied` `policy.approval_requested` `policy.approved` |

New event types are versioned. A suffix `@2` on `type` marks a structure change,
and older parsers ignore unknown fields.

### 4.3 Run directory

```
<run>/
  manifest.json      # final state snapshot
  events.jsonl       # all events
  artifacts/         # named artifacts
  objects/           # content addressed
  logs/              # raw child process output (optional, trimmed by policy)
  spec.yaml          # copy of the spec used for this run
```

Copy the whole directory to hand it over for audit. No service is needed.

### 4.4 Rebuild and replay

- `quad status --run <id>` reads the manifest by default. `--rebuild` recomputes from the event stream to check consistency.
- `quad replay <run>` rebuilds the UI state along the event timeline and supports scrubbing.
- Consistency check: the final state rebuilt from the event stream must match the manifest exactly. A mismatch reports `state.diverged`.

This check is itself a continuous test of runtime correctness.

### 4.5 Metrics

Each node records token use, wall-clock time, retry count, validation rounds, and
handoff bytes. Run-level totals cover completion rate, average node duration,
budget usage, human interventions, and coverage (from F-06).

Metrics go into `manifest.metrics`. There is no separate database. Export CSV for
long-term trends.

### 4.6 Log levels and redaction

| Level | Content | Default |
|---|---|---|
| summary | Node-level state changes | Always recorded |
| detail | Tool calls, argument summaries | Recorded |
| raw | Raw child process output | Off, enabled by `--debug` |

Redaction happens before the write: environment variable values, secret patterns,
and absolute home paths. Raw child output may contain sensitive data, so it does
not enter the store by default. Keep only the last few lines.

## 5. Failure modes

- **Event flood**: high-frequency progress events fill the disk. Sample `node.progress` events.
- **Lost events**: a process crash leaves the buffer unwritten. Write each event synchronously, with a configurable fsync policy.
- **Sequence gaps**: concurrent writes leave holes. Use a single writer goroutine to keep the sequence monotonic.
- **Log leak**: raw output contains a token. Redact before the write and do not rely on post-processing.
- **Rebuild mismatch**: the state machine and the event stream become two sources of truth. Run the rebuild check as a routine check.

## 6. Acceptance criteria

- [ ] Any run can be rebuilt completely from its event stream, with zero difference against the manifest
- [ ] Every node has a started event and a terminal event, in pairs
- [ ] Redaction rules have unit tests that cover environment variables and common token formats
- [ ] A run directory copied to another machine can be read with `quad status`
- [ ] Event write throughput reaches 1000 events per second

## 7. Open questions

- Whether to align the event format directly with OpenTelemetry span semantics, or keep a native format and export
- The retention policy and default for raw logs
- The directory layout for concurrent runs (bucket by date, or a flat layout)
