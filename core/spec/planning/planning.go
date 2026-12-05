// Package planning implements F-04, harness planning: turning a validated
// intake plus its F-03 analysis report into an executable spec.
//
// The plan runs in the order the feature document fixes:
//
//	① Skeleton  — a pure function of the intake. Boundaries become node
//	             cuts, artifact flow becomes edges, verify becomes schema or
//	             validator, permissions become policies. Byte-identical for
//	             the same input.
//	② Completion — constrained suggestions fill structural slots only
//	             (backend, responsibility text, merges of weak boundaries,
//	             budget). Every suggestion passes the hard-constraint table
//	             (F-04 4.2); a violation is rejected with an event.
//	③ Overrides — the user's word beats every suggestion, with a warning on
//	             each conflict and an audit entry on every forced merge.
//	④ Re-check  — the rendered spec must pass F-01 validation, warnings
//	             included, before anything is written.
//
// Stage ② has no built-in model (a global non-goal): the completion arrives
// as constrained JSON through a file, produced by any model the user chooses.
// The constraint layer is what makes that safe.
package planning

import (
	"fmt"
	"time"

	"github.com/stevedsun/quadriga/core/spec/analysis"
	"github.com/stevedsun/quadriga/core/spec/intake"
)

// Event types. plan.rejected is the F-04 4.2 contract: every constraint
// violation records one. The audit list is separate: forced merges are not
// rejections, they are accepted-with-a-trail.
const (
	EventRejected   = "plan.rejected"   // a suggestion violated a hard constraint
	EventMerged     = "plan.merged"     // a merge suggestion or override was applied
	EventDowngraded = "plan.downgraded" // a required artifact without a schema became optional
	EventUnresolved = "plan.unresolved" // a tool or skill has no registry entry, so it stays out of the spec
	EventRaised     = "plan.raised"     // a budget draft below the skeleton floor was raised
	EventForced     = "plan.forced"     // audit: a merge crossed an R2/R6 boundary with --force
)

// Event is one decision the planning layer made on the user's behalf. Events
// travel in plan.json so a review can see what the model tried and what the
// deterministic layer did about it.
type Event struct {
	Type   string `json:"type"`
	Target string `json:"target"`
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// Warning is a non-fatal notice to the reviewing user.
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Rename records every id the planner had to adapt to the spec grammar
// (lowercase letters, digits, dashes). The source of truth stays the intake;
// a rename never changes meaning, only spelling.
type Rename struct {
	Kind string `json:"kind"` // "node" | "output" | "input"
	From string `json:"from"`
	To   string `json:"to"`
}

// Output is one declared artifact of a planned node. FromStep is the
// rationale anchor: the step whose out declaration produced it.
type Output struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Schema    string `json:"schema,omitempty"`
	Validator string `json:"validator,omitempty"`
	Required  bool   `json:"required"`
	FromStep  string `json:"from_step"`
}

// InRef is one input reference of a planned node. FromStep is the producing
// step's id: the edge's rationale anchor.
type InRef struct {
	Arg      string `json:"arg"`
	Ref      string `json:"ref"` // $inputs.<id> or $nodes.<id>.out.<name>
	Kind     string `json:"kind"` // "input" | "node"
	FromStep string `json:"from_step,omitempty"`
	Artifact string `json:"artifact,omitempty"` // the intake artifact name, before any rename
}

// Node is one planned unit of work: a run of intake steps that no boundary
// split. Steps is the node's `because`: every generated field points back
// there (F-04 4.3).
type Node struct {
	ID               string   `json:"id"`
	Steps            []string `json:"steps"`
	Backend          string   `json:"backend,omitempty"` // adapter suggestion or override
	Model            string   `json:"model,omitempty"`
	Responsibilities string   `json:"responsibilities,omitempty"` // stage ② text; review only
	Permissions      []string `json:"permissions,omitempty"`       // must exist in the intake
	Tools            []string `json:"tools,omitempty"`             // suggestions; the spec takes none until F-08
	Skills           []string `json:"skills,omitempty"`
	Outputs          []Output `json:"outputs"`
	In               []InRef  `json:"in,omitempty"`
	Needs            []string `json:"needs,omitempty"` // derived from In; never ordering-only
	Notes            []string `json:"notes,omitempty"`
}

// Input is one workflow input: either a declared global input or an artifact
// produced at a human gate (R6). The latter enters as a required input: the
// run cannot pass the gate for the user.
type Input struct {
	ID       string `json:"id"`
	Desc     string `json:"desc,omitempty"`
	Optional bool   `json:"optional,omitempty"`
	Source   string `json:"source"` // "global:<name>" or "human-gate:<step-id>"
}

// HumanGate is one human checkpoint of the intake, carried over so the plan
// output names the work that stays with a person.
type HumanGate struct {
	Step       string   `json:"step"`
	Title      string   `json:"title"`
	Produces   []string `json:"produces"`             // artifact names, as written in the intake
	ConsumedBy []string `json:"consumed_by,omitempty"` // node ids that read one of them
}

// Budget is the plan's hard-limit draft. BudgetEstimate is the skeleton
// floor; Budget never falls below it (F-04 4.2, last table row).
type Budget struct {
	Nodes     int    `json:"nodes"`
	Tokens    int    `json:"tokens"`
	Wall      string `json:"wall,omitempty"`       // Go duration string, "" = not declared
	ToolCalls int    `json:"tool_calls,omitempty"` // 0 = not declared
}

// Plan is the planning result: the machine-readable shape of plan.json plus
// everything the renderers need.
type Plan struct {
	Name          string          `json:"name"`
	IntakeDigest  string          `json:"intake_digest"`
	WeightVersion string          `json:"weight_version"`
	Verdict       analysis.Verdict `json:"verdict"`
	Nodes         []Node           `json:"nodes"`
	Inputs        []Input          `json:"inputs"`
	HumanGates    []HumanGate      `json:"human_gates"`
	Permissions   struct {
		Default []string `json:"default"` // granted to every node: the intersection
		Max     []string `json:"max"`     // the envelope: the union
	} `json:"permissions"`
	BudgetEstimate Budget    `json:"budget_estimate"`
	Budget         Budget    `json:"budget"`
	Events         []Event   `json:"events"`
	Warnings       []Warning `json:"warnings"`
	Audit          []Event   `json:"audit"`
	Renames        []Rename  `json:"renames"`

	// Boundaries travel with the plan so merge vetoes (R2, R6) can be
	// re-checked without recomputing the analysis. They are already in
	// analysis.json; duplicating them in plan.json adds nothing.
	Boundaries []analysis.Boundary `json:"-"`

	// stepOrder / stepHuman / steps index the intake for the renderers and
	// merge checks. Unexported: skeleton bookkeeping, not plan output.
	stepOrder []string
	stepHuman map[string]bool
	steps     []intake.Step
}

// Node finds a node by id, or nil.
func (p *Plan) Node(id string) *Node {
	for i := range p.Nodes {
		if p.Nodes[i].ID == id {
			return &p.Nodes[i]
		}
	}
	return nil
}

// rename records an id adaptation unless the spelling already matched.
func (p *Plan) rename(kind, from, to string) {
	if from != to {
		p.Renames = append(p.Renames, Rename{Kind: kind, From: from, To: to})
	}
}

// note appends a note to a node, keeping the first occurrence.
func (n *Node) note(s string) {
	for _, x := range n.Notes {
		if x == s {
			return
		}
	}
	n.Notes = append(n.Notes, s)
}

// recomputeNeeds rebuilds a node's needs from its in references, sorted. The
// skeleton never creates an ordering-only edge: every needs entry must be
// backed by a consumed artifact, or F-01's strict validation flags it.
func (n *Node) recomputeNeeds() {
	seen := map[string]bool{}
	var needs []string
	for _, r := range n.In {
		if r.Kind != "node" {
			continue
		}
		id := refNodeID(r.Ref)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		needs = append(needs, id)
	}
	sortStrings(needs)
	n.Needs = needs
}

// refNodeID extracts the node id from a $nodes.<id>.out.<name> reference.
// The reference is planner-built and always well formed; an empty return
// means the caller handed over something the skeleton never writes.
func refNodeID(ref string) string {
	const prefix = "$nodes."
	if len(ref) <= len(prefix) || ref[:len(prefix)] != prefix {
		return ""
	}
	rest := ref[len(prefix):]
	for i := 0; i < len(rest); i++ {
		if rest[i] == '.' {
			return rest[:i]
		}
	}
	return ""
}

// sortStrings sorts in place; needs and permissions render sorted so the
// skeleton is byte-stable.
func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

// errf builds the plan-level error. Planning refusals are content problems:
// the intake or the override is wrong, not the command line.
func errf(format string, args ...any) error {
	return fmt.Errorf("plan: "+format, args...)
}

// step finds an intake step by id.
func (p *Plan) step(id string) (intake.Step, bool) {
	for _, s := range p.steps {
		if s.ID == id {
			return s, true
		}
	}
	return intake.Step{}, false
}

// stepActorLLM reports whether the step ran on a model: its node may retry.
func (p *Plan) stepActorLLM(id string) bool {
	s, ok := p.step(id)
	return ok && s.Actor == intake.ActorLLM
}

// stepDuration reads a step's declared duration, 0 when absent.
func (p *Plan) stepDuration(id string) time.Duration {
	s, ok := p.step(id)
	if !ok {
		return 0
	}
	d, err := time.ParseDuration(s.Duration)
	if err != nil || d <= 0 {
		return 0
	}
	return d
}

// nextStep returns the step id that follows id in the intake, or "".
func (p *Plan) nextStep(id string) string {
	for i, s := range p.stepOrder {
		if s == id && i+1 < len(p.stepOrder) {
			return p.stepOrder[i+1]
		}
	}
	return ""
}

// machineStep reports whether the step became part of a node.
func (p *Plan) machineStep(id string) bool {
	return !p.stepHuman[id]
}
