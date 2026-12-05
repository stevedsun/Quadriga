package spec

import "time"

// APIVersion is the only spec version understood by this build. Anything else
// is rejected and the user is pointed at `quad migrate`.
const APIVersion = "quadriga/v1"

// KindWorkflow is the only top-level document kind in v1.
const KindWorkflow = "Workflow"

// IDPattern is the grammar for node ids, agent ids, input ids, and output
// artifact names. Lowercase letters, digits, and hyphens; must start with a
// letter; at most 64 characters.
const IDPattern = `[a-z][a-z0-9-]{0,63}`

// Workflow is the decoded spec. Field semantics:
//
//	apiVersion / kind   document identity, strictly checked
//	metadata             name and labels
//	inputs              external input declarations, referenced as $inputs.<id>
//	agents               composable units (model, harness) referenced by nodes
//	graph                nodes and their dependency edges
//	budget               hard limits shared across the whole run
//	policies             permissions, network egress, environment allowlist
type Workflow struct {
	APIVersion string
	Kind       string
	Metadata   Metadata
	Inputs     []Input
	Agents     []Agent
	Graph      []Node
	Budget     Budget
	Policies   Policies
}

// Metadata identifies the workflow.
type Metadata struct {
	Name   string
	Labels map[string]string
}

// Input declares one external input. The id is the reference target for
// $inputs.<id>.
type Input struct {
	ID       string
	Desc     string
	Optional bool
}

// Agent is one composable unit: a (model, harness) pair plus its
// configuration. Nodes dispatch to agents by id.
type Agent struct {
	ID          string
	Adapter     string
	Model       string
	Concurrency int
	Config      map[string]string
}

// Node is one unit of work in the graph.
type Node struct {
	ID      string
	Agent   string
	Needs   []string
	In      map[string]string // argument name -> reference
	Out     map[string]Output
	Retry   Retry
	Timeout time.Duration
}

// Output is one declared artifact of a node.
type Output struct {
	Path      string
	Schema    string
	Validator string
	Required  bool
}

// Retry bounds automatic retries of a failed node.
type Retry struct {
	Max     int
	Backoff time.Duration
}

// Budget holds the four hard limits of F-05. Zero values mean "not declared";
// the runtime applies its own defaults at admission time.
type Budget struct {
	Nodes     int
	Tokens    int
	Wall      time.Duration
	ToolCalls int
}

// Policies constrains what executing agents may do.
type Policies struct {
	Permissions Permissions
	Network     Network
	Env         Env
}

// Permissions is the attenuation envelope: default grants, hard maximum.
type Permissions struct {
	Default []string
	Max     []string
}

// Network declares egress policy. Deny beats allow.
type Network struct {
	Allow []string
	Deny  []string
}

// Env is the child-process environment allowlist. Only variables listed here
// may be referenced through $env.<NAME>.
type Env struct {
	Allow []string
}
