package analysis

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/stevedsun/quadriga/core/spec/intake"
)

// Review is the process review reported in parallel with the score (F-03
// 4.5). Only machine-detectable markers are listed; judgment calls stay with
// the human reader.
type Review struct {
	// RedundantSteps: every out of the earlier step is also produced by the
	// later one.
	RedundantSteps []RedundantStep `json:"redundant_steps"`
	// MissingAcceptance: machine-executed steps without a validator, and
	// their share of the total.
	MissingAcceptance MissingAcceptance `json:"missing_acceptance"`
	// WorkForHuman: steps that stay with a human, and why.
	WorkForHuman []HumanWork `json:"work_for_human"`
}

// RedundantStep names a step shadowed by a later one.
type RedundantStep struct {
	Step           string `json:"step"`
	AlsoProducedBy string `json:"also_produced_by"`
}

// MissingAcceptance lists the steps without a machine check and their share
// of all machine-executed steps.
type MissingAcceptance struct {
	Steps []string `json:"steps"`
	Share float64  `json:"share"`
}

// HumanWork is one step that stays with a human, with the marker that put it
// there.
type HumanWork struct {
	Step   string `json:"step"`
	Reason string `json:"reason"`
}

// review scans the three problem classes of F-03 4.5.
func review(in *intake.Intake) Review {
	rev := Review{
		RedundantSteps:    []RedundantStep{},
		MissingAcceptance: MissingAcceptance{Steps: []string{}},
		WorkForHuman:      []HumanWork{},
	}

	for i, a := range in.Steps {
		if len(a.Out) == 0 {
			continue
		}
		outs := setOf(nil)
		for _, o := range a.Out {
			outs[o.Name] = true
		}
		for j := i + 1; j < len(in.Steps); j++ {
			later := setOf(nil)
			for _, o := range in.Steps[j].Out {
				later[o.Name] = true
			}
			if superset(later, outs) {
				rev.RedundantSteps = append(rev.RedundantSteps,
					RedundantStep{Step: a.ID, AlsoProducedBy: in.Steps[j].ID})
				break
			}
		}
	}

	total, missing := 0, 0
	var missingIDs []string
	for _, s := range in.Steps {
		if s.Actor == intake.ActorHuman {
			continue
		}
		total++
		if !decidableVerify(s) {
			missing++
			missingIDs = append(missingIDs, s.ID)
		}
	}
	if missingIDs == nil {
		missingIDs = []string{}
	}
	rev.MissingAcceptance.Steps = missingIDs
	if total > 0 {
		rev.MissingAcceptance.Share = math.Round(float64(missing)/float64(total)*100) / 100
	}

	for _, s := range in.Steps {
		switch {
		case s.Actor == intake.ActorHuman:
			rev.WorkForHuman = append(rev.WorkForHuman, HumanWork{Step: s.ID,
				Reason: "actor: human — a gate, excluded from the agent split"})
		case s.HumanChecked():
			rev.WorkForHuman = append(rev.WorkForHuman, HumanWork{Step: s.ID,
				Reason: "human_check: true — needs a blocking mechanism before orchestration (F-05)"})
		}
		if s.Actor != intake.ActorHuman && s.Verify != nil && s.Verify.Kind == intake.VerifyManual {
			rev.WorkForHuman = append(rev.WorkForHuman, HumanWork{Step: s.ID,
				Reason: "verify.kind: manual — completion is judged, not checked"})
		}
	}
	return rev
}

// stepBlockers lists the per-step blockers: steps without a validator, and
// human checkpoints without a blocking mechanism.
func stepBlockers(in *intake.Intake) []Blocker {
	var out []Blocker
	for _, s := range in.Steps {
		if s.Actor != intake.ActorHuman && !decidableVerify(s) {
			out = append(out, Blocker{Step: s.ID, Issue: "no_validator",
				Advice: "add a schema check or keep a human review"})
		}
		if s.HumanChecked() {
			out = append(out, Blocker{Step: s.ID, Issue: "human_gate",
				Advice: "solve human intervention before orchestration"})
		}
	}
	return out
}

// MinimalSplit offers the minimal viable split (F-03 goals): two segments
// cut at the strongest candidate boundary, with the handoff count that the cut
// buys. A cut is legal only when no left step consumes from a right step: a
// split that puts a producer after its consumer deadlocks, so an illegal
// strongest boundary is skipped for the next strongest legal one (BUG-18). A
// verdict without a split recommendation cannot be challenged, only accepted.
func MinimalSplit(in *intake.Intake, bounds []Boundary) []Split {
	out := []Split{}
	if len(bounds) == 0 || len(in.Steps) < 2 {
		return out
	}
	// Candidates strongest first; stable sort keeps the earliest on ties.
	order := make([]int, len(bounds))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return len(bounds[order[a]].Rules) > len(bounds[order[b]].Rules)
	})
	edges := stepEdges(in)

	for _, bi := range order {
		b := bounds[bi]
		cut := indexOf(in, b.After)
		if cut < 0 || cut+1 >= len(in.Steps) {
			continue
		}
		leftIDs := map[string]bool{}
		for _, s := range in.Steps[:cut+1] {
			leftIDs[s.ID] = true
		}
		// Every edge crossing the cut, in both directions. A backward
		// edge (left step consuming from a right step) makes the cut
		// illegal; a forward edge is one handoff the cut buys.
		backward, forward := 0, 0
		for _, e := range edges {
			lf, lt := leftIDs[e.From], leftIDs[e.To]
			switch {
			case lf && !lt:
				forward++
			case lt && !lf:
				backward++
			}
		}
		if backward > 0 {
			continue
		}
		out = append(out, Split{
			Agents: []string{segmentName(in.Steps[:cut+1]), segmentName(in.Steps[cut+1:])},
			Note: fmt.Sprintf("%d artifact handoffs across the cut, 0 backward; strongest boundary after %s (%s)",
				forward, b.After, strings.Join(b.Rules, "+")),
		})
		return out
	}
	return out
}

// segmentName names a step span by its first and last step id.
func segmentName(steps []intake.Step) string {
	switch len(steps) {
	case 0:
		return "-"
	case 1:
		return steps[0].ID
	default:
		return steps[0].ID + "-" + steps[len(steps)-1].ID
	}
}

// antipatterns lists the structural smells the scan can see. A hit is a hint
// to challenge the verdict, not a verdict of its own.
func antipatterns(in *intake.Intake, p parallel) []string {
	hits := []string{}
	if n := len(in.Steps); n >= 3 && !p.cyclic && p.ratio <= 1.0 {
		hits = append(hits, "strong_sequential_dependency")
	}
	if n := len(in.Steps); n >= 2 {
		fallback := 0
		for _, s := range in.Steps {
			if s.Verify != nil &&
				(s.Verify.Kind == intake.VerifyManual || s.Verify.Kind == intake.VerifyNone) {
				fallback++
			}
		}
		if float64(fallback)/float64(n) > 0.5 {
			hits = append(hits, "human_fallback_heavy")
		}
	}
	return hits
}
