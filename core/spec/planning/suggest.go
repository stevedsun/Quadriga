package planning

import (
	"fmt"
	"strings"
	"time"
)

// Suggestions is the stage ② input: constrained JSON produced by any model
// the user chooses. The planner takes it or leaves it — it never trusts it.
// A suggestion that names an unknown node, or violates one row of the
// hard-constraint table (F-04 4.2), is rejected with a plan.rejected event
// and the skeleton stands.
type Suggestions struct {
	Nodes   []NodeSuggestion   `json:"nodes"`
	Merges  []MergeSuggestion  `json:"merges"`
	Budget  *BudgetSuggestion  `json:"budget"`
}

// NodeSuggestion fills the structural slots of one planned node.
type NodeSuggestion struct {
	Node             string                `json:"node"`
	Responsibilities string                `json:"responsibilities"`
	Backend          string                `json:"backend,omitempty"`
	Model            string                `json:"model,omitempty"`
	Permissions      []string              `json:"permissions,omitempty"`
	Tools            []string              `json:"tools,omitempty"`
	Skills           []string              `json:"skills,omitempty"`
	Artifacts        []ArtifactSuggestion  `json:"artifacts,omitempty"`
}

// ArtifactSuggestion adds one artifact to a node's outputs.
type ArtifactSuggestion struct {
	Name     string `json:"name"`
	Format   string `json:"format,omitempty"`
	Schema   string `json:"schema,omitempty"`
	Required bool   `json:"required"`
}

// MergeSuggestion proposes merging two nodes.
type MergeSuggestion struct {
	Nodes  []string `json:"nodes"`
	Reason string   `json:"reason,omitempty"`
}

// BudgetSuggestion proposes the budget draft.
type BudgetSuggestion struct {
	Nodes     int    `json:"nodes,omitempty"`
	Tokens    int    `json:"tokens,omitempty"`
	Wall      string `json:"wall,omitempty"`
	ToolCalls int    `json:"tool_calls,omitempty"`
}

// ApplySuggestions runs the hard-constraint table over every suggestion
// (F-04 4.2) and applies what survives. Rejections are events in plan.json,
// never silent. The table, row by row:
//
//	a permission absent from the intake   → reject the suggestion
//	merging across an R2 or R6 boundary    → reject the suggestion
//	a required artifact with no schema     → downgrade it to optional
//	a tool or skill                        → unresolved: the capability
//	                                         registry (F-08) does not exist
//	                                         yet; keep it out of the spec
//	a budget below the skeleton floor      → raise it to the floor
//
// Everything a suggestion may not do (add nodes, change the graph, widen
// permissions) is not representable in the input shape at all — the closure
// is the first line of defense, the checks above the second.
func ApplySuggestions(p *Plan, s *Suggestions) {
	if s == nil {
		return
	}
	for _, ns := range s.Nodes {
		applyNodeSuggestion(p, ns)
	}
	for _, ms := range s.Merges {
		applyMergeSuggestion(p, ms)
	}
	if s.Budget != nil {
		applyBudgetSuggestion(p, s.Budget)
	}
}

// applyNodeSuggestion fills one node's structural slots.
func applyNodeSuggestion(p *Plan, ns NodeSuggestion) {
	n := p.Node(ns.Node)
	if n == nil {
		p.reject(ns.Node, "unknown_node", "the plan has no node %q", ns.Node)
		return
	}
	n.Responsibilities = ns.Responsibilities
	if ns.Backend != "" {
		n.Backend = ns.Backend
	}
	if ns.Model != "" {
		n.Model = ns.Model
	}

	// Row 1: a permission absent from the intake is rejected whole. The
	// intake's own step permissions already shape the policy envelope; a
	// suggestion may restate them, never widen them.
	if len(ns.Permissions) > 0 {
		allowed := p.stepPermissions(n)
		var foreign []string
		for _, perm := range ns.Permissions {
			if !allowed[perm] {
				foreign = append(foreign, perm)
			}
		}
		if len(foreign) > 0 {
			p.reject(n.ID, "permission_not_in_intake",
				"suggested permissions %v are absent from the steps behind node %q; the intake is the only permission source",
				foreign, n.ID)
		} else {
			n.Permissions = appendCopySorted(ns.Permissions)
		}
	}

	// Row 4: tools and skills stay suggestions until the capability registry
	// exists. They are recorded for review and never enter the spec.
	if len(ns.Tools) > 0 || len(ns.Skills) > 0 {
		n.Tools = ns.Tools
		n.Skills = ns.Skills
		p.event(EventUnresolved, n.ID, "no_capability_registry",
			"tools and skills stay out of the spec until the capability registry lands (F-08)")
	}

	// Row 3: an added required artifact with no schema is downgraded to
	// optional — a required artifact without a machine-checkable contract is
	// exactly what F-06 refuses to hand off. Uniqueness is global: a name
	// another node already produces means a second artifact at the same
	// path, which the re-check would reject — so the suggestion is
	// rejected here instead, and the plan survives (BUG-20).
	for _, as := range ns.Artifacts {
		if owner := p.outputOwner(as.Name); owner != "" {
			p.reject(n.ID, "artifact_exists",
				"node %q cannot add artifact %q: node %q already produces it", n.ID, as.Name, owner)
			continue
		}
		name := sanitizeID(as.Name, "artifact")
		p.rename("output", as.Name, name)
		format := as.Format
		if format == "" {
			format = "bin"
		}
		required := as.Required
		if required && as.Schema == "" {
			required = false
			p.event(EventDowngraded, n.ID, "required_without_schema",
				"suggested artifact %q is required but declares no schema; downgraded to optional", name)
		}
		n.Outputs = append(n.Outputs, Output{
			Name:     name,
			Path:     "artifacts/" + name + "." + format,
			Schema:   as.Schema,
			Required: required,
		})
		n.recomputeNeeds()
	}
}

// applyMergeSuggestion applies row 2: merging accepts weak boundaries only.
// R2 (permission domain) and R6 (human point) boundaries are blocked in
// code; the model cannot argue its way past them.
func applyMergeSuggestion(p *Plan, ms MergeSuggestion) {
	if len(ms.Nodes) != 2 {
		p.reject(joinNodes(ms.Nodes), "merge_needs_two_nodes",
			"a merge suggestion names exactly two nodes, got %v", ms.Nodes)
		return
	}
	a, b := p.Node(ms.Nodes[0]), p.Node(ms.Nodes[1])
	if a == nil || b == nil {
		p.reject(joinNodes(ms.Nodes), "unknown_node", "the plan has no node %v", ms.Nodes)
		return
	}
	if rule, crossed := crossesHardBoundary(p, a, b); crossed {
		p.reject(joinNodes(ms.Nodes), "merge_crosses_"+rule,
			"merging %q and %q crosses a %s boundary; strong boundaries are blocked in code (use an override with --force to accept the risk)",
			a.ID, b.ID, rule)
		return
	}
	if through, cyclic := mergeCreatesCycle(p, a, b); cyclic {
		p.reject(joinNodes(ms.Nodes), "merge_creates_cycle",
			"merging %q and %q would create a cycle through %q; the plan is unchanged", a.ID, b.ID, through)
		return
	}
	if err := mergeNodes(p, a, b); err != nil {
		p.reject(joinNodes(ms.Nodes), "merge_conflict", "%v", err)
		return
	}
	p.event(EventMerged, joinNodes(ms.Nodes), "weak_boundary_merge", "merged %q and %q", ms.Nodes[0], ms.Nodes[1])
}

// applyBudgetSuggestion applies the last row: the floor is the floor.
func applyBudgetSuggestion(p *Plan, bs *BudgetSuggestion) {
	floor := p.BudgetEstimate
	if bs.Nodes > 0 && bs.Nodes < floor.Nodes {
		p.event(EventRaised, "budget.nodes", "below_floor",
			"suggested %d nodes, the graph needs %d", bs.Nodes, floor.Nodes)
	} else if bs.Nodes > 0 {
		p.Budget.Nodes = bs.Nodes
	}
	if bs.Tokens > 0 && bs.Tokens < floor.Tokens {
		p.event(EventRaised, "budget.tokens", "below_floor",
			"suggested %d tokens, the skeleton floor is %d", bs.Tokens, floor.Tokens)
	} else if bs.Tokens > 0 {
		p.Budget.Tokens = bs.Tokens
	}
	if bs.ToolCalls > 0 && bs.ToolCalls < floor.ToolCalls {
		p.event(EventRaised, "budget.tool_calls", "below_floor",
			"suggested %d tool calls, the declared tools need %d", bs.ToolCalls, floor.ToolCalls)
	} else if bs.ToolCalls > 0 {
		p.Budget.ToolCalls = bs.ToolCalls
	}
	if bs.Wall != "" {
		if d, err := time.ParseDuration(bs.Wall); err == nil && d > 0 {
			fd, _ := time.ParseDuration(floor.Wall)
			if floor.Wall != "" && d < fd {
				p.event(EventRaised, "budget.wall", "below_floor",
					"suggested wall %s, the declared durations need %s", bs.Wall, floor.Wall)
			} else {
				p.Budget.Wall = bs.Wall
			}
		}
	}
}

// stepPermissions collects the permissions the node's own source steps
// declared. A suggestion may restate these and nothing else.
func (p *Plan) stepPermissions(n *Node) map[string]bool {
	m := map[string]bool{}
	for _, id := range n.Steps {
		if s, ok := p.step(id); ok {
			for _, perm := range s.Permissions {
				m[perm] = true
			}
		}
	}
	return m
}

// outputOwner returns the id of the node that already produces the artifact
// name, or "" when the name is free. Artifact paths are global in the spec
// (L2.out.duplicate-path), so uniqueness is checked globally too.
func (p *Plan) outputOwner(name string) string {
	want := sanitizeID(name, "artifact")
	for _, n := range p.Nodes {
		for _, o := range n.Outputs {
			if o.Name == want {
				return n.ID
			}
		}
	}
	return ""
}

// mergeCreatesCycle reports whether merging a and b would put the merged
// node and a third node in mutual dependency (BUG-21). The only way a merge
// creates a cycle is through an intermediate node: one side of the merge
// consumes c's artifact while c consumes one side's — the merged node would
// need c and c would need the merged node. The check runs before any
// mutation, so a refused merge leaves the plan untouched.
func mergeCreatesCycle(p *Plan, a, b *Node) (through string, cyclic bool) {
	for i := range p.Nodes {
		c := &p.Nodes[i]
		if c.ID == a.ID || c.ID == b.ID {
			continue
		}
		cNeedsMerged := contains(c.Needs, a.ID) || contains(c.Needs, b.ID)
		mergedNeedsC := contains(a.Needs, c.ID) || contains(b.Needs, c.ID)
		if cNeedsMerged && mergedNeedsC {
			return c.ID, true
		}
	}
	return "", false
}

// crossesHardBoundary reports whether merging a and b would cross an R2
// (permission domain) or R6 (human point) boundary. Two ways to cross:
//
//   - a strong boundary (R2, R6) falls strictly inside the merged step span;
//   - a human step sits inside the span, even when no boundary names it —
//     swallowing a human checkpoint is the same defect R6 exists for.
//
// Weak boundaries (R1, R3, R5) are exactly what merging is allowed to absorb.
func crossesHardBoundary(p *Plan, a, b *Node) (rule string, crossed bool) {
	span := map[string]bool{}
	lo, hi := -1, -1
	for _, id := range append(append([]string{}, a.Steps...), b.Steps...) {
		span[id] = true
	}
	for i, id := range p.stepOrder {
		if span[id] {
			if lo < 0 {
				lo = i
			}
			hi = i
		}
	}
	if lo < 0 {
		return "", false
	}
	for i := lo; i <= hi; i++ {
		if p.stepHuman[p.stepOrder[i]] {
			return "R6", true
		}
	}
	for _, bd := range p.Boundaries {
		if !span[bd.After] {
			continue
		}
		next := p.nextStep(bd.After)
		if next == "" || !span[next] {
			continue // the boundary falls at the merged span's edge, not inside
		}
		for _, r := range bd.Rules {
			if r == "R2" || r == "R6" {
				return r, true
			}
		}
	}
	return "", false
}

// mergeNodes merges b into a: union of steps in intake order, union of
// outputs, in-references with the internal handoff removed, and every other
// node's reference to b rewired to a. The merged node keeps a's id.
func mergeNodes(p *Plan, a, b *Node) error {
	// Two producers of one artifact name would collide in the merged node
	// and in the artifact store; refuse rather than invent a rename the
	// user did not ask for.
	for _, ob := range b.Outputs {
		for _, oa := range a.Outputs {
			if oa.Name == ob.Name {
				return errf("cannot merge %q and %q: both produce artifact %q", a.ID, b.ID, ob.Name)
			}
		}
	}

	// Steps in intake order.
	steps := append([]string{}, a.Steps...)
	steps = append(steps, b.Steps...)
	sortByOrder(steps, p.stepOrder)
	a.Steps = steps

	// Outputs: a's then b's, in order.
	a.Outputs = append(a.Outputs, b.Outputs...)

	// In references: keep both, minus the handoffs that became internal.
	var in []InRef
	for _, r := range append(append([]InRef{}, a.In...), b.In...) {
		id := refNodeID(r.Ref)
		if id == a.ID || id == b.ID {
			continue // the handoff is inside the merged node now
		}
		if hasArg(in, r.Arg) {
			r.Arg = dedupeArg(&Node{In: in}, r.Arg)
		}
		in = append(in, r)
	}
	a.In = in

	// Suggestion slots: a keeps the lead; a collision is a note, not a guess.
	if b.Backend != "" && b.Backend != a.Backend {
		a.note(fmt.Sprintf("merged node %q suggested backend %q; %q stands", b.ID, b.Backend, backendOf(*a)))
	}
	if b.Model != "" && b.Model != a.Model {
		a.note(fmt.Sprintf("merged node %q suggested model %q; %q stands", b.ID, b.Model, modelOf(*a)))
	}
	a.Tools = unionSorted(a.Tools, b.Tools)
	a.Skills = unionSorted(a.Skills, b.Skills)
	a.Permissions = unionSorted(a.Permissions, b.Permissions)
	if b.Responsibilities != "" {
		if a.Responsibilities == "" {
			a.Responsibilities = b.Responsibilities
		} else {
			a.note(fmt.Sprintf("merged node %q carried responsibilities text; review it in plan.json", b.ID))
		}
	}
	a.recomputeNeeds()

	// Rewire every other node: $nodes.b.out.x becomes $nodes.a.out.x.
	for i := range p.Nodes {
		other := &p.Nodes[i]
		if other.ID == a.ID || other.ID == b.ID {
			continue
		}
		changed := false
		for j := range other.In {
			if refNodeID(other.In[j].Ref) == b.ID {
				other.In[j].Ref = "$nodes." + a.ID + ".out." + refOutName(other.In[j].Ref)
				changed = true
			}
		}
		if changed {
			other.recomputeNeeds()
		}
	}

	// Drop b from the node list.
	for i := range p.Nodes {
		if p.Nodes[i].ID == b.ID {
			p.Nodes = append(p.Nodes[:i], p.Nodes[i+1:]...)
			break
		}
	}
	p.Budget.Nodes = len(p.Nodes)
	p.BudgetEstimate.Nodes = len(p.Nodes)
	return nil
}

// refOutName extracts the artifact name from a $nodes.<id>.out.<name> ref.
func refOutName(ref string) string {
	const marker = ".out."
	if i := strings.Index(ref, marker); i >= 0 {
		return ref[i+len(marker):]
	}
	return ""
}

// joinNodes renders a node pair for event targets.
func joinNodes(ids []string) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += "+"
		}
		out += id
	}
	return out
}

// hasArg reports whether an in-reference list already uses the argument name.
func hasArg(in []InRef, arg string) bool {
	for _, r := range in {
		if r.Arg == arg {
			return true
		}
	}
	return false
}

// sortByOrder sorts ids by their position in order.
func sortByOrder(ids, order []string) {
	rank := map[string]int{}
	for i, id := range order {
		rank[id] = i
	}
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && rank[ids[j-1]] > rank[ids[j]]; j-- {
			ids[j-1], ids[j] = ids[j], ids[j-1]
		}
	}
}

// unionSorted merges two lists without duplicates, sorted.
func unionSorted(a, b []string) []string {
	out := append([]string{}, a...)
	for _, v := range b {
		if !contains(out, v) {
			out = append(out, v)
		}
	}
	sortStrings(out)
	if out == nil {
		return nil
	}
	return out
}

// appendCopySorted copies and sorts a list.
func appendCopySorted(list []string) []string {
	out := append([]string{}, list...)
	sortStrings(out)
	return out
}

// reject records a plan.rejected event (the F-04 4.2 contract).
func (p *Plan) reject(target, reason, format string, args ...any) {
	p.event(EventRejected, target, reason, format, args...)
}

// event records a planning decision.
func (p *Plan) event(typ, target, reason, format string, args ...any) {
	p.Events = append(p.Events, Event{
		Type:   typ,
		Target: target,
		Reason: reason,
		Detail: fmt.Sprintf(format, args...),
	})
}

