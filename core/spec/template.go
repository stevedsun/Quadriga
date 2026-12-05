package spec

// InitTemplate is the minimal spec written by `quad init`. It deliberately
// uses neutral names: the core must not contain business nouns, and that
// includes the examples it generates. The template always validates clean.
const InitTemplate = `apiVersion: quadriga/v1
kind: Workflow
metadata:
  name: example-workflow
  labels: {}

inputs: []

agents:
  - id: worker
    adapter: example
    model: default
    concurrency: 1

graph:
  - id: produce
    agent: worker
    needs: []
    in: {}
    out:
      result:
        path: artifacts/result.md
        required: true
    retry:
      max: 1
      backoff: 30s
    timeout: 20m

budget:
  nodes: 8
  tokens: 2000000
  wall: 60m
  tool_calls: 2000

policies:
  permissions:
    default: [fs:read]
    max: [fs:read, fs:write:workdir]
  network:
    allow: []
    deny: ["*"]
  env:
    allow: []
`
