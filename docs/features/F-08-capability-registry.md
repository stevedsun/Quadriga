---
id: F-08
kind: feature
status: draft
depends_on: [F-01]
milestone: v2
---
# F-08 Capability Registry (Skills and MCP)

## 1. Problem

Several agents need to share some capabilities, and each agent must also maintain
private ones. If every agent connects its own MCP servers and installs its own
skills, three problems appear: an uncontrolled authorization surface, version
drift, and no single point for audit.

## 2. Goals

- Three skill scopes with a fixed resolution order and explicit handling of name conflicts
- One MCP proxy owned by the control plane, so child processes never connect directly
- Version pinning for reproducible runs
- On-demand loading to control context cost

## 3. Non-goals

- No skill marketplace (revisit in v3)
- No MCP server implementation. This feature connects and governs them.
- No promise that every skill works on every backend

## 4. Design

### 4.1 Skill scopes

| Layer | Location | Lifetime | Typical use |
|---|---|---|---|
| private | `agents/<name>/skills/` | Follows the agent definition | A process specific to that role |
| team | `<project>/.quadriga/skills/` | Follows the project | Conventions shared inside a project |
| global | `~/.quadriga/skills/` | Across projects | Capabilities one person uses often |

Resolution order is `private → team → global`. The first match wins.

A name collision policy must be explicit. The default is `reject`:

```yaml
skills:
  mode: extend          # replace | extend | reject
  list: [team/excel-parse]
```

| Mode | Behavior |
|---|---|
| reject (default) | The same name in several layers is an error. The user must disambiguate. |
| replace | The higher layer fully replaces the lower one |
| extend | Concatenate higher first, then lower. Warn when instructions conflict. |

Why reject by default: silent replacement is the hardest class of problem to
diagnose in a system like this.

### 4.2 Loading and disclosure

Two-stage loading:

1. **Index**: inject only name, description, and trigger conditions into the system prompt
2. **Body**: read on demand after a trigger condition matches

The index targets a size below 4KB. Above that, trim by usage frequency and warn.

A skill is a file, not code: Markdown plus an optional script directory. Scripts
run as separate processes and never inside the control plane.

### 4.3 MCP proxy

```yaml
mcp:
  servers:
    - name: s3
      transport: stdio
      command: mcp-server-s3
      secrets: [AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY]
      allow_tools: [list_objects, get_object]
      rate_limit: 30/m
```

The control plane holds the connection. An agent uses the server indirectly
through a tool call that the control plane forwards:

```
Agent process ──tool.call──▶ Control plane ──▶ MCP Server
                               │
                               ├─ tool allowlist check (per agent)
                               ├─ rate limit
                               ├─ audit log (who, when, argument summary)
                               └─ result trimming and truncation
```

The benefit is a single point for authorization, rate limiting, and audit. The
cost is that the control plane becomes a forwarding bottleneck. Concurrent
forwarding and streaming passthrough mitigate it.

### 4.4 Version pinning

`quadriga.lock` fixes:

- The content hash of every skill
- The version and tool-list hash of every MCP server
- The adapter versions

With `quad validate --frozen`, a lock file that disagrees with the spec fails the
check. This makes the key dependencies of a run reproducible, and it prevents a
silent upstream skill change from altering behavior.

### 4.5 Matching capabilities to agents

An agent declares the tools and skills it needs. Admission checks them:

- Every referenced skill resolves, and its version satisfies the request
- Every referenced MCP tool is in that agent's allowlist
- The adapter capability is sufficient. For example, an agent that needs `tool_allowlist` cannot use a backend that only offers file access.

A failed check rejects the node before scheduling. The node never runs.

## 5. Failure modes

- **Skill bloat**: the global library grows until the index exceeds its budget. Clean up periodically and track usage frequency.
- **MCP single point of failure**: if the control-plane forwarder dies, every agent dies with it. Add timeouts, a circuit breaker, and degradation to "tool unavailable".
- **Credential leak**: an agent process can read secrets. Keep credentials in the control plane only, and inject them at the moment of the call.
- **Version drift**: a team skill changes and old runs cannot reproduce. Rely on the lock file and content hashes.
- **Tool description injection**: an MCP server can return a tool description with malicious instructions. Mark the source before the description enters the context.

## 6. Acceptance criteria

- [ ] A name in three layers is an error by default. All three modes have unit tests.
- [ ] Every MCP call has an audit record traceable to an agent and a run
- [ ] An oversized index warns and suggests what to trim
- [ ] `--frozen` detects any change to a skill's content
- [ ] An agent process cannot read secrets directly (verified with a process environment check)

## 7. Open questions

- Whether skills may declare dependencies on each other and compose
- Whether a capability score should pick automatically between several implementations of one capability
- How to implement MCP streaming passthrough over stdio transport
