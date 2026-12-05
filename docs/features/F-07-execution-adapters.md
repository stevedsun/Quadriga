---
id: F-07
kind: feature
status: draft
depends_on: []
milestone: v0
---
# F-07 Execution Adapters

## 1. Problem

The framework must orchestrate a set of harnesses that already exist: Claude Code,
Codex, many CLI tools, and HTTP models. Their tools, state, permission semantics,
and event formats all differ. The control plane cannot hard-code logic for each
one. It needs a stable protocol boundary.

Go plugins do not carry user extensions well. A process boundary solves both the
heterogeneity problem and the language binding problem.

## 2. Goals

- Connect any harness through one protocol, with process isolation
- Capabilities that a plugin declares and a probe can verify, used at admission
- A managed lifecycle: start, handshake, dispatch, heartbeat, cancel, reap
- Errors that map to the unified node state

## 3. Non-goals

- No agent loop embedded in Go
- No unified prompt style across harnesses
- No model routing (routing is declared in the spec)

## 4. Design

### 4.1 Three connection methods

| Method | Fits | Trait |
|---|---|---|
| ACP (Agent Client Protocol) | Harnesses with native ACP support | Preferred. Structured events and permission negotiation. |
| CLI wrapper | Tools with only a command line | General. Relies on exit codes and file conventions. Weaker capabilities. |
| HTTP | OpenAI-compatible endpoints and remote services | No local process. Needs extra state management. |

Priority: ACP, then CLI, then HTTP. A combination with insufficient capability is
rejected at admission. There is no silent downgrade.

### 4.2 Capability tags

An adapter must declare these. The runtime uses them at admission:

| Tag | Meaning | Effect when missing |
|---|---|---|
| `stateful` | Continues a session across calls | Cannot serve a graph that reuses one session across nodes |
| `file_access` | Reads and writes the work directory | Artifacts must go through stdout, so size is limited |
| `streaming` | Streams output | No live progress, only the final state |
| `cancellation` | Supports cooperative cancel | Only a hard kill, with higher side-effect risk |
| `tool_allowlist` | Restricts tools per call | No fine-grained authorization |
| `structured_output` | Supports a JSON schema constraint | Artifacts need extra parsing and tolerance |
| `heartbeat` | Reports liveness during the run | Long tasks can only use a timeout |

`quad adapter probe <name>` measures actual capabilities and warns when they
differ from the declaration.

### 4.3 Lifecycle

```mermaid
sequenceDiagram
    participant R as Runtime
    participant A as Adapter
    participant H as Harness process
    R->>A: spawn(config)
    A->>H: start
    H-->>A: handshake(capabilities)
    A-->>R: ready(capabilities)
    R->>A: dispatch(node, inputs, budget)
    A->>H: execute
    H-->>A: event(progress) [optional]
    H-->>A: result(artifacts, usage)
    A-->>R: node.completed
    R->>A: cancel() [timeout or user stop]
    A->>H: SIGTERM → grace period → SIGKILL(process group)
```

Handshake timeout is 30s. Heartbeat interval is 15s and optional. The grace
period is 10s.

### 4.4 Dispatch contract

The adapter receives a self-contained input:

```json
{
  "run_id": "...",
  "node_id": "check",
  "attempt": 1,
  "workdir": "/runs/<id>/work/check",
  "inputs": [{"name": "rows", "path": "...", "sha256": "..."}],
  "outputs": [{"name": "report", "path": "artifacts/report.md", "schema": "..."}],
  "instructions": "...",
  "limits": {"wall": "20m", "tokens": 200000},
  "idempotency_key": "..."
}
```

Every path is already materialized. The adapter does not resolve references like
`$nodes.x`. The control plane resolves them first.

### 4.5 Result and error mapping

| Adapter outcome | Node state |
|---|---|
| Normal exit and the artifact exists | completed (still needs the F-06 validation) |
| Non-zero exit with a retryable error code | exception |
| Non-zero exit, not retryable | failed |
| Timeout or lost heartbeat | exception (first time) → failed (retries exhausted) |
| Protocol error or handshake failure | rejected |
| Cancelled | cancelled |

The adapter translates its own error codes into the common classes. The
translation table lives inside the adapter and not in the core.

### 4.6 Sandbox: bubblewrap

v0 uses bubblewrap (`bwrap`) for process isolation. It needs no root, ships as one
binary, and starts in milliseconds. The local host (Debian 13 / WSL2, bwrap
0.11.0) has a working unprivileged user namespace.

Baseline policy:

```bash
bwrap \
  --die-with-parent --new-session \
  --unshare-all --unshare-user --disable-userns \
  --cap-drop ALL \
  --clearenv \
  --ro-bind /usr /usr \
  --ro-bind-try /bin /bin --ro-bind-try /sbin /sbin \
  --ro-bind-try /lib /lib --ro-bind-try /lib64 /lib64 \
  --ro-bind /etc/ssl /etc/ssl \
  --proc /proc --dev /dev --tmpfs /tmp \
  --bind "$WORKDIR" /work \
  --ro-bind "$CHECKS" /checks \
  --ro-bind "$ARTIFACTS" /artifacts \
  --chdir /work \
  --setenv PATH /usr/local/bin:/usr/bin:/bin \
  --setenv HOME /work \
  /bin/sh -c "$CMD"
```

Key points:

- `--unshare-all` isolates net, pid, ipc, uts, and cgroup. There is no external network by default.
- `--unshare-all` does **not** include the user namespace. Add `--unshare-user` explicitly, or `--disable-userns` fails with `requires --unshare-user`.
- `--die-with-parent` plus the PID namespace reaps the whole group when the parent dies, with no orphans
- `--clearenv` then `setenv` from an allowlist. Credentials cannot leak.
- `/checks` and `/artifacts` are mounted read-only, which implements the F-11 read-only protection
- `--cap-drop ALL` leaves the process with no capabilities
- On merged-/usr systems, `/bin` and `/sbin` are symlinks. A missing bind produces `execvp /bin/sh: No such file or directory`. `--ro-bind-try` covers it.

Measured result on the local host (WSL2 / Debian 13 / bwrap 0.11.0):

| Check | Result |
|---|---|
| User | `uid=1000`, not root |
| Capabilities | `CapEff: 0000000000000000` |
| Environment | Host secret does not leak (`leak=[]`) |
| Work directory | Writable |
| `/usr` | Read-only |
| Network | No network interface, external hosts unreachable |

Known limits, and how to close them:

| Limit | Fix | Stage |
|---|---|---|
| No CPU or memory limit | cgroup v2 (`systemd-run --user --scope -p MemoryMax=...`) | v0 |
| No syscall filter | `--seccomp` profile | v2 |
| Linux only | macOS uses `sandbox-exec`. Native Windows uses WSL or Job Objects. | v2 |
| Depends on unprivileged userns | Probe `unshare -Ur true` at startup and give a clear message on failure | v0 |

Host compatibility note: Ubuntu 23.10 and later enable
`kernel.apparmor_restrict_unprivileged_userns` by default, and bwrap then fails
directly. Probe at startup. Do not assume it works.

Network: when enabled, use `--share-net`. A domain allowlist is not possible
inside the container. A proxy on the control plane implements it, and the child
points `HTTP(S)_PROXY` at that proxy.

The sandbox is abstracted as a `Sandbox` interface. v0 implements the bubblewrap
driver only.

## 5. Failure modes

- **Adapter leaks resources**: the child exits but file handles or ports stay open. Reap the process group and the temporary directory together.
- **False capability declaration**: the adapter claims stateful but is not. Trust the probe result. The declaration is a hint only.
- **Fragile CLI wrappers**: parsing output with a regex breaks on the next tool upgrade. Push ACP first. Keep CLI as a fallback.
- **Environment differences**: WSL, macOS, and Linux handle process signals differently. Cancel logic needs platform branches and tests.
- **Credential passthrough**: a missing allowlist entry leaks a token. Deny by default and allow explicitly.

## 6. Acceptance criteria

- [ ] Three real harnesses, including one CLI wrapper, complete a full dispatch and cancel
- [ ] After a cancel, the process group is fully reaped within 10s with no residue
- [ ] Every error mapping has an integration test
- [ ] A probe result that differs from the declaration produces a clear warning
- [ ] An adapter crash does not affect the control plane

## 7. Open questions

- How to stay compatible as ACP evolves. Do we need a minimum common set for capability negotiation?
- Whether to support a long-lived adapter process to save startup cost, and how that trades off against isolation
- Who owns session state for a remote HTTP harness
