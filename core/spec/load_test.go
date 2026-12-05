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
}

// TestCounterexamplesAreRejected is acceptance criterion 1 of F-01: all 20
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
			wf, _, diags := Load(ce.file, src)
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
	wf, _, diags := Load("full.yaml", src)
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
	wf, _, diags := Load("quadriga.yaml", []byte(InitTemplate))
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
	_, _, a := Load("ce-06.yaml", src)
	_, _, b := Load("ce-06.yaml", src)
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
	_, _, diags := Load("ordering-only.yaml", src)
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
