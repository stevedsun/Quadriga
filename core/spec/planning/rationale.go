package planning

import (
	"fmt"
	"strings"
)

// Rationale renders rationale.md (F-04 4.3, 4.5): for humans, why the split
// looks the way it does. Every agent and every edge points back to source
// steps, grouped by source step so a reviewer can check one step at a time.
// The rationale never affects execution.
func Rationale(p *Plan) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# Plan rationale — %s\n\n", p.Name)
	fmt.Fprintf(&b, "intake %s · weights %s · verdict %s\n\n", p.IntakeDigest, p.WeightVersion, p.Verdict)
	b.WriteString("The skeleton is deterministic: the same intake produces the same graph.\n")
	b.WriteString("Everything a model suggested is marked; everything the constraints rejected is listed at the end.\n\n")

	// Agents, grouped by source step: one pass per step answers every why.
	b.WriteString("## Agents by source step\n\n")
	for _, stepID := range p.stepOrder {
		var owners []*Node
		for i := range p.Nodes {
			if contains(p.Nodes[i].Steps, stepID) {
				owners = append(owners, &p.Nodes[i])
			}
		}
		if len(owners) == 0 {
			continue
		}
		step, _ := p.step(stepID)
		fmt.Fprintf(&b, "### %s — %s\n\n", stepID, step.Title)
		if p.stepHuman[stepID] {
			fmt.Fprintf(&b, "human gate: the work stays with a person; nothing enters the graph.\n\n")
			continue
		}
		for _, n := range owners {
			fmt.Fprintf(&b, "- node `%s` (because: %s)\n", n.ID, strings.Join(n.Steps, ", "))
			if n.Responsibilities != "" {
				fmt.Fprintf(&b, "  - responsibilities: %s\n", n.Responsibilities)
			}
			if n.Backend != "" || n.Model != "" {
				fmt.Fprintf(&b, "  - harness: adapter %q, model %q (suggested or overridden; review it)\n", backendOf(*n), modelOf(*n))
			} else {
				fmt.Fprintf(&b, "  - harness: placeholder — no backend chosen yet; override it or let a completion suggest one\n")
			}
			for _, o := range n.Outputs {
				req := ""
				if !o.Required {
					req = " (optional)"
				}
				check := ""
				switch {
				case o.Validator != "":
					check = ", validator " + o.Validator
				case o.Schema != "":
					check = ", schema " + o.Schema
				}
				fmt.Fprintf(&b, "  - out `%s` → %s%s%s\n", o.Name, o.Path, req, check)
			}
			for _, note := range n.Notes {
				fmt.Fprintf(&b, "  - note: %s\n", note)
			}
		}
		b.WriteString("\n")
	}

	// Edges with their because.
	b.WriteString("## Edges\n\n")
	for _, n := range p.Nodes {
		for _, r := range n.In {
			switch r.Kind {
			case "node":
				fmt.Fprintf(&b, "- `%s` reads `%s` — because %s produces it for this step's work\n", n.ID, r.Ref, r.FromStep)
			case "input":
				fmt.Fprintf(&b, "- `%s` reads `%s`\n", n.ID, r.Ref)
			}
		}
	}
	b.WriteString("\n")

	// Human gates.
	if len(p.HumanGates) > 0 {
		b.WriteString("## Human gates (R6)\n\n")
		for _, g := range p.HumanGates {
			fmt.Fprintf(&b, "- %s — %s; produces %s", g.Step, g.Title, strings.Join(g.Produces, ", "))
			if len(g.ConsumedBy) > 0 {
				fmt.Fprintf(&b, ", consumed by %s (a required input: the run waits for the person)",
					strings.Join(g.ConsumedBy, ", "))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	// Budget estimate, marked as an estimate (F-04 failure mode "budget
	// underestimate").
	be := p.BudgetEstimate
	b.WriteString("## Budget estimate — an estimate, the floor\n\n")
	fmt.Fprintf(&b, "- nodes: %d\n", be.Nodes)
	fmt.Fprintf(&b, "- tokens: %d — at least one window, or twice the declared context cost\n", be.Tokens)
	if be.Wall != "" {
		fmt.Fprintf(&b, "- wall: %s — the sum of the machine steps' durations\n", be.Wall)
	}
	if be.ToolCalls > 0 {
		fmt.Fprintf(&b, "- tool_calls: %d — the declared tool references\n", be.ToolCalls)
	}
	fmt.Fprintf(&b, "\nThe draft budget is %d nodes, %d tokens", p.Budget.Nodes, p.Budget.Tokens)
	if p.Budget.Wall != "" {
		fmt.Fprintf(&b, ", wall %s", p.Budget.Wall)
	}
	if p.Budget.ToolCalls > 0 {
		fmt.Fprintf(&b, ", %d tool calls", p.Budget.ToolCalls)
	}
	b.WriteString(". It never falls below the floor.\n\n")

	// Policies with their source.
	b.WriteString("## Policies\n\n")
	fmt.Fprintf(&b, "- permissions default (every node needs them): %s\n", listOrNone(p.Permissions.Default))
	fmt.Fprintf(&b, "- permissions max (the envelope): %s\n", listOrNone(p.Permissions.Max))
	b.WriteString("- network: deny all; env: none — the intake declared nothing wider\n\n")

	if len(p.Renames) > 0 {
		b.WriteString("## Id adaptations\n\n")
		for _, r := range p.Renames {
			fmt.Fprintf(&b, "- %s %q became %q (the spec id grammar)\n", r.Kind, r.From, r.To)
		}
		b.WriteString("\n")
	}

	if len(p.Events) > 0 {
		b.WriteString("## Suggestion decisions\n\n")
		for _, e := range p.Events {
			fmt.Fprintf(&b, "- %s on %s (%s): %s\n", e.Type, e.Target, e.Reason, e.Detail)
		}
		b.WriteString("\n")
	}
	if len(p.Audit) > 0 {
		b.WriteString("## Audit\n\n")
		for _, e := range p.Audit {
			fmt.Fprintf(&b, "- %s on %s (%s): %s\n", e.Type, e.Target, e.Reason, e.Detail)
		}
		b.WriteString("\n")
	}
	if len(p.Warnings) > 0 {
		b.WriteString("## Override warnings\n\n")
		for _, w := range p.Warnings {
			fmt.Fprintf(&b, "- %s: %s\n", w.Code, w.Message)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Coverage measures the rationale's reach (F-04 acceptance criterion 4): an
// agent is covered when it points back to a source step, an edge when both
// ends do. The skeleton always covers everything; the measure stays a
// criterion because later stages (a hand-edited plan, an imported one) must
// not lose the anchors.
type Coverage struct {
	Agents     int `json:"agents"`
	AgentTotal int `json:"agent_total"`
	Edges      int `json:"edges"`
	EdgeTotal  int `json:"edge_total"`
}

// Complete reports whether every agent and edge carries its because.
func (c Coverage) Complete() bool {
	return c.Agents >= c.AgentTotal && c.Edges >= c.EdgeTotal
}

// RationaleCoverage counts the because anchors of a plan.
func RationaleCoverage(p *Plan) Coverage {
	c := Coverage{Agents: 0, AgentTotal: len(p.Nodes), Edges: 0, EdgeTotal: 0}
	for _, n := range p.Nodes {
		if len(n.Steps) > 0 {
			c.Agents++
		}
		for _, r := range n.In {
			if r.Kind != "node" {
				continue
			}
			c.EdgeTotal++
			if r.FromStep != "" {
				c.Edges++
			}
		}
	}
	return c
}

// listOrNone renders a list or the explicit none.
func listOrNone(list []string) string {
	if len(list) == 0 {
		return "none"
	}
	return strings.Join(list, ", ")
}
