// Contract tests for the intake module. Per ARCHITECTURE.md: "Each module has
// a contract test. The test is the specification." These tests pin the
// behavior that F-02's acceptance criteria depend on.
package intake

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// checkFixture loads and validates a testdata fixture.
func checkFixture(t *testing.T, name string) (*Document, *Report) {
	t.Helper()
	doc, issues := Load(filepath.Join("testdata", name))
	rep := Validate(doc, issues)
	return doc, rep
}

// inTempDir writes files into a fresh directory and returns the intake path.
// A tiny schema file is always present so verify: {kind: schema} resolves.
func inTempDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["schemas/x.json"] = `{"type": "array"}`
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "intake.yaml")
}

// checkString loads and validates inline intake content.
func checkString(t *testing.T, content string) *Report {
	t.Helper()
	path := inTempDir(t, map[string]string{"intake.yaml": content})
	doc, issues := Load(path)
	return Validate(doc, issues)
}

func findIssues(issues []Issue, substr string) []Issue {
	var out []Issue
	for _, i := range issues {
		if strings.Contains(i.Path, substr) || strings.Contains(i.Message, substr) {
			out = append(out, i)
		}
	}
	return out
}

// step builds one step with every analyzable-level field present. in is the
// artifact name this step consumes; out is the artifact name it produces.
// Empty in takes the global "seed" input; empty out produces "<id>-out".
func step(id, actor, verify, in, out string) string {
	s := fmt.Sprintf("  - id: %s\n    title: T\n    actor: %s\n    action: Do\n", id, actor)
	if in == "" {
		s += "    in: [{name: seed, type: json}]\n"
	} else {
		s += fmt.Sprintf("    in: [{name: %s, type: json}]\n", in)
	}
	if out == "" {
		s += fmt.Sprintf("    out: [{name: %s-out, type: json}]\n", id)
	} else {
		s += fmt.Sprintf("    out: [{name: %s, type: json}]\n", out)
	}
	switch verify {
	case VerifyNone, VerifyManual:
		s += fmt.Sprintf("    verify: {kind: %s}\n", verify)
	case VerifySchema, VerifyTest:
		s += fmt.Sprintf("    verify: {kind: %s, ref: schemas/x.json}\n", verify)
	}
	s += "    permissions: []\n"
	return s
}

// header is the shared document prologue for inline tests.
const header = `
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
inputs: [{name: seed, type: json}]
`

// ---------------------------------------------------------------------------
// Refinement levels (F-02 4.4).
// ---------------------------------------------------------------------------

func TestLevels(t *testing.T) {
	cases := []struct {
		fixture string
		want    Level
		next    Level
	}{
		{"draft.yaml", LevelDraft, LevelAnalyzable},
		{"analyzable.yaml", LevelAnalyzable, LevelPlannable},
		{"plannable.yaml", LevelPlannable, ""},
	}
	for _, tc := range cases {
		_, rep := checkFixture(t, tc.fixture)
		if !rep.Valid {
			t.Fatalf("%s: expected valid, got errors: %v", tc.fixture, rep.Errors)
		}
		if rep.Level != tc.want {
			t.Errorf("%s: level = %q, want %q", tc.fixture, rep.Level, tc.want)
		}
		if rep.NextLevel != tc.next {
			t.Errorf("%s: next level = %q, want %q", tc.fixture, rep.NextLevel, tc.next)
		}
	}
}

func TestBlockersReportedAtFieldLevel(t *testing.T) {
	// F-02 4.4: blockers name the exact field and the decision it feeds.
	_, rep := checkFixture(t, "analyzable.yaml")
	want := map[string]bool{
		"steps[1].context_cost": false,
		"steps[1].duration":     false,
		"steps[2].context_cost": false,
		"steps[2].duration":     false,
	}
	if len(rep.Blockers) != len(want) {
		t.Fatalf("got %d blockers, want %d: %v", len(rep.Blockers), len(want), rep.Blockers)
	}
	for _, b := range rep.Blockers {
		if _, ok := want[b.Path]; !ok {
			t.Errorf("unexpected blocker %q", b.Path)
			continue
		}
		want[b.Path] = true
		if b.Suggestion == "" {
			t.Errorf("blocker %q has no suggestion", b.Path)
		}
	}
	for path, seen := range want {
		if !seen {
			t.Errorf("missing blocker %q", path)
		}
	}
	// The documented wording for the two plannable fields.
	for _, b := range rep.Blockers {
		switch {
		case strings.HasSuffix(b.Path, "context_cost"):
			if !strings.Contains(b.Message, "window split estimate") {
				t.Errorf("%s: message %q lacks the window split rationale", b.Path, b.Message)
			}
		case strings.HasSuffix(b.Path, "duration"):
			if !strings.Contains(b.Message, "critical path") {
				t.Errorf("%s: message %q lacks the critical path rationale", b.Path, b.Message)
			}
		}
	}
}

func TestDraftBlockersListAnalysisFields(t *testing.T) {
	_, rep := checkFixture(t, "draft.yaml")
	if rep.Level != LevelDraft {
		t.Fatalf("level = %q, want draft", rep.Level)
	}
	wantFields := []string{"steps[0].in", "steps[0].out", "steps[0].verify", "steps[0].permissions",
		"steps[1].in", "steps[1].out", "steps[1].verify", "steps[1].permissions"}
	if len(rep.Blockers) != len(wantFields) {
		t.Fatalf("got %d blockers, want %d", len(rep.Blockers), len(wantFields))
	}
	for i, path := range wantFields {
		if rep.Blockers[i].Path != path {
			t.Errorf("blocker[%d] = %q, want %q", i, rep.Blockers[i].Path, path)
		}
	}
}

// ---------------------------------------------------------------------------
// L1 structure (F-02 4.5): reject, point to steps[i].field.
// ---------------------------------------------------------------------------

func TestL1Rejects(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantErr string // expected issue path (or message substring)
	}{
		{"missing id", header + "steps:\n  - {title: T, actor: human, action: Do}\n", "steps[0].id"},
		{"duplicate id", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do}\n" +
			"  - {id: s1, title: T, actor: human, action: Do again}\n", "duplicate id"},
		{"bad actor enum", header + "steps:\n  - {id: s1, title: T, actor: machime, action: Do}\n", "steps[0].actor"},
		{"missing action", header + "steps:\n  - {id: s1, title: T, actor: human, action: \"\"}\n", "steps[0].action"},
		{"bad apiVersion", "apiVersion: quadriga/v2\nkind: Intake\nmetadata: {name: t}\n" +
			"steps:\n  - {id: s1, title: T, actor: human, action: Do}\n", "apiVersion"},
		{"wrong kind", "apiVersion: quadriga/v1\nkind: Workflow\nmetadata: {name: t}\n" +
			"steps:\n  - {id: s1, title: T, actor: human, action: Do}\n", "kind"},
		{"missing metadata name", "apiVersion: quadriga/v1\nkind: Intake\n" +
			"steps:\n  - {id: s1, title: T, actor: human, action: Do}\n", "metadata.name"},
		{"no steps", "apiVersion: quadriga/v1\nkind: Intake\nmetadata: {name: t}\n", "steps"},
		{"unknown step field", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do, sla: 3m}\n", "steps[0].sla"},
		{"unknown top field", "apiVersion: quadriga/v1\nkind: Intake\nmetadata: {name: t}\n" +
			"budget: {tokens: 100}\nsteps:\n  - {id: s1, title: T, actor: human, action: Do}\n", "budget"},
		{"unknown verify field", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do, verify: {kind: manual, twice: true}}\n",
			"steps[0].verify.twice"},
		{"bad context_cost", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do, context_cost: soon}\n", "steps[0].context_cost"},
		{"bad duration", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do, duration: 5 minuten}\n", "steps[0].duration"},
		// BUG-19: a zero or negative duration is a meaningless estimate and
		// also zeroes the critical path.
		{"zero duration", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do, duration: 0s}\n", "steps[0].duration"},
		{"negative duration", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do, duration: -5m}\n", "steps[0].duration"},
		{"bad permission", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do, permissions: [\"read everything\"]}\n",
			"steps[0].permissions[0]"},
		{"verify schema without ref", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do, verify: {kind: schema}}\n", "steps[0].verify.ref"},
		{"bad verify kind", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do, verify: {kind: vibes}}\n", "steps[0].verify.kind"},
		{"duplicate out name", header + "steps:\n" +
			"  - {id: s1, title: T, actor: human, action: Do,\n" +
			"     out: [{name: rows, type: json}, {name: rows, type: json}]}\n", "steps[0].out[1].name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := checkString(t, tc.content)
			if rep.Valid {
				t.Fatalf("expected invalid, got level %q", rep.Level)
			}
			if len(findIssues(rep.Errors, tc.wantErr)) == 0 {
				t.Errorf("no error matches %q; errors: %v", tc.wantErr, rep.Errors)
			}
		})
	}
}

// F-02 acceptance criterion: "All L1 and L2 errors point to steps[i].field."
func TestErrorsPointToFieldPaths(t *testing.T) {
	content := header + "steps:\n" +
		"  - {id: s1, title: T, actor: robot, action: Do, permissions: [\"net: everything\"]}\n" +
		"  - {id: s1, title: T, actor: human, action: Do, context_cost: never}\n"
	rep := checkString(t, content)
	if rep.Valid {
		t.Fatal("expected invalid")
	}
	for _, e := range rep.Errors {
		if !strings.HasPrefix(e.Path, "steps[") && e.Path != "apiVersion" && e.Path != "kind" &&
			e.Path != "metadata.name" && e.Path != "steps" && e.Path != "<file>" &&
			!strings.HasPrefix(e.Path, "inputs[") {
			t.Errorf("error path %q is not a steps[i].field location", e.Path)
		}
	}
	// Steps errors carry a line number when the YAML locates them.
	for _, e := range rep.Errors {
		if strings.HasPrefix(e.Path, "steps[") && e.Line == 0 {
			t.Errorf("steps error %q has no line number", e.Path)
		}
	}
}

// ---------------------------------------------------------------------------
// L2 references (F-02 4.5): in traces to an upstream out or a global input;
// schema files exist and parse.
// ---------------------------------------------------------------------------

func TestL2Rejects(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{"unresolved in", header + "steps:\n" + step("s1", "tool", VerifySchema, "nowhere", "rows"),
			"no source"},
		{"ambiguous two producers", header + "steps:\n" +
			step("s1", "tool", VerifySchema, "", "rows") +
			step("s2", "tool", VerifySchema, "seed", "rows") +
			step("s3", "llm", VerifySchema, "rows", ""), "ambiguous"},
		{"global input shadowed by out", header + "steps:\n" +
			step("s1", "tool", VerifySchema, "", "seed") +
			step("s2", "tool", VerifySchema, "seed", ""), "ambiguous"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := checkString(t, tc.content)
			if rep.Valid {
				t.Fatalf("expected invalid, got level %q", rep.Level)
			}
			if tc.wantErr != "" && len(findIssues(rep.Errors, tc.wantErr)) == 0 {
				t.Errorf("no error matches %q; errors: %v", tc.wantErr, rep.Errors)
			}
		})
	}
}

func TestL2DuplicateGlobalInputs(t *testing.T) {
	content := "apiVersion: quadriga/v1\nkind: Intake\nmetadata: {name: t}\n" +
		"inputs: [{name: seed, type: json}, {name: seed, type: json}]\nsteps:\n" +
		"  - {id: s1, title: T, actor: tool, action: Do, in: [{name: seed, type: json}], out: [{name: rows, type: json}]}\n"
	rep := checkString(t, content)
	if rep.Valid {
		t.Fatal("expected invalid")
	}
	if len(findIssues(rep.Errors, "duplicate input")) == 0 {
		t.Errorf("expected duplicate input error, got %v", rep.Errors)
	}
}

func TestL2SchemaFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("schemas/rows.json", `{"type": "array"}`)
	write("schemas/broken.json", `{"type": `)

	base := header + "steps:\n" +
		"  - id: s1\n    title: T\n    actor: tool\n    action: Do\n" +
		"    in: [{name: seed, type: json}]\n" +
		"    out: [{name: rows, type: json, schema: schemas/%s}]\n" +
		"    verify: {kind: schema, ref: schemas/%s}\n    permissions: []\n"
	cases := []struct {
		name    string
		schema  string
		wantErr string
	}{
		{"existing and parsing", "rows.json", ""},
		{"missing file", "absent.json", "not found"},
		{"invalid json", "broken.json", "not valid JSON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, "intake.yaml")
			if err := os.WriteFile(path, []byte(fmt.Sprintf(base, tc.schema, tc.schema)), 0o644); err != nil {
				t.Fatal(err)
			}
			doc, issues := Load(path)
			rep := Validate(doc, issues)
			if tc.wantErr == "" {
				if !rep.Valid {
					t.Fatalf("expected valid, errors: %v", rep.Errors)
				}
				return
			}
			if rep.Valid {
				t.Fatalf("expected invalid for %s", tc.schema)
			}
			if len(findIssues(rep.Errors, tc.wantErr)) == 0 {
				t.Errorf("no error matches %q; errors: %v", tc.wantErr, rep.Errors)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// L3 analyzability (F-02 4.5): no cycles, every out has a type, verify.kind
// matches actor. Failure downgrades to draft and explains.
// ---------------------------------------------------------------------------

func TestL3CycleDowngradesToDraft(t *testing.T) {
	// s1 consumes z (from s3), s2 consumes x (from s1), s3 consumes y
	// (from s2): the loop s1 -> s2 -> s3 -> s1 closes.
	content := header + "steps:\n" +
		step("s1", "tool", VerifySchema, "z", "x") +
		step("s2", "tool", VerifySchema, "x", "y") +
		step("s3", "tool", VerifySchema, "y", "z")
	rep := checkString(t, content)
	if !rep.Valid {
		t.Fatalf("L3 must not reject: %v", rep.Errors)
	}
	if rep.Level != LevelDraft {
		t.Fatalf("level = %q, want draft (downgraded)", rep.Level)
	}
	cyc := findIssues(rep.Blockers, "cycle detected")
	if len(cyc) != 1 {
		t.Fatalf("expected one cycle blocker, got %v", rep.Blockers)
	}
	if !strings.Contains(cyc[0].Message, "s1") || !strings.Contains(cyc[0].Suggestion, "rename") {
		t.Errorf("cycle issue does not explain the loop: %+v", cyc[0])
	}
}

func TestL3MissingOutTypeDowngrades(t *testing.T) {
	content := header + "steps:\n" +
		"  - id: s1\n    title: T\n    actor: tool\n    action: Do\n" +
		"    in: [{name: seed, type: json}]\n" +
		"    out: [{name: rows}]\n" +
		"    verify: {kind: schema, ref: schemas/x.json}\n    permissions: []\n"
	rep := checkString(t, content)
	if !rep.Valid {
		t.Fatalf("expected valid: %v", rep.Errors)
	}
	if rep.Level != LevelDraft {
		t.Fatalf("level = %q, want draft (downgraded)", rep.Level)
	}
	if len(findIssues(rep.Blockers, "every out needs a type")) != 1 {
		t.Fatalf("expected missing-type blocker, got %v", rep.Blockers)
	}
}

func TestL3VerifyActorMismatch(t *testing.T) {
	// A machine-executed step verified by manual judgment alone: the actor
	// contradicts the verification. Downgrade with an explanation.
	content := header + "steps:\n" + step("s1", "llm", VerifyManual, "", "rows")
	rep := checkString(t, content)
	if !rep.Valid {
		t.Fatalf("expected valid: %v", rep.Errors)
	}
	if rep.Level != LevelDraft {
		t.Fatalf("level = %q, want draft (downgraded)", rep.Level)
	}
	if len(findIssues(rep.Blockers, "cannot be verified by manual judgment")) != 1 {
		t.Fatalf("expected verify/actor mismatch blocker, got %v", rep.Blockers)
	}

	// The same step as a human step is fine at the analyzable level.
	contentHuman := strings.Replace(content, "actor: llm", "actor: human", 1)
	rep = checkString(t, contentHuman)
	if !rep.Valid || rep.Level != LevelAnalyzable {
		t.Fatalf("human step with manual verify should be analyzable, got %q (%v)", rep.Level, rep.Errors)
	}
}

// F-02 4.5 example: actor llm with verify.kind none produces a warning, the
// validator does not reject.
func TestLLMWithNoVerifyWarnsInsteadOfRejecting(t *testing.T) {
	content := header + "steps:\n" +
		step("s1", "llm", VerifyNone, "", "rows") +
		step("s2", "tool", VerifySchema, "rows", "")
	rep := checkString(t, content)
	if !rep.Valid {
		t.Fatalf("expected valid: %v", rep.Errors)
	}
	if rep.Level != LevelAnalyzable {
		t.Fatalf("level = %q, want analyzable (warning only)", rep.Level)
	}
	if len(findIssues(rep.Warnings, "no way to prove completion")) != 1 {
		t.Fatalf("expected completion warning, got %v", rep.Warnings)
	}
}

// ---------------------------------------------------------------------------
// Failure-mode warnings (F-02 5).
// ---------------------------------------------------------------------------

func TestHumanFallbackRateWarning(t *testing.T) {
	// 3 of 4 steps verify manually: the fake-intake smell.
	content := header + "steps:\n" +
		step("s1", "human", VerifyManual, "", "a") +
		step("s2", "human", VerifyManual, "a", "b") +
		step("s3", "human", VerifyManual, "b", "c") +
		step("s4", "tool", VerifySchema, "c", "")
	rep := checkString(t, content)
	warns := findIssues(rep.Warnings, "human fallback rate")
	if len(warns) != 1 {
		t.Fatalf("expected fallback warning, got %v", rep.Warnings)
	}
	if !strings.Contains(warns[0].Message, "75%") {
		t.Errorf("warning should report the rate: %q", warns[0].Message)
	}
}

func TestTooManyStepsWarning(t *testing.T) {
	var b strings.Builder
	b.WriteString("apiVersion: quadriga/v1\nkind: Intake\nmetadata: {name: t}\nsteps:\n")
	for i := 0; i < 16; i++ {
		fmt.Fprintf(&b, "  - {id: s%d, title: T, actor: human, action: Do}\n", i+1)
	}
	rep := checkString(t, b.String())
	if len(findIssues(rep.Warnings, "boundary noise")) != 1 {
		t.Fatalf("expected step-count warning, got %v", rep.Warnings)
	}
}

// ---------------------------------------------------------------------------
// Determinism and traceability (F-02 4.8).
// ---------------------------------------------------------------------------

// F-02 acceptance: "Deterministic analysis is reproducible: the same
// intake_digest gives the same score."
func TestValidationIsDeterministic(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "plannable.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	data2, err := os.ReadFile(filepath.Join("testdata", "plannable.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if Digest(data) != Digest(data2) {
		t.Fatal("digest is not deterministic")
	}
	doc1, iss1 := Parse("testdata/plannable.yaml", data)
	doc2, iss2 := Parse("testdata/plannable.yaml", data)
	if doc1.Digest != doc2.Digest {
		t.Fatal("same content must give the same digest")
	}
	r1 := Validate(doc1, iss1)
	r2 := Validate(doc2, iss2)
	if !reflect.DeepEqual(r1, r2) {
		t.Fatalf("validation is not reproducible:\n%+v\n%+v", r1, r2)
	}
	// The JSON output is stable for CI.
	b1, _ := json.Marshal(r1)
	b2, _ := json.Marshal(r2)
	if string(b1) != string(b2) {
		t.Fatal("json output is not stable")
	}
}

func TestDigestTracksContent(t *testing.T) {
	a := Digest([]byte("a: 1"))
	b := Digest([]byte("a: 2"))
	if a == b {
		t.Fatal("different content must give different digests")
	}
	if !strings.HasPrefix(a, "sha256:") {
		t.Errorf("digest should carry its algorithm: %q", a)
	}
}

func TestReportCarriesDigestForTraceability(t *testing.T) {
	_, rep := checkFixture(t, "plannable.yaml")
	if rep.Digest == "" {
		t.Fatal("report must carry the intake digest (intake_digest in analysis.json)")
	}
}

// ---------------------------------------------------------------------------
// Actor destinations (F-02 acceptance: no missing branch).
// ---------------------------------------------------------------------------

func TestAllActorsHaveDestinations(t *testing.T) {
	for _, actor := range Actors {
		if _, ok := ActorDestination(actor); !ok {
			t.Errorf("actor %q has no destination", actor)
		}
	}
	if _, ok := ActorDestination("robot"); ok {
		t.Error("unknown actor must not have a destination")
	}
}

// ---------------------------------------------------------------------------
// Parse failures.
// ---------------------------------------------------------------------------

func TestParseFailures(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantMsg string
	}{
		{"syntax error", "steps: [unclosed", "YAML syntax"},
		{"empty file", "", "empty file"},
		{"not a mapping", "- just\n- a\n- list\n", "mapping"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc, issues := Parse("test.yaml", []byte(tc.content))
			rep := Validate(doc, issues)
			if rep.Valid || rep.Level != LevelInvalid {
				t.Fatalf("expected invalid, got %q", rep.Level)
			}
			if len(findIssues(rep.Errors, tc.wantMsg)) == 0 {
				t.Errorf("no error matches %q; errors: %v", tc.wantMsg, rep.Errors)
			}
		})
	}
}

func TestUnreadableFile(t *testing.T) {
	doc, issues := Load(filepath.Join("testdata", "does-not-exist.yaml"))
	rep := Validate(doc, issues)
	if rep.Valid || rep.Level != LevelInvalid {
		t.Fatalf("expected invalid, got %q", rep.Level)
	}
}

// ---------------------------------------------------------------------------
// Edges and tree resolution.
// ---------------------------------------------------------------------------

func TestEdges(t *testing.T) {
	doc, rep := checkFixture(t, "plannable.yaml")
	if !rep.Valid {
		t.Fatalf("fixture should be valid: %v", rep.Errors)
	}
	edges := Edges(doc.Intake)
	want := []string{
		"inputs.source-sheet -> s1",
		"s1.rows -> s2",
		"s2.anomalies -> s3",
		"s3.findings -> s4",
	}
	if len(edges) != len(want) {
		t.Fatalf("got %d edges, want %d: %v", len(edges), len(want), edges)
	}
	for i, e := range edges {
		if e.String() != want[i] {
			t.Errorf("edge[%d] = %q, want %q", i, e.String(), want[i])
		}
	}
	if Cycle(doc.Intake) != nil {
		t.Error("fixture graph must be acyclic")
	}
	needs := Needs(doc.Intake, "s2")
	if len(needs) != 1 || needs[0] != "s1.rows" {
		t.Errorf("Needs(s2) = %v", needs)
	}
}

// ---------------------------------------------------------------------------
// Skeleton (quad intake init).
// ---------------------------------------------------------------------------

func TestSkeletonIsValidDraft(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "intake.yaml")
	if err := WriteSkeleton(path, "my-process"); err != nil {
		t.Fatal(err)
	}
	doc, issues := Load(path)
	rep := Validate(doc, issues)
	if !rep.Valid {
		t.Fatalf("generated skeleton must validate: %v", rep.Errors)
	}
	if rep.Level != LevelDraft {
		t.Fatalf("skeleton level = %q, want draft (the gaps ARE the onboarding)", rep.Level)
	}
	// Placeholders only: no step title may look like real business content.
	for _, s := range doc.Intake.Steps {
		if !strings.HasPrefix(s.Title, "<") {
			t.Errorf("skeleton title %q is not a placeholder", s.Title)
		}
	}
	// Never overwrite history.
	if err := WriteSkeleton(path, "my-process"); err == nil {
		t.Fatal("WriteSkeleton must refuse to overwrite an existing file")
	}
}

// ---------------------------------------------------------------------------
// Diff (quad intake diff).
// ---------------------------------------------------------------------------

func diffFixture(t *testing.T, a, b string) (*DiffResult, *Report, *Report) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "schemas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "schemas", "x.json"), []byte(`{"type": "array"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	pa := filepath.Join(dir, "a.yaml")
	pb := filepath.Join(dir, "b.yaml")
	if err := os.WriteFile(pa, []byte(a), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pb, []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	docA, issA := Load(pa)
	docB, issB := Load(pb)
	repA := Validate(docA, issA)
	repB := Validate(docB, issB)
	return Diff(docA, docB, repA.Level, repB.Level), repA, repB
}

func TestDiff(t *testing.T) {
	a := header + "steps:\n" +
		step("s1", "tool", VerifySchema, "", "rows") +
		step("s2", "tool", VerifySchema, "rows", "report")

	b := "apiVersion: quadriga/v1\nkind: Intake\nmetadata: {name: t, version: 2}\n" +
		"inputs: [{name: seed, type: json}]\nsteps:\n" +
		step("s1", "llm", VerifySchema, "", "rows") +
		"  - id: s2\n    title: T\n    actor: tool\n    action: Do more\n" +
		"    in: [{name: rows, type: json}]\n" +
		"    out: [{name: summary, type: json}]\n" +
		"    verify: {kind: test, ref: schemas/x.json}\n" +
		"    permissions: [fs:read]\n" +
		step("s3", "tool", VerifySchema, "summary", "")

	res, repA, repB := diffFixture(t, a, b)
	if !repA.Valid || !repB.Valid {
		t.Fatalf("diff inputs must be valid: %v / %v", repA.Errors, repB.Errors)
	}

	if len(res.StepsRemoved) != 0 {
		t.Fatalf("s2 exists on both sides; unexpected removals: %v", res.StepsRemoved)
	}
	if len(res.StepsAdded) != 1 || res.StepsAdded[0].ID != "s3" {
		t.Fatalf("unexpected additions: %v", res.StepsAdded)
	}

	var artAdded, artRemoved []string
	for _, d := range res.ArtifactsAdded {
		artAdded = append(artAdded, d.Step+"."+d.Name)
	}
	for _, d := range res.ArtifactsRemoved {
		artRemoved = append(artRemoved, d.Step+"."+d.Name)
	}
	// a-side s2 produced report; b-side s2 produces summary; s3 adds s3-out.
	// s1.rows exists on both sides and must appear in neither list.
	if !reflect.DeepEqual(artAdded, []string{"s2.summary", "s3.s3-out"}) {
		t.Errorf("artifacts added: %v", artAdded)
	}
	if !reflect.DeepEqual(artRemoved, []string{"s2.report"}) {
		t.Errorf("artifacts removed: %v", artRemoved)
	}

	var actorChange, permChange, verifyChange, versionChange *FieldChange
	for i, c := range res.Changes {
		switch c.Path {
		case "s1.actor":
			actorChange = &res.Changes[i]
		case "s2.permissions":
			permChange = &res.Changes[i]
		case "s2.verify.kind":
			verifyChange = &res.Changes[i]
		case "metadata.version":
			versionChange = &res.Changes[i]
		}
	}
	if actorChange == nil || actorChange.Before != "tool" || actorChange.After != "llm" {
		t.Errorf("s1.actor change missing: %v", res.Changes)
	}
	if permChange == nil || !permChange.Boundary() {
		t.Errorf("permission change must be marked as a boundary: %v", res.Changes)
	}
	if verifyChange == nil || verifyChange.Before != VerifySchema || verifyChange.After != VerifyTest {
		t.Errorf("s2.verify.kind change missing: %v", res.Changes)
	}
	if versionChange == nil || versionChange.Before != "" || versionChange.After != "2" {
		t.Errorf("metadata.version change missing: %v", res.Changes)
	}
}

func TestDiffEmpty(t *testing.T) {
	a := "apiVersion: quadriga/v1\nkind: Intake\nmetadata: {name: t}\nsteps:\n" +
		"  - {id: s1, title: T, actor: human, action: Do}\n"
	res, _, _ := diffFixture(t, a, a)
	if !res.Empty() {
		t.Fatalf("identical inputs must diff empty: %+v", res)
	}
}

// ---------------------------------------------------------------------------
// JSON contract for CI.
// ---------------------------------------------------------------------------

func TestReportJSONShape(t *testing.T) {
	_, rep := checkFixture(t, "plannable.yaml")
	data, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"file", "intake_digest", "valid", "level",
		"errors", "blockers", "warnings", "counts"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("json output lacks %q", key)
		}
	}
	if raw["valid"] != true {
		t.Errorf("valid must be true for the plannable fixture")
	}
	// Empty lists serialize as [], never null: CI pipelines grep them.
	for _, key := range []string{"errors", "blockers", "warnings"} {
		if raw[key] == nil {
			t.Errorf("%q serializes as null; want []", key)
		}
	}
	// Stable for CI: same input, same bytes.
	data2, _ := json.Marshal(rep)
	if string(data) != string(data2) {
		t.Error("json marshaling is not stable")
	}
}
