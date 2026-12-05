package spec

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// counterexamples are the F-01 acceptance corpus: every spec here must be
// rejected, and the rejecting diagnostic must sit on the exact source line.
// wantLine is the line of the offending field in the fixture file.
var counterexamples = []struct {
	file     string
	wantCode string
	wantLine int
}{
	{"ce-01.yaml", "L1.field.required", 2},
	{"ce-02.yaml", "L1.apiVersion.invalid", 2},
	{"ce-03.yaml", "L1.field.enum", 3},
	{"ce-04.yaml", "L1.field.pattern", 5},
	{"ce-05.yaml", "L1.field.pattern", 14},
	{"ce-06.yaml", "L2.node.duplicate-id", 20},
	{"ce-07.yaml", "L1.field.unknown", 23},
	{"ce-08.yaml", "L1.field.type", 22},
	{"ce-09.yaml", "L2.needs.unknown", 22},
	{"ce-10.yaml", "L2.graph.cycle", 14},
	{"ce-11.yaml", "L2.ref.node-unknown", 24},
	{"ce-12.yaml", "L2.ref.out-unknown", 24},
	{"ce-13.yaml", "L2.ref.not-connected", 23},
	{"ce-14.yaml", "L2.env.not-allowed", 17},
	{"ce-15.yaml", "L2.out.no-required", 14},
	{"ce-16.yaml", "L2.path.escape", 18},
	{"ce-17.yaml", "L2.path.absolute", 18},
	{"ce-18.yaml", "L2.budget.negative", 23},
	{"ce-19.yaml", "L1.field.duration", 16},
	{"ce-20.yaml", "L2.ref.input-unknown", 18},
	{"ce-21.yaml", "L1.field.type", 19},          // BUG-01: required: yes is a string, not a boolean
	{"ce-22.yaml", "L1.field.required", 18},      // BUG-01: required has no default
	{"ce-23.yaml", "L2.out.path-required", 18},   // BUG-02: a required artifact must say where it lands
	{"ce-24.yaml", "L2.out.duplicate-path", 27},  // BUG-03: two producers for one path
	{"ce-25.yaml", "L1.field.duplicate-key", 4},  // BUG-06: top-level duplicate key names the key
	{"ce-26.yaml", "L1.field.pattern", 24},       // BUG-09: in keys must match IDPattern
	{"ce-27.yaml", "L2.agent.no-adapter", 11},    // BUG-12: an agent must declare an adapter
	{"ce-28.yaml", "L1.field.duplicate-key", 25}, // BUG-09: duplicate in keys are rejected
}

// TestCounterexamplesAreRejected is acceptance criterion 1 of F-01: all 28
// counterexample specs are rejected, with the error located to the line.
func TestCounterexamplesAreRejected(t *testing.T) {
	dir := filepath.Join("testdata", "counterexamples")

	// No fixture may exist without an expectation, and no expectation may
	// point at a missing fixture.
	expected := map[string]bool{}
	for _, ce := range counterexamples {
		expected[ce.file] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !expected[e.Name()] {
			t.Errorf("fixture %s has no expectation entry; add it to counterexamples", e.Name())
		}
	}

	for _, ce := range counterexamples {
		t.Run(ce.file, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(dir, ce.file))
			if err != nil {
				t.Fatal(err)
			}
			wf, diags := Load(ce.file, src)
			if HasErrors(diags) && wf != nil {
				t.Fatal("Load returned a workflow together with errors")
			}
			found := false
			for _, d := range diags {
				if d.Level != LevelError {
					continue
				}
				// Every error must be located: a diagnostic without a
				// position is a bug, not a data condition.
				if d.Line <= 0 || d.Col <= 0 {
					t.Errorf("%s: error %s at %d:%d has no location", ce.file, d.Code, d.Line, d.Col)
				}
				if d.Field == "" {
					t.Errorf("%s: error %s has no field path", ce.file, d.Code)
				}
				if d.Code == ce.wantCode {
					found = true
					if d.Line != ce.wantLine {
						t.Errorf("%s: error %s located at line %d, want line %d",
							ce.file, d.Code, d.Line, ce.wantLine)
					}
				}
			}
			if !found {
				t.Errorf("%s: no error with code %s; got %v", ce.file, ce.wantCode, codesOf(diags))
			}
		})
	}
}

func codesOf(ds []Diagnostic) []string {
	var out []string
	for _, d := range ds {
		out = append(out, fmt.Sprintf("%s(%s)", d.Code, d.Level))
	}
	return out
}

// TestValidSpecPasses checks the reference-valid spec: zero errors and zero
// warnings, and the decoded fields survive the round trip.
func TestValidSpecPasses(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "valid", "full.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	wf, diags := Load("full.yaml", src)
	if wf == nil {
		t.Fatalf("expected a workflow, got nil with diags %v", diags)
	}
	if len(diags) != 0 {
		t.Fatalf("expected no diagnostics, got %v", codesOf(diags))
	}
	if wf.Metadata.Name != "valid-example" {
		t.Errorf("metadata.name = %q", wf.Metadata.Name)
	}
	if len(wf.Graph) != 2 || wf.Graph[1].ID != "check" {
		t.Errorf("graph = %+v", wf.Graph)
	}
	if wf.Graph[1].In["rows"] != "$nodes.extract.out.rows" {
		t.Errorf("in.rows = %q", wf.Graph[1].In["rows"])
	}
}

// TestInitTemplateValidates guards `quad init`: the generated spec must pass
// validation with zero diagnostics.
func TestInitTemplateValidates(t *testing.T) {
	wf, diags := Load("quadriga.yaml", []byte(InitTemplate))
	if wf == nil || len(diags) != 0 {
		t.Fatalf("init template does not validate: %v", codesOf(diags))
	}
}

// TestLoadIsDeterministic is acceptance criterion 2/3 groundwork: the same
// file must produce byte-identical diagnostics on every run (and therefore on
// every platform; Load touches no environment state).
func TestLoadIsDeterministic(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "counterexamples", "ce-06.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, a := Load("ce-06.yaml", src)
	_, b := Load("ce-06.yaml", src)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("two loads of the same file produced different diagnostics")
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Fatal("diagnostics JSON is not stable")
	}
}

// TestWarningOnlySpec checks the two-direction inconsistency rule: an
// ordering-only edge is a warning by default and an error under --strict.
func TestWarningOnlySpec(t *testing.T) {
	src := []byte(`apiVersion: quadriga/v1
kind: Workflow
metadata:
  name: ordering-only
inputs: []
agents:
  - id: worker
    adapter: example
graph:
  - id: a
    agent: worker
    out:
      x:
        path: artifacts/x
        required: true
  - id: b
    agent: worker
    needs: [a]
    out:
      y:
        path: artifacts/y
        required: true
`)
	_, diags := Load("ordering-only.yaml", src)
	if HasErrors(diags) {
		t.Fatalf("ordering-only edge must be a warning, got errors: %v", codesOf(diags))
	}
	if warningCount(diags) != 1 {
		t.Fatalf("expected exactly one warning, got %v", codesOf(diags))
	}
	PromoteWarnings(diags)
	if !HasErrors(diags) {
		t.Fatal("strict mode must promote the warning to an error")
	}
}

func warningCount(ds []Diagnostic) int {
	_, w := Count(ds)
	return w
}

// TestBooleanDecoding pins BUG-01: YAML 1.2 booleans are accepted in any
// capitalization and decode to their real value; yes/no/1/"true" are type
// errors, not silent falses.
func TestBooleanDecoding(t *testing.T) {
	const specTmpl = `apiVersion: quadriga/v1
kind: Workflow
metadata:
  name: boolean-table
agents:
  - {id: worker, adapter: example}
graph:
  - id: a
    agent: worker
    out:
      main:
        path: artifacts/main.json
        required: true
      report:
        path: artifacts/report.md
        required: %s
`
	cases := []struct {
		literal string
		want    bool // decoded value; ok=false expects a type error
		ok      bool
	}{
		{"true", true, true},
		{"True", true, true},
		{"TRUE", true, true},
		{"false", false, true},
		{"False", false, true},
		{"FALSE", false, true},
		{"yes", false, false},
		{"no", false, false},
		{"1", false, false},
		{`"true"`, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.literal, func(t *testing.T) {
			_, diags := Load("boolean.yaml", []byte(fmt.Sprintf(specTmpl, tc.literal)))
			found := false
			for _, d := range diags {
				if d.Code == "L1.field.type" && d.Field == "graph[0].out.report.required" {
					found = true
				}
			}
			if found == tc.ok {
				t.Fatalf("literal %s: type error = %v, want %v (diags %v)", tc.literal, found, !tc.ok, codesOf(diags))
			}
			if tc.ok && HasErrors(diags) {
				t.Fatalf("literal %s: unexpected errors %v", tc.literal, codesOf(diags))
			}
		})
	}
}

// TestL2SkippedReported pins BUG-04: when L1 finds errors, the output says so
// with one info diagnostic, the L2 findings stay hidden, and --strict does not
// promote the info note.
func TestL2SkippedReported(t *testing.T) {
	src := []byte(`apiVersion: quadriga/v1
kind: Workflow
metadata: {name: l2-skipped}
agents: [{id: worker, adapter: example}]
templat: x
graph:
  - id: a
    agent: w
    needs: [ghost]
    out: {r: {path: artifacts/r.md, required: true}}
`)
	_, diags := Load("l2-skipped.yaml", src)
	var sawUnknown, sawSkipped bool
	for _, d := range diags {
		switch d.Code {
		case "L1.field.unknown":
			sawUnknown = true
		case "L2.skipped":
			sawSkipped = true
			if d.Level != LevelInfo {
				t.Errorf("L2.skipped level = %s, want info", d.Level)
			}
		case "L2.needs.unknown":
			t.Errorf("L2 must not run while L1 has errors, got %v", d)
		}
	}
	if !sawUnknown {
		t.Fatalf("the L1 error is missing: %v", codesOf(diags))
	}
	if !sawSkipped {
		t.Fatalf("no L2.skipped info diagnostic: %v", codesOf(diags))
	}
	errs, warns := Count(diags)
	if errs != 1 || warns != 0 {
		t.Errorf("counts = %d errors, %d warnings; the info note must not move either", errs, warns)
	}
	PromoteWarnings(diags)
	for _, d := range diags {
		if d.Code == "L2.skipped" && d.Level != LevelInfo {
			t.Fatal("--strict promoted the info diagnostic; the strict contract only covers warnings")
		}
	}
}

// TestOptionalOutputWithoutPathStaysValid pins the BUG-02 positive case: an
// optional artifact may omit its path, and a schema or validator without a
// path is a warning, not an error.
func TestOptionalOutputWithoutPathStaysValid(t *testing.T) {
	src := []byte(`apiVersion: quadriga/v1
kind: Workflow
metadata: {name: optional-path}
agents: [{id: worker, adapter: example}]
graph:
  - id: a
    agent: worker
    out:
      main:
        path: artifacts/main.json
        required: true
      side:
        required: false
      checked:
        schema: schemas/rows.json
        required: false
`)
	_, diags := Load("optional-path.yaml", src)
	if HasErrors(diags) {
		t.Fatalf("optional artifacts without a path must stay valid, got %v", codesOf(diags))
	}
	var warnings int
	for _, d := range diags {
		if d.Code == "L2.out.path-missing" {
			warnings++
			if d.Field != "graph[0].out.checked.schema" {
				t.Errorf("warning field = %s, want graph[0].out.checked.schema", d.Field)
			}
		}
	}
	if warnings != 1 {
		t.Fatalf("want exactly one path-missing warning for the declared schema, got %v", codesOf(diags))
	}
}

// TestDuplicateArtifactPathNormalization pins BUG-03: spellings of one path
// collide after path.Clean, and the comparison is case-insensitive so one spec
// validates identically on every platform.
func TestDuplicateArtifactPathNormalization(t *testing.T) {
	cases := []struct {
		name string
		a, b string
	}{
		{"dot-segment", "artifacts/r.md", "artifacts/./r.md"},
		{"case", "artifacts/r.md", "Artifacts/R.MD"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(`apiVersion: quadriga/v1
kind: Workflow
metadata: {name: dup-path}
agents: [{id: worker, adapter: example}]
graph:
  - id: a
    agent: worker
    out: {r: {path: %s, required: true}}
  - id: b
    agent: worker
    needs: [a]
    out: {r2: {path: %s, required: true}}
`, tc.a, tc.b)
			_, diags := Load("dup-path.yaml", []byte(src))
			if !hasCode(diags, "L2.out.duplicate-path") {
				t.Fatalf("equivalent path spellings must collide, got %v", codesOf(diags))
			}
		})
	}
}

// TestTwoArtifactsOnePath pins BUG-03: two artifacts of one node may not
// share a path either.
func TestTwoArtifactsOnePath(t *testing.T) {
	src := []byte(`apiVersion: quadriga/v1
kind: Workflow
metadata: {name: dup-path-one-node}
agents: [{id: worker, adapter: example}]
graph:
  - id: a
    agent: worker
    out:
      r: {path: artifacts/r.md, required: true}
      r2: {path: artifacts/r.md, required: false}
`)
	_, diags := Load("dup-path-one-node.yaml", []byte(src))
	if !hasCode(diags, "L2.out.duplicate-path") {
		t.Fatalf("two artifacts of one node at one path must be rejected, got %v", codesOf(diags))
	}
}

// TestDistinctPathsStayValid guards against the duplicate-path check being
// over-eager: different files under one directory are fine.
func TestDistinctPathsStayValid(t *testing.T) {
	src := []byte(`apiVersion: quadriga/v1
kind: Workflow
metadata: {name: distinct-paths}
agents: [{id: worker, adapter: example}]
graph:
  - id: a
    agent: worker
    out:
      r: {path: artifacts/r.md, required: true}
      s: {path: artifacts/s.md, required: false}
`)
	_, diags := Load("distinct-paths.yaml", []byte(src))
	if len(diags) != 0 {
		t.Fatalf("distinct paths must stay valid, got %v", codesOf(diags))
	}
}

// TestInKeyHyphenAccepted pins the BUG-09 positive case: a hyphenated
// argument name stays valid.
func TestInKeyHyphenAccepted(t *testing.T) {
	src := []byte(`apiVersion: quadriga/v1
kind: Workflow
metadata: {name: hyphen-arg}
agents: [{id: worker, adapter: example}]
graph:
  - id: a
    agent: worker
    in:
      raw-rows: $inputs.sheet
    out: {r: {path: artifacts/r.md, required: true}}
inputs:
  - id: sheet
`)
	_, diags := Load("hyphen-arg.yaml", []byte(src))
	if len(diags) != 0 {
		t.Fatalf("hyphenated argument names must stay valid, got %v", codesOf(diags))
	}
}

func hasCode(ds []Diagnostic, code string) bool {
	for _, d := range ds {
		if d.Code == code {
			return true
		}
	}
	return false
}
