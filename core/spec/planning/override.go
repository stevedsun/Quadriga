package planning

import (
	"bytes"
	"fmt"

	"gopkg.in/yaml.v3"
)

// Overrides is the user's word (F-04 4.4). An override beats every
// suggestion, a conflict prints an override_conflict warning instead of
// being accepted silently, and a merge across an R2 or R6 boundary needs
// force and lands in the audit list either way.
type Overrides struct {
	Agents map[string]AgentOverride `yaml:"agents"`
	Graph  []GraphOp                `yaml:"graph"`
}

// AgentOverride replaces one node's harness choice or skill list.
type AgentOverride struct {
	Backend string         `yaml:"backend,omitempty"`
	Model   string         `yaml:"model,omitempty"`
	Skills  *SkillOverride `yaml:"skills,omitempty"`
}

// SkillOverride replaces or extends a node's skill suggestions.
type SkillOverride struct {
	Mode string   `yaml:"mode"` // replace | add
	List []string `yaml:"list"`
}

// GraphOp is one structural override: merge two nodes, or drop one.
type GraphOp struct {
	Op    string   `yaml:"op"` // merge | drop
	Nodes []string `yaml:"nodes,omitempty"`
	Node  string   `yaml:"node,omitempty"`
}

// ParseOverrides decodes an overrides file. Unknown fields are errors, the
// same closed-field rule every other document follows.
func ParseOverrides(src []byte) (*Overrides, error) {
	var o Overrides
	dec := yaml.NewDecoder(bytes.NewReader(src))
	dec.KnownFields(true)
	if err := dec.Decode(&o); err != nil {
		return nil, errf("overrides: %v", err)
	}
	return &o, nil
}

// ApplyOverrides applies every override in order. The returned error means
// the override itself is unusable (an unknown node, a drop that breaks
// consumers, a merge the constraints refuse): the plan is unchanged in that
// case, because an override that cannot apply cleanly must not apply at all.
func ApplyOverrides(p *Plan, o *Overrides, force bool) error {
	if o == nil {
		return nil
	}
	// Agent overrides are a map, and map iteration order is unspecified.
	// The plan output must be byte-identical across runs (BUG-23), so the
	// ids are sorted before anything reaches the warnings or the events.
	ids := make([]string, 0, len(o.Agents))
	for id := range o.Agents {
		ids = append(ids, id)
	}
	sortStrings(ids)
	for _, id := range ids {
		ov := o.Agents[id]
		n := p.Node(id)
		if n == nil {
			return errf("override: the plan has no node %q", id)
		}
		if ov.Backend != "" {
			if n.Backend != "" && n.Backend != ov.Backend {
				p.warn("override_conflict",
					fmt.Sprintf("node %q: a suggestion set backend %q, the override %q wins", id, n.Backend, ov.Backend))
			}
			n.Backend = ov.Backend
		}
		if ov.Model != "" {
			if n.Model != "" && n.Model != ov.Model {
				p.warn("override_conflict",
					fmt.Sprintf("node %q: a suggestion set model %q, the override %q wins", id, n.Model, ov.Model))
			}
			n.Model = ov.Model
		}
		if ov.Skills != nil && len(ov.Skills.List) > 0 {
			switch ov.Skills.Mode {
			case "add":
				n.Skills = unionSorted(n.Skills, ov.Skills.List)
			case "replace", "":
				n.Skills = appendCopySorted(ov.Skills.List)
			default:
				return errf("override: skills mode %q is not one of replace, add", ov.Skills.Mode)
			}
			n.note("skills stay out of the spec until the capability registry lands (F-08)")
		}
	}
	for _, op := range o.Graph {
		switch op.Op {
		case "merge":
			if err := applyOverrideMerge(p, op, force); err != nil {
				return err
			}
		case "drop":
			if err := applyOverrideDrop(p, op); err != nil {
				return err
			}
		case "":
			return errf("override: a graph op with no op field")
		default:
			return errf("override: unknown graph op %q (merge, drop)", op.Op)
		}
	}
	return nil
}

// applyOverrideMerge merges two nodes on the user's instruction. A merge
// across an R2 or R6 boundary is refused without force; with force it is
// applied and audited, because the audit log is where a deliberate risk
// lives (F-04 4.4).
func applyOverrideMerge(p *Plan, op GraphOp, force bool) error {
	if len(op.Nodes) != 2 {
		return errf("override: merge names exactly two nodes, got %v", op.Nodes)
	}
	a, b := p.Node(op.Nodes[0]), p.Node(op.Nodes[1])
	if a == nil || b == nil {
		return errf("override: the plan has no node %v", op.Nodes)
	}
	if rule, crossed := crossesHardBoundary(p, a, b); crossed {
		if !force {
			return errf("override: merging %q and %q crosses a %s boundary; strong boundaries are blocked in code — pass --force to accept the risk (a forced merge is audited)",
				a.ID, b.ID, rule)
		}
		p.Audit = append(p.Audit, Event{
			Type:   EventForced,
			Target: joinNodes(op.Nodes),
			Reason: "merge_crosses_" + rule,
			Detail: fmt.Sprintf("user forced the merge of %q and %q across a %s boundary", a.ID, b.ID, rule),
		})
	}
	// A cycle is a structural break, not a risk the user may force: the
	// merged spec could not schedule at all. The refusal names the
	// intermediate node so the user sees the cause, not a diagnostic about
	// the graph (BUG-21).
	if through, cyclic := mergeCreatesCycle(p, a, b); cyclic {
		return errf("override: merging %q and %q would create a cycle through %q", a.ID, b.ID, through)
	}
	if err := mergeNodes(p, a, b); err != nil {
		return err
	}
	p.event(EventMerged, joinNodes(op.Nodes), "override_merge", "override merged %q and %q", op.Nodes[0], op.Nodes[1])
	return nil
}

// applyOverrideDrop removes a node. A drop that would leave other nodes
// reading the dropped node's artifacts is refused: the override must name
// what happens to the consumers, it cannot silently break their references.
func applyOverrideDrop(p *Plan, op GraphOp) error {
	if op.Node == "" {
		return errf("override: drop names one node")
	}
	n := p.Node(op.Node)
	if n == nil {
		return errf("override: the plan has no node %q", op.Node)
	}
	var consumers []string
	for i := range p.Nodes {
		other := &p.Nodes[i]
		if other.ID == n.ID {
			continue
		}
		for _, r := range other.In {
			if r.Kind == "node" && refNodeID(r.Ref) == n.ID {
				consumers = appendUniqueStr(consumers, other.ID)
				break
			}
		}
	}
	if len(consumers) > 0 {
		return errf("override: dropping %q breaks %v, which read its outputs; drop them too, or rewire their in references first",
			n.ID, consumers)
	}
	for i := range p.Nodes {
		if p.Nodes[i].ID == n.ID {
			p.Nodes = append(p.Nodes[:i], p.Nodes[i+1:]...)
			break
		}
	}
	if len(p.Nodes) == 0 {
		return errf("override: dropping %q leaves an empty graph", op.Node)
	}
	p.Budget.Nodes = len(p.Nodes)
	p.BudgetEstimate.Nodes = len(p.Nodes)
	return nil
}

// warn records a planning warning.
func (p *Plan) warn(code, msg string) {
	p.Warnings = append(p.Warnings, Warning{Code: code, Message: msg})
}
