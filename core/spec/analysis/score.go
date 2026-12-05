package analysis

import (
	"fmt"
	"time"

	"github.com/stevedsun/quadriga/core/spec/intake"
)

// dimensionNames are the six scored axes, F-03 4.3, in D1..D6 order.
var dimensionNames = [6]string{
	"decomposability",
	"parallelism",
	"capability_complementarity",
	"handoff_cost",
	"acceptance_determinism",
	"scale",
}

// parallel is the parallelism estimate shared by D2 and the antipattern scan.
type parallel struct {
	ratio    float64
	work     float64
	crit     float64
	byCount  bool // step-count estimate instead of durations
	zeroCrit bool // every duration zero: the ratio is undefined, the estimate fell back
	cyclic   bool
}

// parallelism estimates total work / critical path. Durations are used when
// every step declares one; otherwise step count over the longest dependency
// chain. The fallback answers the F-03 open question for v1: a bad estimate
// is replaced by a structural one, and the evidence says which was used.
func parallelism(in *intake.Intake) parallel {
	n := len(in.Steps)
	if n == 0 {
		return parallel{}
	}
	if intake.Cycle(in) != nil {
		return parallel{cyclic: true}
	}

	byCount := false
	for _, s := range in.Steps {
		if _, err := time.ParseDuration(s.Duration); err != nil {
			byCount = true
			break
		}
	}

	p := parallel{byCount: byCount}
	if byCount {
		p.work = float64(n)
		p.crit = longestPath(in, func(int) float64 { return 1 })
		p.ratio = p.work / p.crit
		return p
	}
	w := make([]float64, n)
	var total float64
	for i, s := range in.Steps {
		d, _ := time.ParseDuration(s.Duration)
		w[i] = d.Seconds()
		total += w[i]
	}
	p.work = total
	p.crit = longestPath(in, func(i int) float64 { return w[i] })
	if p.crit <= 0 {
		// Every duration is zero: the ratio is undefined and no evidence
		// may print NaN (BUG-19). Fall back to the structural estimate,
		// same as a missing duration.
		p.byCount = true
		p.zeroCrit = true
		p.work = float64(n)
		p.crit = longestPath(in, func(int) float64 { return 1 })
	}
	p.ratio = p.work / p.crit
	return p
}

// d1Decomposability: 0 no machine-executed step produces an artifact; 1 some
// do; 2 every one produces an artifact with a decidable acceptance check.
// Human gates are excluded: they are not split candidates.
func d1Decomposability(in *intake.Intake) Dimension {
	total, producing, decidable := 0, 0, 0
	var producers, gaps []string
	for _, s := range in.Steps {
		if s.Actor == intake.ActorHuman {
			continue
		}
		total++
		if len(s.Out) > 0 {
			producing++
			producers = append(producers, s.ID)
		}
		if decidableVerify(s) {
			decidable++
		}
		if len(s.Out) == 0 || !decidableVerify(s) {
			gaps = append(gaps, s.ID)
		}
	}
	switch {
	case total == 0:
		return dim(0, 0, "no machine-executed steps: nothing to decompose")
	case producing == total && decidable == total:
		return dim(0, 2, fmt.Sprintf("every machine-executed step (%s) produces an artifact with a schema or test check",
			join(producers)))
	case producing > 0:
		ev := fmt.Sprintf("%d of %d machine-executed steps produce an artifact (%s)",
			producing, total, join(producers))
		if len(gaps) > 0 {
			ev += "; missing artifact or decidable check: " + join(gaps)
		}
		return dim(0, 1, ev)
	default:
		return dim(0, 0, "no machine-executed step produces an artifact: no artifact edges to split on")
	}
}

// d2Parallelism: total work / critical path, see parallelism for the
// estimate. < 1.3 scores 0, 1.3 to 2.0 scores 1, above 2.0 scores 2.
func d2Parallelism(in *intake.Intake, p parallel) Dimension {
	if len(in.Steps) == 0 {
		return dim(1, 0, "no steps")
	}
	if p.cyclic {
		return dim(1, 0, "dependency cycle: parallelism is not estimable until the cycle is removed")
	}
	if p.byCount {
		reason := "duration missing on at least one step"
		if p.zeroCrit {
			reason = "every duration is zero, so the critical path is zero"
		}
		return dim(1, band(p.ratio), fmt.Sprintf(
			"work %g steps / critical path %g steps = %.2f (step-count estimate: %s)",
			p.work, p.crit, p.ratio, reason))
	}
	return dim(1, band(p.ratio), fmt.Sprintf(
		"work %s / critical path %s = %.2f (duration estimate)",
		formatSeconds(p.work), formatSeconds(p.crit), p.ratio))
}

// d3Complementarity: 0 every machine-executed step shares the same permission
// domains and tools; 2 two steps share neither; 1 everything in between.
func d3Complementarity(in *intake.Intake) Dimension {
	type caps struct {
		doms, tools map[string]bool
	}
	var list []caps
	var ids []string
	for _, s := range in.Steps {
		if s.Actor == intake.ActorHuman {
			continue
		}
		list = append(list, caps{domains(s), setOf(s.Tools)})
		ids = append(ids, s.ID)
	}
	if len(list) < 2 {
		return dim(2, 0, "fewer than two machine-executed steps: capability sets cannot differ")
	}
	uniform := true
	for _, c := range list[1:] {
		if !sameSet(list[0].doms, c.doms) || !sameSet(list[0].tools, c.tools) {
			uniform = false
			break
		}
	}
	if uniform {
		return dim(2, 0, fmt.Sprintf("every machine-executed step uses the same permission domains (%s) and tools (%s)",
			setStr(list[0].doms), setStr(list[0].tools)))
	}
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if disjointNonEmpty(list[i].doms, list[j].doms) && disjointNonEmpty(list[i].tools, list[j].tools) {
				return dim(2, 2, fmt.Sprintf("%s and %s share no permission domain and no tool", ids[i], ids[j]))
			}
		}
	}
	return dim(2, 1, "permission domains and tool sets differ across steps but overlap: capabilities partly shared")
}

// d4Handoff: 0 some handoff passes an artifact without a declared type (the
// whole context must travel); 2 every handoff carries a typed artifact with a
// schema (file plus pointer); 1 the typed middle ground.
func d4Handoff(in *intake.Intake) Dimension {
	edges := stepEdges(in)
	if len(edges) == 0 {
		return dim(3, 2, "no handoffs between steps: no context to pass")
	}
	withSchema := 0
	var bare []string
	for _, e := range edges {
		decl := outDecl(in, e.From, e.Artifact)
		switch {
		case decl != nil && decl.Schema != "":
			withSchema++
		case decl != nil && decl.Type != "":
			// typed, no schema
		default:
			bare = append(bare, e.Source())
		}
	}
	switch {
	case len(bare) > 0:
		return dim(3, 0, fmt.Sprintf("%d of %d handoffs pass an artifact without a declared type (%s): the whole context must travel with it",
			len(bare), len(edges), join(bare)))
	case withSchema == len(edges):
		return dim(3, 2, fmt.Sprintf("all %d handoffs carry a typed artifact with a schema: file plus pointer", len(edges)))
	default:
		return dim(3, 1, fmt.Sprintf("%d of %d handoffs carry a schema reference; the rest pass typed artifacts only",
			withSchema, len(edges)))
	}
}

// d5Determinism: 0 no machine-executed step has a validator; 2 every one
// does; 1 the middle. Steps a human judges are gates, not scoreable work.
func d5Determinism(in *intake.Intake) Dimension {
	total, val := 0, 0
	var valid, missing []string
	for _, s := range in.Steps {
		if s.Actor == intake.ActorHuman {
			continue
		}
		total++
		if decidableVerify(s) {
			val++
			valid = append(valid, s.ID)
		} else {
			missing = append(missing, s.ID)
		}
	}
	switch {
	case total == 0:
		return dim(4, 0, "no machine-executed steps to verify")
	case val == total:
		return dim(4, 2, fmt.Sprintf("every machine-executed step (%s) has a schema or test validator", join(valid)))
	case val > 0:
		return dim(4, 1, fmt.Sprintf("%d of %d machine-executed steps have a validator (%s); missing on %s",
			val, total, join(valid), join(missing)))
	default:
		return dim(4, 0, "no machine-executed step has a validator: completion can be judged, not decided")
	}
}

// d6Scale: 0 one step or a pair is enough; 1 three to five steps, or more
// than five that fit one window; 2 more than five steps whose declared
// context exceeds one window.
func d6Scale(in *intake.Intake) Dimension {
	n := len(in.Steps)
	var total float64
	missing := 0
	for _, s := range in.Steps {
		if s.ContextCost == "" {
			missing++
		}
		total += parseCost(s.ContextCost)
	}
	switch {
	case n <= 2:
		return dim(5, 0, fmt.Sprintf("%d steps: one agent is enough", n))
	case n <= 5:
		return dim(5, 1, fmt.Sprintf("%d steps: a small split may pay off", n))
	case total > WindowBudget:
		return dim(5, 2, fmt.Sprintf("%d steps, declared context %s exceeds one %s window",
			n, tokens(total), tokens(WindowBudget)))
	default:
		ev := fmt.Sprintf("%d steps, declared context %s fits one %s window",
			n, tokens(total), tokens(WindowBudget))
		if missing > 0 {
			ev += fmt.Sprintf("; context_cost missing on %d steps, so the real total may be higher", missing)
		}
		return dim(5, 1, ev)
	}
}

// band maps a parallelism ratio to its D2 score.
func band(ratio float64) int {
	switch {
	case ratio > 2.0:
		return 2
	case ratio >= 1.3:
		return 1
	default:
		return 0
	}
}

// dim builds one dimension with key, name, and weight from the index.
func dim(i, score int, evidence ...string) Dimension {
	return Dimension{
		Key:      fmt.Sprintf("D%d", i+1),
		Name:     dimensionNames[i],
		Score:    score,
		Weight:   weights[i],
		Evidence: evidence,
	}
}

// decidableVerify reports whether the step has a machine-checkable
// completion condition (F-02: kind schema or test).
func decidableVerify(s intake.Step) bool {
	return s.Verify != nil &&
		(s.Verify.Kind == intake.VerifySchema || s.Verify.Kind == intake.VerifyTest)
}
