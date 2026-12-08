package planning

// F-04 acceptance criteria, one test each, plus the constraint-table rows
// they stand on. The planner is a pure function of the intake, so fixtures
// are inline YAML and nothing touches the disk.

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stevedsun/quadriga/core/spec"
	"github.com/stevedsun/quadriga/core/spec/analysis"
	"github.com/stevedsun/quadriga/core/spec/intake"
)

// fixture is a plannable-shaped process: a global input with an underscore, a
// weak boundary after s1, a hard R2 boundary after s2, a human gate at s4
// whose artifact s5 consumes, and machine steps around all of it. Names stay
// domain-neutral: the core holds no business nouns.
const fixture = `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: fixture-flow}
inputs:
  - {name: source_data, type: file, format: csv, required: true}
steps:
  - id: s1
    title: Read the source
    actor: tool
    action: Read the source records and normalize them
    in: [{name: source_data, type: file, required: true}]
    out: [{name: raw_rows, type: json, schema: schemas/raw.json, required: true}]
    verify: {kind: schema, ref: schemas/raw.json}
    permissions: [fs:read]
    tools: [python]
    context_cost: 10k
    duration: 5m
  - id: s2
    title: Review the records
    actor: llm
    action: Review each record and flag the inconsistent ones
    in: [{name: raw_rows, type: json, required: true}]
    out: [{name: flags, type: json, required: true}]
    verify: {kind: test, ref: checks/flags_test.py}
    permissions: [fs:read]
    context_cost: 30k
    duration: 10m
  - id: s3
    title: Publish the summary
    actor: tool
    action: Aggregate the flags into a summary and publish it
    in: [{name: flags, type: json, required: true}]
    out: [{name: summary, type: md, required: true}]
    verify: {kind: schema, ref: schemas/summary.json}
    permissions: [net:https]
    tools: [curl]
    context_cost: 5k
    duration: 5m
  - id: s4
    title: Approve the summary
    actor: human
    action: Read the summary and approve it
    in: [{name: summary, type: md, required: true}]
    out: [{name: approval, type: md, required: true}]
    verify: {kind: manual}
    human_check: true
    permissions: []
    context_cost: 4k
    duration: 10m
  - id: s5
    title: Render the final report
    actor: tool
    action: Render the approved summary into the final report
    in: [{name: approval, type: md, required: true}]
    out: [{name: report, type: md, required: true}]
    verify: {kind: test, ref: checks/report_test.py}
    permissions: [fs:read, fs:write:workdir]
    tools: [python]
    context_cost: 5k
    duration: 2m
`

// build parses the fixture, analyzes it, and skeletons it.
func build(t *testing.T) *Plan {
	t.Helper()
	doc, issues := intake.Parse("fixture.yaml", []byte(fixture))
	if len(issues) > 0 {
		t.Fatalf("fixture has issues: %v", issues)
	}
	p, err := Skeleton(doc, analysis.Analyze(doc))
	if err != nil {
		t.Fatalf("Skeleton: %v", err)
	}
	return p
}

// nodeIDs lists the planned node ids in order.
func nodeIDs(p *Plan) []string {
	out := make([]string, len(p.Nodes))
	for i, n := range p.Nodes {
		out[i] = n.ID
	}
	return out
}

// eventsOf collects the events of one type.
func eventsOf(p *Plan, typ string) []Event {
	var out []Event
	for _, e := range p.Events {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

// TestSkeletonDeterministic is acceptance criterion 1: the skeleton is
// byte-identical for the same intake, model part excluded (there is no model
// in the skeleton).
func TestSkeletonDeterministic(t *testing.T) {
	p1, p2 := build(t), build(t)

	src1, err := Render(p1)
	if err != nil {
		t.Fatalf("render 1: %v", err)
	}
	src2, err := Render(p2)
	if err != nil {
		t.Fatalf("render 2: %v", err)
	}
	if string(src1) != string(src2) {
		t.Fatalf("two skeletons of the same intake differ:\n%s\n---\n%s", src1, src2)
	}

	j1, _ := json.MarshalIndent(p1, "", "  ")
	j2, _ := json.MarshalIndent(p2, "", "  ")
	if string(j1) != string(j2) {
		t.Fatal("plan.json is not byte-identical across runs")
	}
}

// TestSkeletonShape pins the mapping rules: boundaries cut, the human gate
// stays out of the graph, its consumed artifact becomes a required input,
// renames are recorded, and the policy envelope comes from the intake only.
func TestSkeletonShape(t *testing.T) {
	p := build(t)

	if got, want := nodeIDs(p), []string{"s1", "s2", "s3", "s5"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("node ids = %v, want %v", got, want)
	}

	// The human gate produced no node and one required input.
	if len(p.HumanGates) != 1 || p.HumanGates[0].Step != "s4" {
		t.Fatalf("human gates = %+v", p.HumanGates)
	}
	var approval *Input
	for i := range p.Inputs {
		if p.Inputs[i].ID == "approval" {
			approval = &p.Inputs[i]
		}
	}
	if approval == nil {
		t.Fatal("the human-gate artifact approval is not a workflow input")
	}
	if approval.Optional {
		t.Error("a human-gate input must be required: the run waits for the person")
	}
	if approval.Source != "human-gate:s4" {
		t.Errorf("input source = %q, want human-gate:s4", approval.Source)
	}

	// s5 reads the gate artifact through $inputs.
	s5 := p.Node("s5")
	if len(s5.In) != 1 || s5.In[0].Ref != "$inputs.approval" {
		t.Fatalf("s5 in = %+v", s5.In)
	}
	if len(s5.Needs) != 0 {
		t.Errorf("s5 needs = %v, want none", s5.Needs)
	}

	// The edge s1 -> s2 carries both the reference and the because.
	s2 := p.Node("s2")
	if len(s2.In) != 1 || s2.In[0].Ref != "$nodes.s1.out.raw-rows" {
		t.Fatalf("s2 in = %+v", s2.In)
	}
	if s2.In[0].FromStep != "s1" {
		t.Errorf("edge because = %q, want s1", s2.In[0].FromStep)
	}
	if !reflect.DeepEqual(s2.Needs, []string{"s1"}) {
		t.Errorf("s2 needs = %v, want [s1]", s2.Needs)
	}

	// Underscores adapted, every adaptation recorded.
	var renamedInput, renamedOutput bool
	for _, r := range p.Renames {
		if r.From == "source_data" && r.To == "source-data" {
			renamedInput = true
		}
		if r.From == "raw_rows" && r.To == "raw-rows" {
			renamedOutput = true
		}
	}
	if !renamedInput || !renamedOutput {
		t.Errorf("id adaptations not recorded: %+v", p.Renames)
	}

	// The policy envelope comes from the machine steps only: s4's empty
	// list and nothing invented.
	if got := p.Permissions.Max; !reflect.DeepEqual(got, []string{"fs:read", "fs:write:workdir", "net:https"}) {
		t.Errorf("permissions max = %v", got)
	}
	if len(p.Permissions.Default) != 0 {
		t.Errorf("permissions default = %v, want none (no permission is common to every step)", p.Permissions.Default)
	}

	// Budget floor: twice the declared context (100k) stays below one
	// window (200k), so the window is the floor; the wall is the sum of
	// the machine durations.
	if p.BudgetEstimate.Tokens != analysis.WindowBudget {
		t.Errorf("tokens floor = %d, want one window %d", p.BudgetEstimate.Tokens, analysis.WindowBudget)
	}
	if want := (22 * time.Minute).String(); p.BudgetEstimate.Wall != want {
		t.Errorf("wall floor = %q, want %q", p.BudgetEstimate.Wall, want)
	}
	if p.BudgetEstimate.ToolCalls != 3 {
		t.Errorf("tool_calls floor = %d, want 3 (s1 python, s3 curl, s5 python)", p.BudgetEstimate.ToolCalls)
	}
	if p.Budget.Nodes != len(p.Nodes) {
		t.Errorf("budget nodes = %d, want %d", p.Budget.Nodes, len(p.Nodes))
	}
}

// TestGeneratedSpecPassesStrict is acceptance criterion 3: the generated
// spec passes F-01 validation with warnings promoted, exactly like
// `quad validate --strict`.
func TestGeneratedSpecPassesStrict(t *testing.T) {
	p := build(t)
	diags := Check(p)
	if spec.HasErrors(diags) {
		t.Fatalf("the generated spec fails --strict:\n%v", diags)
	}
	for _, d := range diags {
		t.Errorf("unexpected diagnostic: %s", d.Message)
	}
}

// TestSkeletonRefusesAllHuman is the F-03 verdict reaching the planner: a
// process with nothing machine-executed has no spec to build.
func TestSkeletonRefusesAllHuman(t *testing.T) {
	src := strings.ReplaceAll(fixture, "actor: tool", "actor: human")
	src = strings.ReplaceAll(src, "actor: llm", "actor: human")
	doc, _ := intake.Parse("fixture.yaml", []byte(src))
	_, err := Skeleton(doc, analysis.Analyze(doc))
	if err == nil {
		t.Fatal("an all-human process must not produce a spec")
	}
	if !strings.Contains(err.Error(), "every step is human-executed") {
		t.Errorf("refusal should say why: %v", err)
	}
}

// TestPermissionViolationRejected is acceptance criterion 2: every
// permission-violating suggestion is rejected, with a matching event.
func TestPermissionViolationRejected(t *testing.T) {
	p := build(t)
	ApplySuggestions(p, &Suggestions{Nodes: []NodeSuggestion{{
		Node:        "s2",
		Permissions: []string{"fs:read", "net:smtp"},
	}}})

	rej := eventsOf(p, EventRejected)
	if len(rej) != 1 {
		t.Fatalf("rejected events = %+v, want exactly one", p.Events)
	}
	if rej[0].Target != "s2" || rej[0].Reason != "permission_not_in_intake" {
		t.Errorf("event = %+v", rej[0])
	}
	if !strings.Contains(rej[0].Detail, "net:smtp") {
		t.Errorf("the event should name the foreign permission: %q", rej[0].Detail)
	}
	if len(p.Node("s2").Permissions) != 0 {
		t.Errorf("a rejected permission list must not partially apply: %v", p.Node("s2").Permissions)
	}

	// A permission the intake declared is accepted.
	p = build(t)
	ApplySuggestions(p, &Suggestions{Nodes: []NodeSuggestion{{
		Node:        "s1",
		Permissions: []string{"fs:read"},
	}}})
	if got := p.Node("s1").Permissions; !reflect.DeepEqual(got, []string{"fs:read"}) {
		t.Errorf("restated intake permission was rejected: %v", p.Events)
	}
	if len(eventsOf(p, EventRejected)) != 0 {
		t.Errorf("unexpected rejections: %+v", p.Events)
	}
}

// TestMergeConstraints covers the R2/R6 rows of the hard-constraint table:
// a merge across a strong boundary is rejected as a suggestion, refused as
// an override without force, and audited with it. A weak-boundary merge is
// allowed, and the merged spec still passes --strict.
func TestMergeConstraints(t *testing.T) {
	// R2: s2 (fs:read) and s3 (net:https) — the boundary after s2 carries R2.
	p := build(t)
	ApplySuggestions(p, &Suggestions{Merges: []MergeSuggestion{{Nodes: []string{"s2", "s3"}}}})
	rej := eventsOf(p, EventRejected)
	if len(rej) != 1 || rej[0].Reason != "merge_crosses_R2" {
		t.Fatalf("merge across R2 was not rejected: %+v", p.Events)
	}
	if got := nodeIDs(p); !reflect.DeepEqual(got, []string{"s1", "s2", "s3", "s5"}) {
		t.Errorf("a rejected merge changed the graph: %v", got)
	}

	// The same merge as an override: refused without force, audited with.
	p = build(t)
	if err := ApplyOverrides(p, &Overrides{Graph: []GraphOp{{Op: "merge", Nodes: []string{"s2", "s3"}}}}, false); err == nil {
		t.Fatal("an override merge across R2 without --force must fail")
	}
	if len(p.Audit) != 0 {
		t.Errorf("an unforced merge must not reach the audit log: %+v", p.Audit)
	}
	if got := nodeIDs(p); !reflect.DeepEqual(got, []string{"s1", "s2", "s3", "s5"}) {
		t.Errorf("a refused merge changed the graph: %v", got)
	}

	p = build(t)
	if err := ApplyOverrides(p, &Overrides{Graph: []GraphOp{{Op: "merge", Nodes: []string{"s2", "s3"}}}}, true); err != nil {
		t.Fatalf("forced merge failed: %v", err)
	}
	if len(p.Audit) != 1 || p.Audit[0].Type != EventForced || p.Audit[0].Reason != "merge_crosses_R2" {
		t.Fatalf("audit = %+v", p.Audit)
	}
	if got := nodeIDs(p); !reflect.DeepEqual(got, []string{"s1", "s2", "s5"}) {
		t.Errorf("forced merge did not apply: %v", got)
	}
	if diags := Check(p); spec.HasErrors(diags) {
		t.Errorf("the forced-merge spec fails --strict: %v", diags)
	}

	// R6: merging across the human gate is blocked the same way, even
	// though no boundary edge sits between the two nodes.
	p = build(t)
	_, crossed := crossesHardBoundary(p, p.Node("s3"), p.Node("s5"))
	if !crossed {
		t.Error("merging across the human step s4 must count as crossing R6")
	}

	// Weak boundary (R1 only, after s1): a suggestion merge applies.
	p = build(t)
	ApplySuggestions(p, &Suggestions{Merges: []MergeSuggestion{{Nodes: []string{"s1", "s2"}}}})
	if got := nodeIDs(p); !reflect.DeepEqual(got, []string{"s1", "s3", "s5"}) {
		t.Fatalf("weak-boundary merge did not apply: %v (events %+v)", got, p.Events)
	}
	merged := p.Node("s1")
	if !reflect.DeepEqual(merged.Steps, []string{"s1", "s2"}) {
		t.Errorf("merged steps = %v, want the union in intake order", merged.Steps)
	}
	// The internal handoff is gone; s3 still reads the flags it needs.
	for _, r := range merged.In {
		if refNodeID(r.Ref) == "s1" {
			t.Errorf("the merged node still references itself: %+v", r)
		}
	}
	if !reflect.DeepEqual(p.Node("s3").Needs, []string{"s1"}) {
		t.Errorf("s3 needs = %v, want the rewired [s1]", p.Node("s3").Needs)
	}
	if diags := Check(p); spec.HasErrors(diags) {
		t.Errorf("the merged spec fails --strict: %v", diags)
	}
}

// TestBudgetFloorRaised covers the last table row: a budget draft below the
// skeleton estimate is raised to the floor, with an event.
func TestBudgetFloorRaised(t *testing.T) {
	p := build(t)
	ApplySuggestions(p, &Suggestions{Budget: &BudgetSuggestion{
		Nodes:     1,
		Tokens:    1000,
		Wall:      "1m",
		ToolCalls: 1,
	}})
	raised := eventsOf(p, EventRaised)
	if len(raised) != 4 {
		t.Fatalf("raised events = %d, want one per clamped field: %+v", len(raised), p.Events)
	}
	if p.Budget.Nodes != p.BudgetEstimate.Nodes || p.Budget.Tokens != p.BudgetEstimate.Tokens {
		t.Errorf("budget = %+v, want the floor %+v", p.Budget, p.BudgetEstimate)
	}
	if p.Budget.Wall != p.BudgetEstimate.Wall || p.Budget.ToolCalls != p.BudgetEstimate.ToolCalls {
		t.Errorf("budget = %+v, want the floor %+v", p.Budget, p.BudgetEstimate)
	}

	// A draft above the floor is accepted as written.
	p = build(t)
	ApplySuggestions(p, &Suggestions{Budget: &BudgetSuggestion{Tokens: p.BudgetEstimate.Tokens * 4}})
	if p.Budget.Tokens != p.BudgetEstimate.Tokens*4 {
		t.Errorf("an above-floor budget was clamped: %+v", p.Budget)
	}
}

// TestRequiredArtifactDowngraded covers the third table row: a suggested
// required artifact without a schema becomes optional; one with a schema
// stays; a duplicate name is rejected.
func TestRequiredArtifactDowngraded(t *testing.T) {
	p := build(t)
	ApplySuggestions(p, &Suggestions{Nodes: []NodeSuggestion{{
		Node: "s2",
		Artifacts: []ArtifactSuggestion{
			{Name: "extract", Required: true}, // no schema: downgraded
			{Name: "citations", Format: "json", Schema: "schemas/cite.json", Required: true},
			{Name: "flags"}, // already produced: rejected
		},
	}}})

	if len(eventsOf(p, EventDowngraded)) != 1 {
		t.Fatalf("downgrade events: %+v", p.Events)
	}
	var extract, citations *Output
	for i, o := range p.Node("s2").Outputs {
		switch o.Name {
		case "extract":
			extract = &p.Node("s2").Outputs[i]
		case "citations":
			citations = &p.Node("s2").Outputs[i]
		}
	}
	if extract == nil || extract.Required {
		t.Errorf("a required artifact without a schema must exist and be optional: %+v", extract)
	}
	if citations == nil || !citations.Required {
		t.Errorf("a required artifact with a schema stays required: %+v", citations)
	}
	rej := eventsOf(p, EventRejected)
	if len(rej) != 1 || rej[0].Reason != "artifact_exists" {
		t.Errorf("duplicate artifact events: %+v", p.Events)
	}
	if diags := Check(p); spec.HasErrors(diags) {
		t.Errorf("the spec with suggested artifacts fails --strict: %v", diags)
	}
}

// TestToolsUnresolved covers the fourth table row: tools and skills stay out
// of the spec until the capability registry exists (F-08).
func TestToolsUnresolved(t *testing.T) {
	p := build(t)
	ApplySuggestions(p, &Suggestions{Nodes: []NodeSuggestion{{
		Node:   "s2",
		Tools:  []string{"python"},
		Skills: []string{"team/review"},
	}}})
	if len(eventsOf(p, EventUnresolved)) != 1 {
		t.Fatalf("unresolved events: %+v", p.Events)
	}
	src, _ := Render(p)
	if strings.Contains(string(src), "team/review") {
		t.Error("a skill suggestion leaked into the spec")
	}
}

// TestRationaleCoverage is acceptance criterion 4: the rationale covers at
// least 90% of agents and edges. The skeleton covers all of them.
func TestRationaleCoverage(t *testing.T) {
	p := build(t)
	c := RationaleCoverage(p)
	if c.AgentTotal == 0 || c.Agents != c.AgentTotal {
		t.Errorf("agent coverage = %d/%d", c.Agents, c.AgentTotal)
	}
	if c.EdgeTotal == 0 || c.Edges != c.EdgeTotal {
		t.Errorf("edge coverage = %d/%d", c.Edges, c.EdgeTotal)
	}
	if !c.Complete() {
		t.Errorf("coverage incomplete: %+v", c)
	}

	md := Rationale(p)
	for _, want := range []string{"## Agents by source step", "## Edges", "## Human gates (R6)", "## Budget estimate", "because"} {
		if !strings.Contains(md, want) {
			t.Errorf("rationale.md misses %q", want)
		}
	}
}

// TestOverrideConflictWarning is acceptance criterion 5: after a user
// override, every conflict produces a warning, and the override wins.
func TestOverrideConflictWarning(t *testing.T) {
	p := build(t)
	ApplySuggestions(p, &Suggestions{Nodes: []NodeSuggestion{{
		Node:    "s2",
		Backend: "codex",
		Model:   "g7",
	}}})
	err := ApplyOverrides(p, &Overrides{Agents: map[string]AgentOverride{
		"s2": {Backend: "claude", Model: "sonnet"},
	}}, false)
	if err != nil {
		t.Fatalf("override: %v", err)
	}

	var conflicts []Warning
	for _, w := range p.Warnings {
		if w.Code == "override_conflict" {
			conflicts = append(conflicts, w)
		}
	}
	if len(conflicts) != 2 {
		t.Fatalf("override conflicts = %d, want one per field: %+v", len(conflicts), p.Warnings)
	}
	if !strings.Contains(conflicts[0].Message, "codex") || !strings.Contains(conflicts[0].Message, "claude") {
		t.Errorf("the warning should name both sides: %q", conflicts[0].Message)
	}
	if got := p.Node("s2").Backend; got != "claude" {
		t.Errorf("backend = %q, the override must win", got)
	}
	if got := p.Node("s2").Model; got != "sonnet" {
		t.Errorf("model = %q, the override must win", got)
	}

	src, _ := Render(p)
	if !strings.Contains(string(src), "adapter: claude") {
		t.Errorf("the override did not reach the spec:\n%s", src)
	}
	if diags := Check(p); spec.HasErrors(diags) {
		t.Errorf("the overridden spec fails --strict: %v", diags)
	}
}

// TestOverrideUnknownNode: an override naming a node that does not exist is
// an error, not a silent no-op.
func TestOverrideUnknownNode(t *testing.T) {
	p := build(t)
	err := ApplyOverrides(p, &Overrides{Agents: map[string]AgentOverride{
		"no-such-node": {Backend: "claude"},
	}}, false)
	if err == nil || !strings.Contains(err.Error(), "no node") {
		t.Fatalf("err = %v, want an unknown-node refusal", err)
	}

	err = ApplyOverrides(p, &Overrides{Graph: []GraphOp{{Op: "drop", Node: "no-such-node"}}}, false)
	if err == nil || !strings.Contains(err.Error(), "no node") {
		t.Fatalf("err = %v, want an unknown-node refusal", err)
	}
}

// TestOverrideDropBreaksConsumers: dropping a node whose artifacts other
// nodes read is refused and names the consumers; dropping a leaf applies and
// the graph still passes --strict.
func TestOverrideDropBreaksConsumers(t *testing.T) {
	p := build(t)
	err := ApplyOverrides(p, &Overrides{Graph: []GraphOp{{Op: "drop", Node: "s2"}}}, false)
	if err == nil || !strings.Contains(err.Error(), "s3") {
		t.Fatalf("err = %v, want a refusal naming the consumer s3", err)
	}
	if got := nodeIDs(p); len(got) != 4 {
		t.Errorf("a refused drop changed the graph: %v", got)
	}

	p = build(t)
	if err := ApplyOverrides(p, &Overrides{Graph: []GraphOp{{Op: "drop", Node: "s5"}}}, false); err != nil {
		t.Fatalf("dropping the leaf s5: %v", err)
	}
	if got := nodeIDs(p); !reflect.DeepEqual(got, []string{"s1", "s2", "s3"}) {
		t.Errorf("drop did not apply: %v", got)
	}
	if diags := Check(p); spec.HasErrors(diags) {
		t.Errorf("the dropped spec fails --strict: %v", diags)
	}

	// Dropping the last node is refused: the graph cannot become empty.
	p = build(t)
	for _, id := range []string{"s5", "s3", "s2", "s1"} {
		if err := ApplyOverrides(p, &Overrides{Graph: []GraphOp{{Op: "drop", Node: id}}}, false); err != nil {
			if id == "s1" {
				if !strings.Contains(err.Error(), "empty graph") {
					t.Errorf("err = %v, want an empty-graph refusal", err)
				}
				return
			}
			t.Fatalf("drop %s: %v", id, err)
		}
	}
	t.Fatal("dropping every node was accepted")
}

// TestOptionalOnlyOutputsPromoted: a segment whose every artifact is optional
// still needs a completion condition; the promotion is a note, not a
// silence.
func TestOptionalOnlyOutputsPromoted(t *testing.T) {
	src := strings.ReplaceAll(fixture, "{name: raw_rows, type: json, schema: schemas/raw.json, required: true}",
		"{name: raw_rows, type: json, schema: schemas/raw.json, required: false}")
	doc, issues := intake.Parse("fixture.yaml", []byte(src))
	if len(issues) > 0 {
		t.Fatalf("fixture has issues: %v", issues)
	}
	p, err := Skeleton(doc, analysis.Analyze(doc))
	if err != nil {
		t.Fatalf("Skeleton: %v", err)
	}
	s1 := p.Node("s1")
	if !s1.Outputs[0].Required {
		t.Error("the first artifact should be promoted to required")
	}
	if len(s1.Notes) != 1 || !strings.Contains(s1.Notes[0], "promoted") {
		t.Errorf("the promotion should be a note: %+v", s1.Notes)
	}
	if diags := Check(p); spec.HasErrors(diags) {
		t.Errorf("the promoted spec fails --strict: %v", diags)
	}
}

// gateFixture: one human gate whose artifact two nodes consume — the BUG-22
// shape. One artifact, one workflow input, however many consumers.
const gateFixture = `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: gate-flow}
steps:
  - id: s1
    title: Produce the rows
    actor: tool
    action: Produce the rows
    in: []
    out: [{name: rows, type: json, required: true}]
    verify: {kind: schema, ref: schemas/rows.json}
    permissions: [fs:read]
    context_cost: 5k
    duration: 5m
  - id: s2
    title: Approve the rows
    actor: human
    action: Read the rows and approve them
    in: [{name: rows, type: json, required: true}]
    out: [{name: approval, type: md, required: true}]
    verify: {kind: manual}
    human_check: true
    permissions: []
    context_cost: 2k
    duration: 5m
  - id: s3
    title: Render the first report
    actor: tool
    action: Render the approved rows into the first report
    in: [{name: approval, type: md, required: true}]
    out: [{name: report-a, type: md, required: true}]
    verify: {kind: schema, ref: schemas/rep.json}
    permissions: [fs:read]
    context_cost: 5k
    duration: 5m
  - id: s4
    title: Render the second report
    actor: tool
    action: Render the approved rows into the second report
    in: [{name: approval, type: md, required: true}]
    out: [{name: report-b, type: md, required: true}]
    verify: {kind: schema, ref: schemas/rep.json}
    permissions: [fs:read]
    context_cost: 5k
    duration: 5m
`

// TestGateArtifactBecomesOneInput is BUG-22: two consumers of one
// human-gate artifact still produce exactly one workflow input, and both
// read it.
func TestGateArtifactBecomesOneInput(t *testing.T) {
	doc, issues := intake.Parse("gate.yaml", []byte(gateFixture))
	if len(issues) > 0 {
		t.Fatalf("fixture has issues: %v", issues)
	}
	p, err := Skeleton(doc, analysis.Analyze(doc))
	if err != nil {
		t.Fatalf("Skeleton: %v", err)
	}
	if len(p.Inputs) != 1 {
		t.Fatalf("workflow inputs = %d, want 1 (the gate artifact, once): %+v", len(p.Inputs), p.Inputs)
	}
	for _, id := range []string{"s3", "s4"} {
		n := p.Node(id)
		if n == nil {
			t.Fatalf("node %q missing", id)
		}
		if len(n.In) != 1 || n.In[0].Ref != "$inputs.approval" {
			t.Errorf("%s in = %+v, want one reference to $inputs.approval", id, n.In)
		}
	}
	if diags := Check(p); spec.HasErrors(diags) {
		t.Errorf("the spec fails --strict: %v", diags)
	}
}

// TestSuggestedArtifactRejectedAcrossNodes is BUG-20: a suggested artifact
// name that another node already produces is rejected as a suggestion, with
// an event naming the owner. The plan survives; model output never aborts
// it.
func TestSuggestedArtifactRejectedAcrossNodes(t *testing.T) {
	p := build(t)
	ApplySuggestions(p, &Suggestions{Nodes: []NodeSuggestion{{
		Node: "s2",
		Artifacts: []ArtifactSuggestion{
			{Name: "raw_rows", Format: "json", Schema: "schemas/raw.json", Required: true},
		},
	}}})

	rej := eventsOf(p, EventRejected)
	if len(rej) != 1 || rej[0].Reason != "artifact_exists" {
		t.Fatalf("rejected events = %+v, want one artifact_exists", p.Events)
	}
	if !strings.Contains(rej[0].Detail, "s1") {
		t.Errorf("the event should name the producing node s1: %q", rej[0].Detail)
	}
	for _, o := range p.Node("s2").Outputs {
		if o.Name == "raw-rows" {
			t.Error("the rejected artifact was added anyway")
		}
	}
	if diags := Check(p); spec.HasErrors(diags) {
		t.Errorf("the plan must still pass --strict after the rejection: %v", diags)
	}
}

// TestMergeCycleRejected is BUG-21: merging two non-adjacent nodes of a
// chain would make the merged node depend on the middle node while the
// middle node depends on it. The suggestion is rejected with an event, the
// override is refused naming the cause, and independent nodes still merge.
func TestMergeCycleRejected(t *testing.T) {
	// The fixture is the chain s1 -> s2 -> s3 (plus the s5 tail).
	p := build(t)
	ApplySuggestions(p, &Suggestions{Merges: []MergeSuggestion{{Nodes: []string{"s1", "s3"}}}})
	rej := eventsOf(p, EventRejected)
	if len(rej) != 1 || rej[0].Reason != "merge_creates_cycle" {
		t.Fatalf("rejected events = %+v, want one merge_creates_cycle", p.Events)
	}
	if !strings.Contains(rej[0].Detail, "s2") {
		t.Errorf("the event should name the middle node s2: %q", rej[0].Detail)
	}
	if got := nodeIDs(p); !reflect.DeepEqual(got, []string{"s1", "s2", "s3", "s5"}) {
		t.Errorf("a rejected cycle merge changed the graph: %v", got)
	}
	if diags := Check(p); spec.HasErrors(diags) {
		t.Errorf("the plan must still pass --strict after the rejection: %v", diags)
	}

	// The same merge as an override: refused, with the cause named.
	p = build(t)
	err := ApplyOverrides(p, &Overrides{Graph: []GraphOp{{Op: "merge", Nodes: []string{"s1", "s3"}}}}, false)
	if err == nil || !strings.Contains(err.Error(), "cycle") || !strings.Contains(err.Error(), "s2") {
		t.Fatalf("err = %v, want a refusal naming the cycle through s2", err)
	}
	if got := nodeIDs(p); !reflect.DeepEqual(got, []string{"s1", "s2", "s3", "s5"}) {
		t.Errorf("a refused cycle merge changed the graph: %v", got)
	}

	// Two independent nodes (both read the gate artifact, nothing between
	// them) still merge.
	doc, issues := intake.Parse("gate.yaml", []byte(gateFixture))
	if len(issues) > 0 {
		t.Fatalf("gate fixture has issues: %v", issues)
	}
	p2, err := Skeleton(doc, analysis.Analyze(doc))
	if err != nil {
		t.Fatalf("Skeleton: %v", err)
	}
	ApplySuggestions(p2, &Suggestions{Merges: []MergeSuggestion{{Nodes: []string{"s3", "s4"}}}})
	if got, want := nodeIDs(p2), []string{"s1", "s3"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("independent merge did not apply: %v (events %+v)", got, p2.Events)
	}
	if diags := Check(p2); spec.HasErrors(diags) {
		t.Errorf("the merged plan fails --strict: %v", diags)
	}
}

// TestPlanJSONDeterministic is BUG-23: the whole plan output, warnings
// included, is byte-identical across identical runs. Map iteration order
// must never reach the output.
func TestPlanJSONDeterministic(t *testing.T) {
	sugg := &Suggestions{Nodes: []NodeSuggestion{
		{Node: "s1", Backend: "sug-a"},
		{Node: "s2", Backend: "sug-b"},
	}}
	ovr := &Overrides{Agents: map[string]AgentOverride{
		"s1": {Backend: "over-a"},
		"s2": {Backend: "over-b"},
	}}
	var wantJSON, wantWarn string
	for i := 0; i < 20; i++ {
		p := build(t)
		ApplySuggestions(p, sugg)
		if err := ApplyOverrides(p, ovr, false); err != nil {
			t.Fatalf("override: %v", err)
		}
		j, err := json.MarshalIndent(p, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		var warns []string
		for _, w := range p.Warnings {
			warns = append(warns, w.Message)
		}
		got := strings.Join(warns, "\x00")
		if i == 0 {
			wantJSON, wantWarn = string(j), got
			continue
		}
		if string(j) != wantJSON {
			t.Fatalf("run %d produced a different plan.json", i)
		}
		if got != wantWarn {
			t.Fatalf("run %d produced a different warning order:\n%s\n---\n%s", i, wantWarn, got)
		}
	}
	if !strings.Contains(wantWarn, "s1") || !strings.Contains(wantWarn, "s2") {
		t.Fatalf("expected one conflict warning per node:\n%s", wantWarn)
	}
}

// TestIneffectivePermissionWarns covers the review question on the
// permission vocabulary: the skeleton declares the envelope exactly as the
// intake states it, but a net:* permission cannot take effect while the
// spec's network policy denies all egress. The plan says so instead of
// pretending the grant works.
func TestIneffectivePermissionWarns(t *testing.T) {
	p := build(t) // s3 declares net:https
	var found bool
	for _, w := range p.Warnings {
		if w.Code != "ineffective_permission" {
			continue
		}
		found = true
		if !strings.Contains(w.Message, "s3") || !strings.Contains(w.Message, "net:https") {
			t.Errorf("the warning should name the step and the permission: %q", w.Message)
		}
	}
	if !found {
		t.Fatalf("no ineffective_permission warning for net:https: %+v", p.Warnings)
	}
	if !contains(p.Permissions.Max, "net:https") {
		t.Errorf("the envelope must still mirror the intake: %v", p.Permissions.Max)
	}
}
