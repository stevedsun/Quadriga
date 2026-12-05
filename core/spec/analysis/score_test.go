package analysis

import (
	"fmt"
	"strings"
	"testing"
)

// Dimension fixtures: one process per score band, so a regression names the
// exact rule that moved. Human gates are excluded from D1, D3, and D5, and a
// human step appears wherever that exclusion matters.

// TestD1Decomposability scores the three bands.
func TestD1Decomposability(t *testing.T) {
	cases := []struct {
		want int
		src  string
	}{
		{2, `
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
    permissions: [fs:read]`},
		{1, `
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
    verify: {kind: manual}
    permissions: [fs:read]
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: rows}]
    out: [{name: out2, type: json}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]`},
		{0, `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    verify: {kind: manual}
    permissions: [fs:read]`},
	}
	for _, tc := range cases {
		if got := scoreOf(t, analyze(t, tc.src), "D1"); got != tc.want {
			t.Errorf("D1 = %d, want %d", got, tc.want)
		}
	}
}

// TestD2Parallelism: a pure chain scores 0, a fan-out with every duration
// declared scores by the duration estimate, and a missing duration falls
// back to the step-count estimate.
func TestD2Parallelism(t *testing.T) {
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
    out: [{name: a1, type: json}]
    verify: {kind: schema, ref: schemas/a1.json}
    permissions: [fs:read]
    duration: 5m
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: a1}]
    out: [{name: a2, type: json}]
    verify: {kind: schema, ref: schemas/a2.json}
    permissions: [fs:read]
    duration: 5m
`
	if got := scoreOf(t, analyze(t, chain), "D2"); got != 0 {
		t.Errorf("chain D2 = %d, want 0 (ratio 1.0)", got)
	}

	// One producer, three parallel consumers, one join: work 5 steps over a
	// critical path of 2 = ratio 2.5, using durations.
	fanout := `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: Split
    actor: tool
    action: Split the work
    in: [{name: src}]
    out: [{name: a1, type: json}]
    verify: {kind: schema, ref: schemas/a1.json}
    permissions: [fs:read]
    duration: 2m
  - id: s2
    title: Part one
    actor: tool
    action: Do part one
    in: [{name: a1}]
    out: [{name: b1, type: json}]
    verify: {kind: schema, ref: schemas/b1.json}
    permissions: [fs:read]
    duration: 10m
  - id: s3
    title: Part two
    actor: tool
    action: Do part two
    in: [{name: a1}]
    out: [{name: b2, type: json}]
    verify: {kind: schema, ref: schemas/b2.json}
    permissions: [fs:read]
    duration: 10m
  - id: s4
    title: Part three
    actor: tool
    action: Do part three
    in: [{name: a1}]
    out: [{name: b3, type: json}]
    verify: {kind: schema, ref: schemas/b3.json}
    permissions: [fs:read]
    duration: 10m
  - id: s5
    title: Join
    actor: tool
    action: Join the parts
    in: [{name: b1}, {name: b2}, {name: b3}]
    out: [{name: out, type: json}]
    verify: {kind: schema, ref: schemas/out.json}
    permissions: [fs:read]
    duration: 2m
`
	r := analyze(t, fanout)
	if got := scoreOf(t, r, "D2"); got != 2 {
		t.Errorf("fan-out D2 = %d, want 2 (ratio 2.5)", got)
	}
	found := false
	for _, ev := range r.Dimensions[1].Evidence {
		if strings.Contains(ev, "duration estimate") {
			found = true
		}
	}
	if !found {
		t.Errorf("D2 evidence does not say which estimate was used: %q", r.Dimensions[1].Evidence)
	}

	// Same shape, one duration missing: the estimate falls back to step
	// count, which scores this shape 1 (5 steps over a path of 3). The
	// evidence must say which estimate produced the number.
	noDur := strings.Replace(fanout, "    duration: 10m\n  - id: s3", "\n  - id: s3", 1)
	r = analyze(t, noDur)
	if got := scoreOf(t, r, "D2"); got != 1 {
		t.Errorf("fan-out without durations D2 = %d, want 1 (step-count estimate: 5 steps over a path of 3)", got)
	}
	found = false
	for _, ev := range r.Dimensions[1].Evidence {
		if strings.Contains(ev, "step-count estimate") {
			found = true
		}
	}
	if !found {
		t.Errorf("D2 evidence does not name the fallback: %q", r.Dimensions[1].Evidence)
	}
}

// TestD3Complementarity: uniform capabilities score 0, overlapping
// differences score 1, disjoint permission domains and tool sets score 2.
func TestD3Complementarity(t *testing.T) {
	cases := []struct {
		want int
		src  string
	}{
		{0, `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: a1, type: json}]
    verify: {kind: schema, ref: schemas/a1.json}
    permissions: [fs:read]
    tools: [python]
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: a1}]
    out: [{name: a2, type: json}]
    verify: {kind: schema, ref: schemas/a2.json}
    permissions: [fs:read]
    tools: [python]`},
		{1, `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: a1, type: json}]
    verify: {kind: schema, ref: schemas/a1.json}
    permissions: [fs:read, fs:write]
    tools: [python, node]
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: a1}]
    out: [{name: a2, type: json}]
    verify: {kind: schema, ref: schemas/a2.json}
    permissions: [fs:read, net:https]
    tools: [python, curl]`},
		{2, `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: a1, type: json}]
    verify: {kind: schema, ref: schemas/a1.json}
    permissions: [fs:read]
    tools: [python]
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: src}]
    out: [{name: a2, type: json}]
    verify: {kind: schema, ref: schemas/a2.json}
    permissions: [net:https]
    tools: [node]`},
	}
	for _, tc := range cases {
		if got := scoreOf(t, analyze(t, tc.src), "D3"); got != tc.want {
			t.Errorf("D3 = %d, want %d", got, tc.want)
		}
	}
}

// TestD4Handoff: an untyped artifact forces the whole context across (0), a
// typed artifact without a schema is the structured middle (1), and a typed
// artifact with a schema is file plus pointer (2).
func TestD4Handoff(t *testing.T) {
	handoff := func(outDecl string) string {
		return `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    ` + outDecl + `
    verify: {kind: schema, ref: schemas/a1.json}
    permissions: [fs:read]
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: a1}]
    out: [{name: a2, type: json}]
    verify: {kind: schema, ref: schemas/a2.json}
    permissions: [fs:read]`
	}
	cases := []struct {
		want    int
		outDecl string
	}{
		{0, "out: [{name: a1}]"},
		{1, "out: [{name: a1, type: json}]"},
		{2, "out: [{name: a1, type: json, schema: schemas/a1.json}]"},
	}
	for _, tc := range cases {
		if got := scoreOf(t, analyze(t, handoff(tc.outDecl)), "D4"); got != tc.want {
			t.Errorf("D4 with %q = %d, want %d", tc.outDecl, got, tc.want)
		}
	}
}

// TestD5Determinism: none, some, all — judged by verify.kind, human steps
// excluded.
func TestD5Determinism(t *testing.T) {
	base := `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: a1, type: json}]
    verify: %s
    permissions: [fs:read]
  - id: s2
    title: Second
    actor: %s
    action: Do the second part
    in: [{name: a1}]
    out: [{name: a2, type: md}]
    verify: {kind: manual}
    permissions: []`
	cases := []struct {
		want     int
		s1verify string
		s2actor  string
	}{
		// s1 unvalidated, s2 human: no machine step has a validator.
		{0, "{kind: none}", "human"},
		// s1 validated, s2 human: 1 of 1 machine step.
		{2, "{kind: schema, ref: schemas/a1.json}", "human"},
	}
	for _, tc := range cases {
		src := replaceTwo(base, tc.s1verify, tc.s2actor)
		if got := scoreOf(t, analyze(t, src), "D5"); got != tc.want {
			t.Errorf("D5 = %d, want %d", got, tc.want)
		}
	}

	// Mixed machine steps: one validated, one judged.
	mixed := `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: First
    actor: tool
    action: Do the first part
    in: [{name: src}]
    out: [{name: a1, type: json}]
    verify: {kind: schema, ref: schemas/a1.json}
    permissions: [fs:read]
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: a1}]
    out: [{name: a2, type: md}]
    verify: {kind: manual}
    permissions: []`
	if got := scoreOf(t, analyze(t, mixed), "D5"); got != 1 {
		t.Errorf("mixed D5 = %d, want 1", got)
	}
}

// replaceTwo fills the two %s placeholders of the D5 fixture.
func replaceTwo(base, s1verify, s2actor string) string {
	out := strings.Replace(base, "verify: %s", "verify: "+s1verify, 1)
	return strings.Replace(out, "actor: %s", "actor: "+s2actor, 1)
}

// TestD6Scale: one or two steps are enough, three to five are a small split,
// more than five that overflow one window need the split.
func TestD6Scale(t *testing.T) {
	// step builds step number i (1-based) chained to the previous one.
	step := func(i int) string {
		id := string(rune('a' + i - 1))
		in := "{name: src}"
		if i > 1 {
			prev := string(rune('a' + i - 2))
			in = "{name: " + prev + "}"
		}
		return `
  - id: ` + id + `
    title: Step ` + id + `
    actor: tool
    action: Do step ` + id + `
    in: [` + in + `]
    out: [{name: ` + id + `, type: json}]
    verify: {kind: schema, ref: schemas/a.json}
    permissions: [fs:read]`
	}
	process := func(n int, cost string) string {
		src := `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:`
		for i := 1; i <= n; i++ {
			src += step(i)
			if cost != "" {
				src += "\n    context_cost: " + cost
			}
		}
		return src
	}

	cases := []struct {
		want int
		n    int
		cost string
	}{
		{0, 1, ""},
		{0, 2, ""},
		{1, 3, ""},
		{1, 5, ""},
		{1, 7, "10k"}, // 70k declared: fits one window
		{2, 7, "40k"}, // 280k declared: exceeds one window
	}
	for _, tc := range cases {
		if got := scoreOf(t, analyze(t, process(tc.n, tc.cost)), "D6"); got != tc.want {
			t.Errorf("D6 with %d steps, cost %q = %d, want %d", tc.n, tc.cost, got, tc.want)
		}
	}
}

// TestReviewClasses pins the three review reports of F-03 4.5.
func TestReviewClasses(t *testing.T) {
	src := `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - id: s1
    title: Draft
    actor: llm
    action: Draft the notes
    in: [{name: src}]
    out: [{name: notes, type: md}]
    verify: {kind: none}
    permissions: []
  - id: s2
    title: Redraft
    actor: llm
    action: Redraft the notes
    in: [{name: src}]
    out: [{name: notes, type: md}]
    verify: {kind: none}
    permissions: []
  - id: s3
    title: Approve
    actor: human
    action: Read the notes and approve them
    in: [{name: notes}]
    out: [{name: approval, type: md}]
    verify: {kind: manual}
    human_check: true
    permissions: []
  - id: s4
    title: Sign off the machine part
    actor: tool
    action: Produce the sign-off record
    in: [{name: approval}]
    out: [{name: signoff, type: md}]
    verify: {kind: schema, ref: schemas/signoff.json}
    human_check: true
    permissions: [fs:read]`
	r := analyze(t, src)

	// s1's whole out set is also produced by s2.
	if len(r.Review.RedundantSteps) != 1 ||
		r.Review.RedundantSteps[0].Step != "s1" ||
		r.Review.RedundantSteps[0].AlsoProducedBy != "s2" {
		t.Errorf("redundant steps = %+v, want s1 shadowed by s2", r.Review.RedundantSteps)
	}

	// Both machine steps lack a validator: share 1.0 (s4 has one).
	ma := r.Review.MissingAcceptance
	if len(ma.Steps) != 2 || ma.Share != 0.67 {
		t.Errorf("missing acceptance = %+v, want s1 and s2 at share 0.67", ma)
	}

	// s3 is a human gate; s4 is a machine step that ends at a checkpoint.
	// Both stay with a human, each with its own marker.
	markers := map[string]string{}
	for _, w := range r.Review.WorkForHuman {
		markers[w.Step] = w.Reason
	}
	if _, ok := markers["s3"]; !ok {
		t.Errorf("work for human = %+v, want s3 listed as a gate", r.Review.WorkForHuman)
	}
	if reason, ok := markers["s4"]; !ok || !strings.Contains(reason, "human_check") {
		t.Errorf("work for human on s4 = %q, want the human_check marker", reason)
	}

	// human_fallback_heavy: two of three steps verify none.
	found := false
	for _, h := range r.AntipatternHits {
		if h == "human_fallback_heavy" {
			found = true
		}
	}
	if !found {
		t.Errorf("antipatterns = %q, want human_fallback_heavy", r.AntipatternHits)
	}
}

// TestAntipatternStrongSequential: a pure chain with no parallel branch is
// reported, even when the score alone would not show it.
func TestAntipatternStrongSequential(t *testing.T) {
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
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: a1}]
    out: [{name: a2, type: json, schema: schemas/a2.json}]
    verify: {kind: schema, ref: schemas/a2.json}
    permissions: [fs:write]
    tools: [node]
  - id: s3
    title: Third
    actor: tool
    action: Do the third part
    in: [{name: a2}]
    out: [{name: a3, type: json, schema: schemas/a3.json}]
    verify: {kind: schema, ref: schemas/a3.json}
    permissions: [net:https]
    tools: [curl]
`
	r := analyze(t, chain)
	found := false
	for _, h := range r.AntipatternHits {
		if h == "strong_sequential_dependency" {
			found = true
		}
	}
	if !found {
		t.Errorf("antipatterns = %q, want strong_sequential_dependency", r.AntipatternHits)
	}
}

// TestMinimalSplit: the split cuts at the strongest boundary and counts the
// handoffs it buys.
func TestMinimalSplit(t *testing.T) {
	r := analyze(t, multiStep)
	if r.Verdict != VerdictSplit && r.Verdict != VerdictMultiAgent {
		t.Fatalf("fixture verdict = %s; the minimal split is only offered with a split verdict", r.Verdict)
	}
	if len(r.MinimalSplit) != 1 {
		t.Fatalf("minimal split = %+v, want exactly one", r.MinimalSplit)
	}
	s := r.MinimalSplit[0]
	if len(s.Agents) != 2 {
		t.Fatalf("split agents = %q, want two segments", s.Agents)
	}
	// The strongest boundaries in the fixture are after s1 and after s2
	// (both [R1 R2 R3]: the schema change makes both cuts contract changes).
	// Ties go to the earliest, so the cut falls after s1.
	if !strings.Contains(s.Note, "after s1") {
		t.Errorf("split note = %q, want the cut after s1 (earliest of the strongest boundaries)", s.Note)
	}
	if !strings.Contains(s.Note, "1 artifact handoffs") {
		t.Errorf("split note = %q, want the rows artifact counted as the one handoff", s.Note)
	}
}

// TestParseCost pins the context_cost readings the budget rules depend on.
func TestParseCost(t *testing.T) {
	cases := []struct {
		in   string
		want float64
	}{
		{"", 0},
		{"40000", 40000},
		{"12k", 12000},
		{"1.5k", 1500},
		{"2m", 2000000},
		{"bogus", 0},
	}
	for _, tc := range cases {
		if got := parseCost(tc.in); got != tc.want {
			t.Errorf("parseCost(%q) = %g, want %g", tc.in, got, tc.want)
		}
	}
}

// ---------------------------------------------------------------------------
// BUG-19: every duration zero must not print NaN; the estimate falls back to
// the step count and says so.
// ---------------------------------------------------------------------------

// d2Durations is a two-step chain whose every step declares a duration; %s
// fills both.
const d2Durations = `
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
    duration: %s
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: a1}]
    out: [{name: a2, type: json, schema: schemas/a2.json}]
    verify: {kind: schema, ref: schemas/a2.json}
    permissions: [fs:read]
    tools: [python]
    duration: %s
`

// TestD2ZeroDurationsFallBackToStepCount: every duration zero must not print
// NaN; the estimate falls back to the step count and says so, and the score
// matches any other uniform duration set.
func TestD2ZeroDurationsFallBackToStepCount(t *testing.T) {
	r := analyze(t, fmt.Sprintf(d2Durations, "0s", "0s"))
	var d2 *Dimension
	for i := range r.Dimensions {
		if r.Dimensions[i].Key == "D2" {
			d2 = &r.Dimensions[i]
		}
	}
	if d2 == nil {
		t.Fatal("no D2 dimension")
	}
	for _, ev := range d2.Evidence {
		if strings.Contains(ev, "NaN") {
			t.Errorf("D2 evidence = %q: a zero critical path must fall back to the step-count estimate, not print NaN", ev)
		}
	}
	var namesEstimate bool
	for _, ev := range d2.Evidence {
		if strings.Contains(ev, "step-count estimate") {
			namesEstimate = true
		}
	}
	if !namesEstimate {
		t.Errorf("D2 evidence = %q, want the step-count estimate named as the one used", d2.Evidence)
	}
	// The score for all-zero durations equals the score for a uniform set.
	uniform := analyze(t, fmt.Sprintf(d2Durations, "5m", "5m"))
	var d2Uniform *Dimension
	for i := range uniform.Dimensions {
		if uniform.Dimensions[i].Key == "D2" {
			d2Uniform = &uniform.Dimensions[i]
		}
	}
	if d2.Score != d2Uniform.Score {
		t.Errorf("D2 score for zero durations = %d, want %d (the uniform-duration score)", d2.Score, d2Uniform.Score)
	}
}

// ---------------------------------------------------------------------------
// BUG-18: the minimal split must never place a producer after its consumer.
// ---------------------------------------------------------------------------

// TestMinimalSplitRejectsIllegalCut: a reversed pair whose single boundary
// is illegal produces no split, not a deadlocking one.
func TestMinimalSplitRejectsIllegalCut(t *testing.T) {
	r := analyze(t, reversedPair)
	if len(r.Boundaries) == 0 {
		t.Fatal("fixture produces no boundaries; R1-R3 must fire")
	}
	if len(r.MinimalSplit) != 0 {
		s := r.MinimalSplit[0]
		t.Errorf("minimal split = %+v: the only cut places the consumer before its producer", s)
	}
}

// TestMinimalSplitFallsBackToLegalCut: the strongest boundary is illegal, so
// the split falls back to the next strongest legal cut.
func TestMinimalSplitFallsBackToLegalCut(t *testing.T) {
	src := `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
inputs: [{name: src}]
steps:
  - id: consume
    title: Consume the records
    actor: tool
    action: Read the records and summarize them
    in: [{name: rows}]
    out: [{name: c1, type: json, schema: schemas/c1.json}]
    verify: {kind: none}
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
  - id: reader
    title: Read the records again
    actor: tool
    action: Read the records once more
    in: [{name: rows}]
    out: [{name: u1, type: json, schema: schemas/u1.json}]
    verify: {kind: schema, ref: schemas/u1.json}
    permissions: [fs:read]
    tools: [python]
`
	r := analyze(t, src)
	// The boundary after consume is the strongest (R1 R2 R3 R7) but its cut
	// is illegal: consume, on the left, consumes from produce, on the right.
	if len(r.MinimalSplit) != 1 {
		t.Fatalf("minimal split = %+v, want exactly one: the legal cut after produce", r.MinimalSplit)
	}
	s := r.MinimalSplit[0]
	if !strings.Contains(s.Note, "after produce") {
		t.Errorf("split note = %q, want the legal cut after produce, not the illegal one after consume", s.Note)
	}
	if len(s.Agents) != 2 || s.Agents[0] != "consume-produce" || s.Agents[1] != "reader" {
		t.Errorf("split agents = %q, want [consume-produce reader]", s.Agents)
	}
}

// TestMinimalSplitCountsEveryCrossingEdge: the handoff note counts every
// artifact edge that crosses the cut, in either direction.
func TestMinimalSplitCountsEveryCrossingEdge(t *testing.T) {
	src := `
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
    context_cost: 1k
  - id: s2
    title: Second
    actor: tool
    action: Do the second part
    in: [{name: a1}]
    out: [{name: a2, type: json, schema: schemas/a2.json}]
    verify: {kind: schema, ref: schemas/a2.json}
    permissions: [fs:read]
    tools: [python]
  - id: s3
    title: Third
    actor: tool
    action: Combine both parts
    in: [{name: a1}, {name: a2}]
    out: [{name: a3, type: md}]
    verify: {kind: test, ref: checks/a3_test.py}
    permissions: [net:https]
    tools: [node]
`
	r := analyze(t, src)
	if len(r.MinimalSplit) != 1 {
		t.Fatalf("minimal split = %+v, want exactly one", r.MinimalSplit)
	}
	s := r.MinimalSplit[0]
	if !strings.Contains(s.Note, "after s2") {
		t.Errorf("split note = %q, want the cut after s2 (the only boundary)", s.Note)
	}
	if !strings.Contains(s.Note, "2 artifact handoffs") {
		t.Errorf("split note = %q, want both crossing edges counted (a1 and a2)", s.Note)
	}
}
