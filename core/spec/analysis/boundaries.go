package analysis

import (
	"fmt"
	"strings"

	"github.com/stevedsun/quadriga/core/spec/intake"
)

// Boundaries extracts candidate agent boundaries (F-03 4.2, rules R1-R7).
// A boundary sits between two adjacent steps and is named by the step after
// which it falls. The rules produce candidates only; merging them into roles
// is F-04's job.
//
// R5 fires once, at the first boundary where the accumulated context_cost
// crosses 70% of one window; every later boundary would also cross it, and
// repeating the rule adds noise, not information.
func Boundaries(in *intake.Intake) []Boundary {
	out := []Boundary{}
	n := len(in.Steps)
	pred := predecessors(in)
	cum := 0.0
	r5Fired := false

	for i := 0; i+1 < n; i++ {
		a, b := in.Steps[i], in.Steps[i+1]
		var rules, ev []string

		// R1: the artifact contract changes across the boundary.
		if ca, cb := contractSet(a), contractSet(b); !sameSet(ca, cb) {
			rules = append(rules, "R1")
			ev = append(ev, fmt.Sprintf("out contracts differ: %s -> %s", setStr(ca), setStr(cb)))
		}
		// R2: permission domains differ. Permissions cannot pass across
		// agents, so the work must split.
		if da, db := domains(a), domains(b); !sameSet(da, db) {
			rules = append(rules, "R2")
			ev = append(ev, fmt.Sprintf("permission domains: %s -> %s", setStr(da), setStr(db)))
		}
		// R3: tool sets do not overlap.
		if ta, tb := setOf(a.Tools), setOf(b.Tools); len(ta) > 0 && len(tb) > 0 && disjoint(ta, tb) {
			rules = append(rules, "R3")
			ev = append(ev, fmt.Sprintf("tool sets do not overlap: %s vs %s", setStr(ta), setStr(tb)))
		}
		// R4: neither step depends on the other, directly or transitively: a
		// parallel branch, the only source of real gain. A consumer listed
		// before its producer is an ordered pair, not a parallel branch
		// (BUG-18): the check walks both directions.
		if !dependsOn(pred, i+1, i) && !dependsOn(pred, i, i+1) {
			rules = append(rules, "R4")
			ev = append(ev, fmt.Sprintf("%s and %s share no dependency path: parallel branch", a.ID, b.ID))
		}
		// R5: the accumulated context cost crosses the split budget.
		cum += parseCost(a.ContextCost)
		if !r5Fired && cum > SplitBudget {
			r5Fired = true
			rules = append(rules, "R5")
			ev = append(ev, fmt.Sprintf("accumulated context %s exceeds 70%% of one %s window",
				tokens(cum), tokens(WindowBudget)))
		}
		// R6: a human checkpoint ends the automatable segment.
		if a.HumanChecked() {
			rules = append(rules, "R6")
			ev = append(ev, fmt.Sprintf("%s ends at a human checkpoint", a.ID))
		}
		// R7: the step has no completion check, so it cannot be a decidable
		// node. A missing verify and kind: none count alike.
		if a.Verify == nil || a.Verify.Kind == intake.VerifyNone {
			rules = append(rules, "R7")
			ev = append(ev, fmt.Sprintf("%s has no completion check: not a decidable node", a.ID))
		}

		if len(rules) > 0 {
			out = append(out, Boundary{After: a.ID, Rules: rules, Evidence: ev})
		}
	}
	return out
}

// predecessors maps each step index to the indexes of the steps whose
// artifacts it consumes directly (deduplicated).
func predecessors(in *intake.Intake) map[int][]int {
	pred := map[int][]int{}
	for _, e := range stepEdges(in) {
		from, to := indexOf(in, e.From), indexOf(in, e.To)
		if from < 0 || to < 0 {
			continue
		}
		pred[to] = appendUnique(pred[to], from)
	}
	return pred
}

// dependsOn reports whether consumer transitively consumes anything from
// producer, walking the direct-predecessor map.
func dependsOn(pred map[int][]int, consumer, producer int) bool {
	seen := map[int]bool{}
	stack := append([]int{}, pred[consumer]...)
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == producer {
			return true
		}
		if seen[cur] {
			continue
		}
		seen[cur] = true
		stack = append(stack, pred[cur]...)
	}
	return false
}

// contractSet is the set of out artifact contracts of one step, as
// "type/format@schema" strings (the schema part only when declared). Two
// steps with the same set share an artifact contract; a change is a boundary
// candidate (R1). The schema is part of the contract: same format with a
// different schema file is still a contract change.
func contractSet(s intake.Step) map[string]bool {
	m := map[string]bool{}
	for _, o := range s.Out {
		c := o.Type
		if o.Format != "" {
			c += "/" + o.Format
		}
		if o.Schema != "" {
			c += "@" + o.Schema
		}
		m[c] = true
	}
	return m
}

// domains is the set of permission domains of one step (the part before the
// colon, for example fs in fs:read). A permission without a colon is its own
// domain.
func domains(s intake.Step) map[string]bool {
	m := map[string]bool{}
	for _, p := range s.Permissions {
		if p == "" {
			continue
		}
		if i := strings.IndexByte(p, ':'); i >= 0 {
			m[p[:i]] = true
		} else {
			m[p] = true
		}
	}
	return m
}
