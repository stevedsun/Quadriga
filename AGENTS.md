# Working in this repository

Instructions for coding agents. A human can follow them too.

## What this is

Quadriga orchestrates several agent harnesses. Design decisions live in
`docs/features/`. Defects live in `docs/bugs/`. Code is the implementation of
those decisions, never the other way round.

## Commands

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
go run ./tools/doccheck          # are the status claims true?
go run ./tools/doccheck --write  # sync acceptance checkboxes with results
go run ./tools/doccheck --json   # for a program
```

`doccheck` runs every verify command. It takes a few seconds because the test
suite is small. Run it before saying a task is done.

## Layout

| Path | Contents |
|---|---|
| `cmd/quad/` | CLI shell: argument parsing, output, exit codes |
| `core/spec/` | spec loading, L1/L2 validation, static analysis |
| `core/spec/intake/` | F-02 intake parsing and refinement levels |
| `internal/repocheck/` | tests for claims about the repository itself |
| `tools/doccheck/` | the status checker |
| `docs/features/` | design decisions, one file per feature |
| `docs/bugs/` | defects, one file per defect |

## Status is checked, not declared

Every document starts with YAML front matter:

```yaml
---
id: BUG-02
kind: bug
status: fixed
verify: go test ./core/spec -run TestOptionalOutputWithoutPathStaysValid
---
```

A feature uses `status: draft | in-review | final | implemented` and lists its
acceptance criteria as task items, each carrying the command that decides it:

```markdown
- [ ] All L1 and L2 errors point to `steps[i].field` <!-- verify: go test ./core/spec/intake -run TestErrorsPointToFieldPaths -->
- [ ] A 5-step process takes 10 minutes for a new user <!-- verify: none -->
```

What `go run ./tools/doccheck` enforces:

- `status: fixed` requires a passing `verify` command.
- `status: open` with a passing `verify` is an error. The status is stale.
- `status: implemented` requires every criterion to have a command or
  `none`, at least one real command, and all of them passing.
- The `[ ]` / `[x]` marks must match the command result. `--write` fixes them.
- Ids match file names, and `feature:` / `depends_on:` point at real documents.

`verify: none` marks a criterion a machine cannot decide. List those in the pull
request or the commit message so a human confirms them.

## Rules for changes

1. **One bug, one commit, the id in the message**: `fix(spec): reject required
   artifact without path (BUG-02)`. It keeps `git log --grep BUG-02` useful and
   makes a regression bisectable.
2. **Behavior change means document change.** If you change what the code does,
   update the document that states the behavior, and the criterion that proves it.
3. **Never set a status to satisfy CI.** Fix the code, or change the criterion
   and explain why in the commit.
4. **`core/` holds no business nouns.** CI scans for spreadsheet, freight,
   customer, and similar words. They belong in a plugin.
5. **Docs state decisions.** When code and a document disagree, one of them is a
   bug. Decide which, then make them agree in the same change.
6. **Prefer the smallest change that makes a check pass.** A check that can be
   satisfied by a larger change is usually a check worth tightening first.

## When adding a feature document

1. Create `docs/features/F-NN-name.md` with `status: draft`.
2. Fill sections 1–7: problem, goals, non-goals, design, failure modes,
   acceptance criteria, open questions.
3. Give every acceptance criterion a command, or mark it `none`.
4. Do not touch `docs/features/README.md` unless the index itself is wrong: the
   front matter is the status, the index is not.

## When fixing a bug document

1. Write the failing test first. It is the `verify` command.
2. Fix the code.
3. Set `status: fixed` only after the command passes.
4. Run `go run ./tools/doccheck --write` to update any checkbox the fix flipped,
   then `go run ./tools/doccheck` to confirm.
