---
id: F-11
kind: feature
status: draft
depends_on: [F-05, F-07]
milestone: v0–v2
---
# F-11 Policy and Safety

## 1. Problem

An orchestration framework puts several processes with tool-calling ability in one
place. The authorization surface multiplies. One prompt injection can make a child
agent call a tool it must not have. A writable validator can break the whole
deterministic chain.

## 2. Goals

- Permissions only shrink. A child agent's permission is exactly the intersection of the parent and the node declaration.
- Validators and policy files are read-only for the executing agent
- Credentials never pass through the child process environment
- Critical actions have an audit trail and a human approval path

## 3. Non-goals

- No enterprise IAM
- No host-level intrusion detection
- No guarantee about the internal behavior of a third-party harness. This feature constrains the boundary the harness can see.

## 4. Design

### 4.1 Permission attenuation

```yaml
policies:
  permissions:
    default: [fs:read]
    max:     [fs:read, fs:write:workdir, net:none]
```

Rule:

```
effective child permission = parent permission ∩ node declaration ∩ policy maximum
```

An operation whose intersection is empty is denied. No node can obtain a
permission its parent lacks by declaring it. Code enforces this rule, and
configuration cannot bypass it.

File system permissions are split by path domain: `workdir` is writable,
`artifacts` is read-only, `checks` is read-only, and `secrets` is invisible.

### 4.2 Read-only protection

| Object | Permission | Reason |
|---|---|---|
| validator and schema | Read-only | Otherwise an agent rewrites the check and passes any output |
| policy files | Read-only | Otherwise an agent grants itself more permission |
| artifacts of other nodes | Read-only | Prevents cross-node tampering |
| own workdir | Read and write | Normal execution needs it |

Implement this with mount permissions or file ownership. Do not rely on agent
discipline.

### 4.3 Credentials

- Credentials exist only in the control plane
- The child environment is an allowlist and inherits nothing by default
- The MCP proxy injects credentials at the last hop of a call
- Logs and events are always redacted

### 4.4 Network

Off by default. Enabled per node, down to a domain or a CIDR:

```yaml
network:
  allow: [api.example.com:443]
  deny:  ["*"]
```

Deny beats allow. Validate the DNS resolution too, which blocks bypasses such as
DNS rebinding.

### 4.5 Human approval

A declarative gate that can block for a long time:

```yaml
- id: approve
  type: human
  message: Confirm the extracted freight rules
  approvers: [owner]
  timeout: 24h
  on_timeout: fail
```

Approval requests and results enter the event stream. The approver sees the
artifact snapshot hash, so the artifact cannot be replaced after approval.

A question that a worker raises during execution goes through the F-05
collaboration channel. The policy in this section decides whether the host may
answer it automatically.

### 4.6 Threat model

| Threat | Path | Mitigation |
|---|---|---|
| Prompt injection escalation | An upstream artifact contains instructions that make a downstream node call a tool | Tool allowlist + permission attenuation + artifact source marking |
| Validator tampering | An agent rewrites `checks/` | Read-only mount + record the validator hash on every run |
| Path traversal | An artifact path contains `..` | Path normalization + root directory jail |
| Memory pollution | Wrong facts are written to the team layer | Explicit write permission + required source + conflicts kept |
| Credential leak | Environment variables or logs | Allowlist + last-hop injection + redaction before write |
| Resource exhaustion | Unlimited child processes or large files | Budget gate + file size limit + process count limit |
| Recursive delegation | An agent starts another orchestration | Depth limit + budget inheritance |

### 4.7 Audit

Every permission decision, approval, and denial writes an event. It records the
subject (run, node, agent), the action, the object, the result, and the rule
behind it. The audit log lives with the run directory and the agent cannot modify
it.

## 5. Failure modes

- **A permission model that is too loose**: the default grants too much and later cannot be reduced. Start from least privilege and enable on demand.
- **Read-only protection bypassed**: through a symlink or a workdir escape. Resolve every path with realpath before the check.
- **Approval fatigue**: too many approval points make users click through without reading. Reserve human approval for irreversible and costly actions.
- **Unreadable policy**: complex rules that users cannot follow. `quad explain-policy <node>` expands the effective permissions.

## 6. Acceptance criteria

- [ ] No node can obtain a permission its parent lacks (verified with an escalation case matrix)
- [ ] The executing agent cannot write to `checks/` or to policy files
- [ ] No secret appears in a child process environment (asserted with a process environment check)
- [ ] All path traversal cases are rejected
- [ ] Every permission denial has an audit event

## 7. Open questions

- Whether approval needs multi-person sign-off
- Whether policy needs a static analyzer that reports the permissions a graph will actually need, before the run
