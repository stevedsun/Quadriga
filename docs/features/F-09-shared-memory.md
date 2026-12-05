---
id: F-09
kind: feature
status: draft
depends_on: [F-01, F-06]
milestone: v2
---
# F-09 Shared Memory

## 1. Problem

Multi-agent work needs shared context, and memory is the easiest place to create
pollution. Who wrote an entry, which artifact it came from, when it was written,
and who replaced it. If any of these is missing, later retrieval treats a wrong
conclusion as a fact.

## 2. Goals

- Three scopes with clear read and write permissions
- Every entry carries an author and a source, so it is traceable
- Writes append. Nothing is overwritten in place.
- Retrieval results carry their source, so unsourced claims do not enter the context

## 3. Non-goals

- Not a general vector database
- Memory is not an artifact and does not take part in a gate
- No memory sharing across users

## 4. Design

### 4.1 Three scopes

| Layer | Scope | Lifetime | Write permission |
|---|---|---|---|
| run | One execution | Archived with the run | Every node in that run |
| team | Project | Across runs | Declared agents |
| user | Person | Across projects | Agents with explicit authorization |

An agent declares this in the spec:

```yaml
memory:
  read:  [run, team, user]
  write: [run, team]
```

Read is the default. Write must be enabled explicitly. This is the first gate
against memory pollution.

### 4.2 Record structure

```yaml
id: mem_01J...
scope: team
content: This customer pays freight by weight band, not by volume.
author_agent: auditor
run_id: 01J...
source:
  artifacts: [sha256:abcd...]
  message_ref: node:extract#attempt1
keywords: [customer A, freight, billing rule]
created_at: 2026-12-05T10:12:00+08:00
supersedes: null
```

`source` is required. An entry without a source can only be written to the run
layer. It cannot be promoted to team or user. This rule targets the thing that
cross-harness work loses most easily: who said it, and on what basis.

### 4.3 Writes and merging

- Writes are append-only and create a new record
- A background merge job condenses fragments into summaries. A summary must keep references to the records it merged.
- Several writers for one key: keep every version. Retrieval returns all of them and marks the conflict. Never pick one automatically.
- Deletion is soft. Keep a tombstone, so old runs do not break their references.

### 4.4 Retrieval and injection

Retrieval uses keywords plus optional vectors, filters by scope, and sorts by time
and source quality.

Injection format, when the entry enters an agent context:

```
[team] This customer pays freight by weight band, not by volume.
  source: auditor @ run 01J... (2026-12-05)
```

The author and time are mandatory. An entry without them is not injected. This is
the cheapest defense against a model treating its own guess as an established
fact.

Injection budget: 2KB per node by default. Above that, truncate in sort order and
record a `memory.truncated` event.

### 4.5 Relationship to artifacts

Memory references the artifact `sha256`, so:

- When a rerun produces a new artifact version, old memory still points to the old hash, and the history stays explainable
- To ask whether a memory entry still holds, check whether the artifact it references has been replaced

Memory does not take part in a gate, and it does not enter the F-06 validation
chain. Its job is to reduce repeated exploration, not to guarantee correctness.

### 4.6 Isolation

- Run-layer memory becomes read-only when the run ends
- The team layer is identified by the project root and is invisible across projects
- The user layer needs explicit authorization and is not read by default
- No cross-user sharing. v1 has no exception.

## 5. Failure modes

- **Memory pollution**: an agent writes a wrong conclusion into the team layer, and every later run inherits it. The response is write permission off by default, a required source, and no automatic conflict merge.
- **Context bloat**: retrieval returns too much and pushes out the task. Use the injection budget and the truncation event.
- **Stale facts**: the customer rule changed and the memory did not. Use a TTL and a "last verified" field. Down-rank and mark expired entries.
- **Broken provenance**: an artifact is deleted and the memory remains. Keep a metadata tombstone when an artifact is deleted.
- **Privacy leak**: credentials or personal data get written into memory. Scan for sensitive content before the write.

## 6. Acceptance criteria

- [ ] A record without `source` cannot be written to the team or user layer
- [ ] Every injected entry carries an author and a time in the context
- [ ] All versions of one key are retrievable, and conflicts are marked
- [ ] After an artifact is deleted, old memory references still resolve (tombstone)
- [ ] An over-budget injection writes an event and stays within the limit

## 7. Open questions

- The default TTL, and how "last verified" is refreshed (manual confirmation or automatic rerun)
- Whether memory needs reference counts for cleaning up unused team entries
- Whether vector retrieval is built in or external. Are keywords enough for v2?
