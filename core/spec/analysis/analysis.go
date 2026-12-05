// Package analysis implements F-03, workflow analysis and suitability
// assessment. It extracts agent boundary candidates from a structured intake
// (F-02) with deterministic rules and scores the process on six dimensions to
// produce one of the documented verdicts.
//
// The analyzer is a pure function of the intake document: no file reads, no
// clock, no randomness. The same document yields the same score, every number
// carries the evidence that produced it, and the weight version travels with
// the result, so a user can challenge one rule at a time instead of the whole
// verdict (F-03 failure mode "black-box weights").
package analysis

import (
	"math"

	"github.com/stevedsun/quadriga/core/spec/intake"
)

// Verdict is the three-way suitability answer, plus the split range between
// the extremes (F-03 sections 2 and 4.3).
type Verdict string

// The four verdict values. The score ranges produce the first three; the hard
// veto rules can override any of them with VerdictNotSuitable.
const (
	VerdictMultiAgent  Verdict = "multi_agent_recommended"
	VerdictSplit       Verdict = "split_possible"
	VerdictSingle      Verdict = "single_agent_enough"
	VerdictNotSuitable Verdict = "not_suitable_for_automation"
)

// Budget constants (F-03 4.2, rule R5). One window budget is a fixed token
// estimate, documented so it is easy to challenge; it is a constant, not a
// configuration, because two analysts must score the same process identically.
const (
	// WindowBudget is one context window, in tokens.
	WindowBudget = 200_000
	// SplitBudget is the accumulated context that forces a boundary: 70% of
	// one window.
	SplitBudget = WindowBudget * 0.7
)

// Dimension scores, see F-03 4.3. The weight vector is part of the output
// contract: the score must be recomputable by hand.
var weights = [6]float64{1.5, 1.2, 1.0, 1.0, 1.5, 0.8}

// MaxScore is the weighted sum with every dimension at 2.
const MaxScore = 14.0

// WeightVersion names the weight vector. When the weights are calibrated on
// an evaluation set, the version changes and old verdicts stay explainable
// (F-03 failure mode "false positive").
const WeightVersion = "f03-w1"

// Dimension is one scored axis with its evidence.
type Dimension struct {
	Key      string   `json:"key"`
	Name     string   `json:"name"`
	Score    int      `json:"score"`
	Weight   float64  `json:"weight"`
	Evidence []string `json:"evidence"`
}

// Boundary is a candidate agent boundary after one step. Rules are the R1-R7
// conditions that fired; merging candidates is F-04's job, not this one.
type Boundary struct {
	After    string   `json:"after"`
	Rules    []string `json:"rules"`
	Evidence []string `json:"evidence"`
}

// Blocker is one thing to fix before the verdict can be trusted or the
// process orchestrated. Step is empty for process-level blockers.
type Blocker struct {
	Step   string `json:"step,omitempty"`
	Issue  string `json:"issue"`
	Advice string `json:"advice"`
}

// Split is a minimal viable split: the segment spans and the handoff cost.
type Split struct {
	Agents []string `json:"agents"`
	Note   string   `json:"note"`
}

// Report is the analysis result, the shape of analysis.json (F-02 4.8
// traceability: intake_digest ties the verdict to the exact input).
type Report struct {
	Verdict         Verdict     `json:"verdict"`
	Score           float64     `json:"score"`
	MaxScore        float64     `json:"max_score"`
	WeightVersion   string      `json:"weight_version"`
	IntakeDigest    string      `json:"intake_digest"`
	Dimensions      []Dimension `json:"dimensions"`
	Boundaries      []Boundary  `json:"boundaries"`
	MinimalSplit    []Split     `json:"minimal_split"`
	Blockers        []Blocker   `json:"blockers"`
	AntipatternHits []string    `json:"antipattern_hits"`
	Review          Review      `json:"review"`
}

// Analyze runs boundary extraction, scoring, and process review on one intake
// document. It performs no I/O; the CLI refuses to call it below the
// analyzable level (F-03 4.1).
func Analyze(d *intake.Document) *Report {
	in := d.Intake
	par := parallelism(in)

	dims := []Dimension{
		d1Decomposability(in),
		d2Parallelism(in, par),
		d3Complementarity(in),
		d4Handoff(in),
		d5Determinism(in),
		d6Scale(in),
	}

	score := Score(dims)
	verdict := VerdictFromScore(score)

	blockers := []Blocker{}
	if v, issue, advice, ok := Veto(Vector(dims)); ok {
		verdict = v
		blockers = append(blockers, Blocker{Issue: issue, Advice: advice})
	}
	blockers = append(blockers, stepBlockers(in)...)

	bounds := Boundaries(in)

	splits := []Split{}
	if verdict == VerdictMultiAgent || verdict == VerdictSplit {
		splits = MinimalSplit(in, bounds)
	}

	return &Report{
		Verdict:         verdict,
		Score:           score,
		MaxScore:        MaxScore,
		WeightVersion:   WeightVersion,
		IntakeDigest:    d.Digest,
		Dimensions:      dims,
		Boundaries:      bounds,
		MinimalSplit:    splits,
		Blockers:        blockers,
		AntipatternHits: antipatterns(in, par),
		Review:          review(in),
	}
}

// Vector packs the six dimension scores in D1..D6 order.
func Vector(dims []Dimension) [6]int {
	var v [6]int
	for i, d := range dims {
		if i < len(v) {
			v[i] = d.Score
		}
	}
	return v
}

// Score is the weighted sum, rounded to one decimal so the printed number is
// exactly what a user recomputes by hand.
func Score(dims []Dimension) float64 {
	var s float64
	for i, d := range dims {
		if i < len(weights) {
			s += weights[i] * float64(d.Score)
		}
	}
	return math.Round(s*10) / 10
}

// VerdictFromScore maps the score ranges (F-03 4.3):
//
//	>= 9.5  multi-agent recommended
//	>= 6.0  a split is possible; offer the minimal split
//	<  6.0  a single agent is enough
func VerdictFromScore(score float64) Verdict {
	switch {
	case score >= 9.5:
		return VerdictMultiAgent
	case score >= 6.0:
		return VerdictSplit
	default:
		return VerdictSingle
	}
}

// Veto applies the hard veto rules (F-03 4.3) to a D1..D6 vector. A veto
// overrides the score:
//
//   - D5 = 0 and D1 < 2: not suitable for automation. A forced score without
//     acceptance criteria is more dangerous than no score.
//   - D2 = 0 and D3 = 0: a single agent is enough. A split only adds
//     coordination cost.
//
// The first veto wins. The human_check condition is not a verdict override:
// it is reported per step in blockers, because the blocking mechanism is a
// runtime concern of F-05.
func Veto(v [6]int) (verdict Verdict, issue, advice string, ok bool) {
	if v[4] == 0 && v[0] < 2 {
		return VerdictNotSuitable, "d5_zero_and_d1_below_two",
			"add acceptance criteria first: a score forced without a machine check is worse than no score", true
	}
	if v[1] == 0 && v[2] == 0 {
		return VerdictSingle, "d2_zero_and_d3_zero",
			"a split only adds coordination cost: no parallelism and no capability difference", true
	}
	return "", "", "", false
}
