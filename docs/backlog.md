# Quadriga Deferred Work

This file holds work that we **decided to postpone but do not want to lose**.
The design documents describe the current decisions only. Unresolved items,
postponed items, and items that need real data go here. This keeps them out of
the "Open questions" sections, where they would rot with the documents.

## Rules of use

- Only three kinds of item belong here: **decided to postpone**, **needs an external condition**, **too costly for now**
- Every item needs a trigger condition. An idea without a trigger does not enter.
- When an item is accepted, delete it here and change the feature document itself.
- Status: `Pending` / `Watching` / `Scheduled` / `Closed`

## Items

| ID | Source | Item | Trigger | Status |
|---|---|---|---|---|
| B-01 | F-02 | Generate intake backwards from a real run record | v1 collects 10 or more real runs | Pending |
| B-02 | F-01 | Multi-file spec (split by node) | One spec exceeds 400 lines | Pending |
| B-03 | F-01 | Change `out.path` to a logical name plus storage backend resolution | A remote or multi-backend store is needed | Pending |
| B-04 | F-03 | Alternative workload estimate for parallelism | Users report 3 or more misjudgments from bad estimates | Pending |
| B-05 | F-03 | Separate "process quality score" | Suitability and process review get mixed up | Pending |
| B-06 | F-04 | Diff between successive plans, with an explanation | Users start generating the same process repeatedly | Pending |
| B-07 | F-04 | Configurable planning model | One model's style becomes a clear bottleneck | Pending |
| B-08 | F-05 | Detect the parallelism limit from hardware | The default gets adjusted by hand on 5 or more machine types | Pending |
| B-09 | F-05 | Wait indefinitely in the exception state | A run needs human input across more than one day | Pending |
| B-10 | F-05 | Lease mechanism to stop two processes from taking one run | Multiple replicas or a long-running daemon arrives | Pending |
| B-11 | F-06 | Version comparison for binary artifacts | The first image or PDF artifact appears | Pending |
| B-12 | F-06 | Built-in validator set | Users hand-write the same check 3 or more times | Watching |
| B-13 | F-06 | Configurable snapshot diff threshold and calibrated defaults | The first UI snapshot artifact arrives | Pending |
| B-14 | F-07 | ACP version compatibility matrix | ACP ships a breaking upgrade | Watching |
| B-15 | F-07 | Long-lived adapter process | Startup cost exceeds 15% of end-to-end time | Pending |
| B-16 | F-07 | Session ownership for remote HTTP harnesses | The first stateful remote service is connected | Pending |
| B-17 | F-08 | Skills declare dependencies and compose | A capability combination is reused across 3 layers | Pending |
| B-18 | F-08 | Automatic choice between several implementations of one capability | The capability registry holds duplicate implementations | Pending |
| B-19 | F-08 | MCP streaming passthrough | An MCP server returns large objects | Pending |
| B-20 | F-09 | Memory TTL and how to refresh "last verified" | A stale fact in the team layer is disproved | Pending |
| B-21 | F-09 | Memory reference counts for cleanup | The team layer exceeds 2000 entries | Pending |
| B-22 | F-09 | Vector retrieval | Keyword recall measures below 70% | Pending |
| B-23 | F-10 | Align the event format with OpenTelemetry | An external observability platform must connect | Pending |
| B-24 | F-10 | Raw log retention policy | The first investigation needs the original output | Pending |
| B-25 | F-10 | Directory layout for concurrent runs | One directory holds more than 200 runs | Pending |
| B-26 | F-11 | Multi-person approval | A compliance case needs two reviewers | Pending |
| B-27 | F-11 | Static policy analyzer (preview required permissions) | Permission configuration becomes the main source of errors | Pending |
| B-28 | README | Web UI | Every v2 feature has landed | Scheduled (v3) |
| B-29 | README | Distributed scheduling (across machines) | One machine runs out of resources | Pending |
| B-30 | README | Skill marketplace | 10 or more external contributors | Pending |
| B-31 | README | Turn a successful path into a reusable skill | v2 has enough repeated run samples | Scheduled (v3) |

## Detailed items

### B-01 Generate intake backwards from a real run record

**What it is**: take the execution trace of one real task (command history,
output files, blockers, manual edits) and turn it into the structured intake that
F-03 needs. The user confirms and corrects the result instead of filling a form
from scratch.

**Why it is worth doing**: manual intake has two known defects. First, users omit
acceptance criteria, and those are the signal that boundary detection depends on
most. Second, people describe the process they believe they follow, which differs
systematically from the process they actually follow. A run record contains both.

**Why it is postponed**: we need real run data first. The v1 run directory (F-10)
already collects commands, artifacts, and events. Once enough samples exist, a
design based on them will be more reliable than guessing fields now.

**Future form**: `quad intake --from-run <run-id>` prints a draft intake plus a
list of items for human confirmation. It joins `quad plan` into one pipeline.

**Prerequisites**: F-10 is stable. At least 10 real runs exist. We know which
signals are available. The event stream has some of them. The command history
may not.

**Estimate**: 3 to 5 days, not counting data collection.

## Rejected (kept to avoid repeat discussion)

| Idea | Reason for rejection |
|---|---|
| Embed the agent loop in Go | Poor dynamic behavior, hard to write plugins, conflicts with process isolation |
| Use an LLM as the only scheduler | Unpredictable paths, no audit trail, uncontrolled cost |
| Let a model judge be the only gate for artifacts | It can be persuaded, which means there is no acceptance check |
| Share memory across users | Permission and privacy boundaries do not converge. v1 has no exception. |
