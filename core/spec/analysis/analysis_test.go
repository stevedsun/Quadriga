package analysis

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/stevedsun/quadriga/core/spec/intake"
)

// Fixture helpers. The analyzer is a pure function, so tests build documents
// from inline YAML and never touch the disk. Names stay domain-neutral: the
// core holds no business nouns.

// parse builds a document from inline YAML, failing the test on a parse
// error.
func parse(t *testing.T, src string) *intake.Document {
	t.Helper()
	doc, issues := intake.Parse("test.yaml", []byte(src))
	if len(issues) > 0 {
		t.Fatalf("fixture has L1 issues: %v", issues)
	}
	return doc
}

// analyze parses and analyzes in one step.
func analyze(t *testing.T, src string) *Report {
	t.Helper()
	return Analyze(parse(t, src))
}

// scoreOf returns the score of one dimension by key.
func scoreOf(t *testing.T, r *Report, key string) int {
	t.Helper()
	for _, d := range r.Dimensions {
		if d.Key == key {
			return d.Score
		}
	}
	t.Fatalf("no dimension %q in report", key)
	return 0
}

// oneStep is the minimal analyzable-shaped process.
const oneStep = `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: Do the work
    actor: tool
    action: Do the work
    in: [{name: src}]
    out: [{name: rows, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
`

// ---------------------------------------------------------------------------
// F-03 acceptance criterion: the scoring function is pure, has no I/O, and
// is unit-testable.
// ---------------------------------------------------------------------------

// TestAnalyzeIsPureAndReproducible: the same document yields the same report,
// and the same bytes parsed twice score identically (F-02 traceability: one
// digest, one verdict).
func TestAnalyzeIsPureAndReproducible(t *testing.T) {
	doc := parse(t, multiStep)
	a := Analyze(doc)
	b := Analyze(doc)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("Analyze is not pure: two runs on the same document differ")
	}
	c := Analyze(parse(t, multiStep))
	if a.Score != c.Score || a.Verdict != c.Verdict {
		t.Fatalf("same bytes, different verdict: %s/%.1f vs %s/%.1f",
			a.Verdict, a.Score, c.Verdict, c.Score)
	}
}

// TestVerdictFromScore pins the score ranges (F-03 4.3).
func TestVerdictFromScore(t *testing.T) {
	cases := []struct {
		score float64
		want  Verdict
	}{
		{14.0, VerdictMultiAgent},
		{9.5, VerdictMultiAgent},
		{9.4, VerdictSplit},
		{6.0, VerdictSplit},
		{5.9, VerdictSingle},
		{0, VerdictSingle},
	}
	for _, tc := range cases {
		if got := VerdictFromScore(tc.score); got != tc.want {
			t.Errorf("VerdictFromScore(%.1f) = %s, want %s", tc.score, got, tc.want)
		}
	}
}

// TestScoreMatchesWeights: the score is the documented weighted sum, so a
// user can recompute it by hand from the printed dimensions.
func TestScoreMatchesWeights(t *testing.T) {
	scores := [6]int{2, 1, 2, 0, 1, 2}
	dims := make([]Dimension, 6)
	for i, s := range scores {
		dims[i] = dim(i, s)
	}
	want := 1.5*2 + 1.2*1 + 1.0*2 + 1.0*0 + 1.5*1 + 0.8*2
	if got := Score(dims); got != want {
		t.Errorf("Score = %.2f, want %.2f", got, want)
	}
}

// ---------------------------------------------------------------------------
// F-03 acceptance criterion: the hard veto rules have unit tests that cover
// every combination.
// ---------------------------------------------------------------------------

// TestVetoCoversEveryCombination enumerates all 3^6 = 729 dimension vectors
// and checks the veto rules against an independent statement of the spec:
//
//   - D5 = 0 and D1 < 2 vetoes to not-suitable, and wins over the second
//     veto;
//   - otherwise D2 = 0 and D3 = 0 vetoes to single-agent;
//   - otherwise no veto fires.
func TestVetoCoversEveryCombination(t *testing.T) {
	for d1 := 0; d1 <= 2; d1++ {
		for d2 := 0; d2 <= 2; d2++ {
			for d3 := 0; d3 <= 2; d3++ {
				for d4 := 0; d4 <= 2; d4++ {
					for d5 := 0; d5 <= 2; d5++ {
						for d6 := 0; d6 <= 2; d6++ {
							v := [6]int{d1, d2, d3, d4, d5, d6}
							got, _, _, ok := Veto(v)

							wantNotSuitable := d5 == 0 && d1 < 2
							wantSingle := !wantNotSuitable && d2 == 0 && d3 == 0

							switch {
							case wantNotSuitable:
								if !ok || got != VerdictNotSuitable {
									t.Errorf("Veto%v = %s ok=%v, want not_suitable_for_automation", v, got, ok)
								}
							case wantSingle:
								if !ok || got != VerdictSingle {
									t.Errorf("Veto%v = %s ok=%v, want single_agent_enough", v, got, ok)
								}
							case ok:
								t.Errorf("Veto%v fired (%s), want no veto", v, got)
							}
						}
					}
				}
			}
		}
	}
}

// TestHardVetoEndToEnd: synthetic intakes that trip each veto through the
// full pipeline, not just the veto function.
func TestHardVetoEndToEnd(t *testing.T) {
	// No machine step can prove completion and the artifacts carry no
	// acceptance: D5 = 0, D1 < 2.
	noAcceptance := `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: Sketch the plan
    actor: llm
    action: Sketch the plan
    in: [{name: src}]
    out: [{name: draft, type: md}]
    verify: {kind: none}
    permissions: []
  - id: s2
    title: Sketch more
    actor: llm
    action: Sketch more
    in: [{name: draft}]
    out: [{name: draft2, type: md}]
    verify: {kind: none}
    permissions: []
`
	if r := analyze(t, noAcceptance); r.Verdict != VerdictNotSuitable {
		t.Errorf("verdict = %s, want not_suitable_for_automation (D5=0, D1<2)", r.Verdict)
	}

	// A pure chain, every step with the same tools and permissions, every
	// step validated: D2 = 0 and D3 = 0 veto to single-agent even though the
	// score may sit above the split threshold.
	chain := `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: a1, type: json, schema: schemas/a1.json}]
    verify: {kind: schema, ref: schemas/a1.json}
    permissions: [fs:read]
    tools: [python]
    duration: 5m
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: a1}]
    out: [{name: a2, type: json, schema: schemas/a2.json}]
    verify: {kind: schema, ref: schemas/a2.json}
    permissions: [fs:read]
    tools: [python]
    duration: 5m
  - id: s3
    title: Third
    actor: tool
    action: Do the third part
    in: [{name: a2}]
    out: [{name: a3, type: json, schema: schemas/a3.json}]
    verify: {kind: schema, ref: schemas/a3.json}
    permissions: [fs:read]
    tools: [python]
    duration: 5m
`
	r := analyze(t, chain)
	if r.Verdict != VerdictSingle {
		t.Errorf("verdict = %s, want single_agent_enough (D2=0, D3=0 overrides the score %.1f)", r.Verdict, r.Score)
	}
	if scoreOf(t, r, "D2") != 0 || scoreOf(t, r, "D3") != 0 {
		t.Fatalf("fixture no longer trips the veto: D2=%d D3=%d", scoreOf(t, r, "D2"), scoreOf(t, r, "D3"))
	}
}

// ---------------------------------------------------------------------------
// F-03 acceptance criterion: every verdict prints a complete evidence chain,
// with no empty fields.
// ---------------------------------------------------------------------------

// multiStep is a mixed fixture: parallel branches, a human gate, differing
// capabilities, one human-judged step.
const multiStep = `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
inputs: [{name: src, type: file}]
steps:
  - id: s1
    title: Prepare the records
    actor: tool
    action: Read the source records and structure them
    in: [{name: src}]
    out: [{name: rows, type: json, schema: schemas/rows.json}]
    verify: {kind: schema, ref: schemas/rows.json}
    human_check: false
    permissions: [fs:read]
    tools: [python]
    context_cost: 12k
    duration: 5m
  - id: s2
    title: Review the records
    actor: llm
    action: Review each record and flag inconsistencies
    in: [{name: rows}]
    out: [{name: flags, type: json, schema: schemas/flags.json}]
    verify: {kind: schema, ref: schemas/flags.json}
    permissions: [net:https]
    tools: [node]
    context_cost: 30k
    duration: 10m
  - id: s3
    title: Aggregate the flags
    actor: tool
    action: Aggregate the flagged records into a report
    in: [{name: flags}]
    out: [{name: report, type: md}]
    verify: {kind: test, ref: checks/report_test.py}
    permissions: [fs:write]
    tools: [python]
    context_cost: 8k
    duration: 4m
  - id: s4
    title: Approve the report
    actor: human
    action: Read the report and approve or send it back
    in: [{name: report}]
    out: [{name: approval, type: md}]
    verify: {kind: manual}
    human_check: true
    permissions: []
    context_cost: 4k
    duration: 10m
`

// TestEvidenceChainComplete: across representative intakes, every dimension
// carries evidence, every boundary carries rules and matching evidence, and
// no documented field of the report is empty.
func TestEvidenceChainComplete(t *testing.T) {
	fixtures := map[string]string{
		"multi-step": multiStep,
		"single":     oneStep,
		"no-acceptance": `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: Sketch
    actor: llm
    action: Sketch something
    in: [{name: src}]
    out: [{name: draft, type: md}]
    verify: {kind: none}
    permissions: []`,
	}
	for name, src := range fixtures {
		r := analyze(t, src)
		if r.Verdict == "" {
			t.Errorf("%s: verdict is empty", name)
		}
		if r.WeightVersion == "" {
			t.Errorf("%s: weight_version is empty", name)
		}
		if r.IntakeDigest == "" {
			t.Errorf("%s: intake_digest is empty", name)
		}
		if len(r.Dimensions) != 6 {
			t.Fatalf("%s: %d dimensions, want 6", name, len(r.Dimensions))
		}
		for _, d := range r.Dimensions {
			if d.Score < 0 || d.Score > 2 {
				t.Errorf("%s: %s score %d out of range", name, d.Key, d.Score)
			}
			if len(d.Evidence) == 0 {
				t.Errorf("%s: %s has no evidence", name, d.Key)
			}
			for _, ev := range d.Evidence {
				if ev == "" {
					t.Errorf("%s: %s has an empty evidence line", name, d.Key)
				}
			}
		}
		for _, b := range r.Boundaries {
			if len(b.Rules) == 0 || len(b.Evidence) == 0 {
				t.Errorf("%s: boundary after %s has no rules or evidence", name, b.After)
			}
			if len(b.Evidence) != len(b.Rules) {
				t.Errorf("%s: boundary after %s: %d rules but %d evidence lines",
					name, b.After, len(b.Rules), len(b.Evidence))
			}
		}
		for _, bl := range r.Blockers {
			if bl.Issue == "" || bl.Advice == "" {
				t.Errorf("%s: blocker %+v misses issue or advice", name, bl)
			}
		}
		if r.Review.MissingAcceptance.Steps == nil {
			t.Errorf("%s: missing_acceptance.steps is nil", name)
		}
		if r.AntipatternHits == nil {
			t.Errorf("%s: antipattern_hits is nil", name)
		}
	}
}

// ---------------------------------------------------------------------------
// F-03 acceptance criterion: each boundary rule R1-R7 fires exactly on its
// documented condition.
// ---------------------------------------------------------------------------

// TestBoundaryRules holds everything constant except one rule's condition,
// per fixture, and asserts exactly that rule fires between s1 and s2. The
// "none" case proves the constant base fires nothing.
func TestBoundaryRules(t *testing.T) {
	cases := []struct {
		rule string
		src  string
	}{
		{"none", `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: rows, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
    context_cost: 1k
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: rows}]
    out: [{name: out2, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
`},
		// R1: the out contract changes across the boundary.
		{"R1", `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: rows, type: csv}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
    context_cost: 1k
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: rows}]
    out: [{name: out2, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
`},
		// R2: permission domains differ.
		{"R2", `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: rows, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
    context_cost: 1k
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: rows}]
    out: [{name: out2, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [net:https]
    tools: [python]
`},
		// R3: tool sets do not overlap.
		{"R3", `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: rows, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
    context_cost: 1k
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: rows}]
    out: [{name: out2, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [node]
`},
		// R4: s2 consumes a global input, not s1's output: a parallel branch.
		{"R4", `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
inputs: [{name: other}]
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: rows, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
    context_cost: 1k
  - id: s2
    title: Second
    actor: tool
    action: Do an independent part
    in: [{name: other}]
    out: [{name: out2, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
`},
		// R5: accumulated context crosses 70% of one 200k window.
		{"R5", `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: rows, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
    context_cost: 150k
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: rows}]
    out: [{name: out2, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
`},
		// R6: s1 ends at a human checkpoint.
		{"R6", `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: rows, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    human_check: true
    permissions: [fs:read]
    tools: [python]
    context_cost: 1k
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: rows}]
    out: [{name: out2, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
`},
		// R7: s1 has no completion check.
		{"R7", `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: rows, type: json}]
    verify: {kind: none}
    permissions: [fs:read]
    tools: [python]
    context_cost: 1k
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: rows}]
    out: [{name: out2, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    tools: [python]
`},
	}

	for _, tc := range cases {
		r := analyze(t, tc.src)
		var got *Boundary
		for i := range r.Boundaries {
			if r.Boundaries[i].After == "s1" {
				got = &r.Boundaries[i]
			}
		}
		if tc.rule == "none" {
			if got != nil {
				t.Errorf("base fixture fired %v; the rule fixtures inherit it, so every case below would fail", got.Rules)
			}
			continue
		}
		if got == nil {
			t.Fatalf("%s: no boundary after s1", tc.rule)
		}
		if len(got.Rules) != 1 || got.Rules[0] != tc.rule {
			t.Errorf("%s: rules = %v, want [%s]", tc.rule, got.Rules, tc.rule)
		}
		if len(got.Evidence) != 1 {
			t.Errorf("%s: evidence = %q, want exactly one line", tc.rule, got.Evidence)
		}
	}
}

// ---------------------------------------------------------------------------
// BUG-17: R1 compares the artifact schema, not only type/format. Same format
// with a different schema file is still a contract change.
// ---------------------------------------------------------------------------

// r1Fixture builds a two-step chain holding every rule constant except the
// out schemas, which the two cases vary.
const r1Fixture = `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: rows, type: json, schema: schemas/%s}]
    verify: {kind: schema, ref: schemas/%s}
    permissions: [fs:read]
    tools: [python]
    context_cost: 1k
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: rows}]
    out: [{name: out2, type: json, schema: schemas/%s}]
    verify: {kind: schema, ref: schemas/%s}
    permissions: [fs:read]
    tools: [python]
`

// TestR1ComparesArtifactSchema: a schema change between adjacent steps fires
// R1; identical contracts fire nothing.
func TestR1ComparesArtifactSchema(t *testing.T) {
	r := analyze(t, fmt.Sprintf(r1Fixture, "rows.json", "rows.json", "out2.json", "out2.json"))
	var got *Boundary
	for i := range r.Boundaries {
		if r.Boundaries[i].After == "s1" {
			got = &r.Boundaries[i]
		}
	}
	if got == nil {
		t.Fatal("no boundary after s1: a schema change is an artifact contract change and must fire R1")
	}
	if len(got.Rules) != 1 || got.Rules[0] != "R1" {
		t.Errorf("rules after s1 = %v, want exactly [R1]", got.Rules)
	}
	if len(got.Evidence) != 1 {
		t.Errorf("evidence = %q, want exactly one line", got.Evidence)
	}

	r = analyze(t, fmt.Sprintf(r1Fixture, "rows.json", "rows.json", "rows.json", "rows.json"))
	for _, b := range r.Boundaries {
		if b.After == "s1" {
			t.Errorf("identical contracts fired %v: R1 must not fire on every pair", b.Rules)
		}
	}
}

// ---------------------------------------------------------------------------
// BUG-18: a consumer listed before its producer is an ordered pair, not a
// parallel branch. R4 must require independence in both directions, and the
// minimal split must never cut between them.
// ---------------------------------------------------------------------------

// reversedPair lists a consumer before its producer, with differing
// permissions, tools, and contracts so R1-R3 also fire.
const reversedPair = `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: consume
    title: Consume the records
    actor: tool
    action: Read the records and summarize them
    in: [{name: rows}]
    out: [{name: report, type: md}]
    verify: {kind: test, ref: checks/report_test.py}
    permissions: [fs:read]
    tools: [python]
    context_cost: 1k
  - id: produce
    title: Produce the records
    actor: tool
    action: Build the records from the source
    in: [{name: src}]
    out: [{name: rows, type: json, schema: schemas/rows.json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [net:https]
    tools: [node]
`

// sortedPair is the same two steps in execution order.
const sortedPair = `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
inputs: [{name: src}]
steps:
  - id: produce
    title: Produce the records
    actor: tool
    action: Build the records from the source
    in: [{name: src}]
    out: [{name: rows, type: json, schema: schemas/rows.json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [net:https]
    tools: [node]
    context_cost: 1k
  - id: consume
    title: Consume the records
    actor: tool
    action: Read the records and summarize them
    in: [{name: rows}]
    out: [{name: report, type: md}]
    verify: {kind: test, ref: checks/report_test.py}
    permissions: [fs:read]
    tools: [python]
`

// rulesAfter returns the rules of the boundary after one step, or nil.
func rulesAfter(r *Report, step string) []string {
	for _, b := range r.Boundaries {
		if b.After == step {
			return b.Rules
		}
	}
	return nil
}

// hasRule reports whether the rule list contains one rule.
func hasRule(rules []string, rule string) bool {
	for _, r := range rules {
		if r == rule {
			return true
		}
	}
	return false
}

// TestR4RequiresNoDependencyEitherDirection: a reversed dependency pair is
// strictly ordered, so R4 must not call it a parallel branch.
func TestR4RequiresNoDependencyEitherDirection(t *testing.T) {
	r := analyze(t, reversedPair)
	rules := rulesAfter(r, "consume")
	if rules == nil {
		t.Fatal("no boundary after consume: R1-R3 must still fire on the contract change")
	}
	if hasRule(rules, "R4") {
		t.Errorf("rules after consume = %v: consume depends on produce, so the pair is ordered, not parallel", rules)
	}
}

// TestOutOfOrderIntakeMatchesSorted: the boundary rules at the cut between
// the two steps are the same whichever order the steps are listed in.
func TestOutOfOrderIntakeMatchesSorted(t *testing.T) {
	reversed := rulesAfter(analyze(t, reversedPair), "consume")
	sorted := rulesAfter(analyze(t, sortedPair), "produce")
	if !reflect.DeepEqual(reversed, sorted) {
		t.Errorf("boundary rules at the cut differ by listing order: %v (out of order) vs %v (sorted)",
			reversed, sorted)
	}
	if hasRule(reversed, "R4") || hasRule(sorted, "R4") {
		t.Errorf("R4 fired on an ordered pair: %v / %v", reversed, sorted)
	}
}
