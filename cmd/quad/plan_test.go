package main

// Tests for `quad plan` (F-04): the command surface — the plannable level
// gate, the output directory contract, the suggestion and override inputs,
// and the guarantee that a written spec passes `quad validate --strict`.
// The planning logic itself lives in core/spec/planning and is tested
// there.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stevedsun/quadriga/core/spec/intake"
	"github.com/stevedsun/quadriga/core/spec/planning"
)

// TestPlanRefusesBelowPlannable pins the level gate: planning needs
// context_cost and duration estimates, so an analyzable-but-not-plannable
// intake is refused with its blockers instead of guessed at.
func TestPlanRefusesBelowPlannable(t *testing.T) {
	copyFixtures(t)
	for _, fixture := range []string{"draft.yaml", "analyzable.yaml"} {
		var code int
		out := captureOutErr(t, func() {
			code = run([]string{"plan", "--file", fixture})
		})
		if code != exitSpecInvalid {
			t.Errorf("%s: exit = %d, want %d", fixture, code, exitSpecInvalid)
		}
		if !strings.Contains(out, "requires level plannable") {
			t.Errorf("%s: output should say the gate:\n%s", fixture, out)
		}
		for _, name := range []string{"workflow.yaml", "plan.json"} {
			if _, err := os.Stat(filepath.Join("plan", name)); err == nil {
				t.Errorf("%s: nothing may be written below the gate, found %s", fixture, name)
			}
		}
	}
}

// TestPlanWritesOutputDir covers the happy path: a plannable intake yields
// the four output files, the verdict travels with the digest, and the
// generated spec passes `quad validate --strict` (F-04 acceptance criterion
// 3, end to end).
func TestPlanWritesOutputDir(t *testing.T) {
	copyFixtures(t)
	var code int
	out := captureOutErr(t, func() {
		code = run([]string{"plan", "--file", "plannable.yaml"})
	})
	if code != exitSuccess {
		t.Fatalf("exit = %d, want %d:\n%s", code, exitSuccess, out)
	}
	for _, want := range []string{"plan: 3 nodes", "budget estimate", "wrote plan/workflow.yaml"} {
		if !strings.Contains(out, want) {
			t.Errorf("human output misses %q:\n%s", want, out)
		}
	}

	for _, name := range []string{"workflow.yaml", "rationale.md", "analysis.json", "plan.json"} {
		if _, err := os.Stat(filepath.Join("plan", name)); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}

	// The spec passes strict validation — the same command a user runs.
	var vcode int
	vout := captureOutErr(t, func() {
		vcode = run([]string{"validate", "--strict", "--file", "plan/workflow.yaml"})
	})
	if vcode != exitSuccess {
		t.Errorf("the generated spec fails --strict (exit %d):\n%s", vcode, vout)
	}

	// plan.json ties the plan to the exact intake version.
	raw, err := os.ReadFile("plan/plan.json")
	if err != nil {
		t.Fatal(err)
	}
	var p planning.Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("plan.json is not valid JSON: %v", err)
	}
	src, err := os.ReadFile("plannable.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if p.IntakeDigest != intake.Digest(src) {
		t.Errorf("intake_digest = %q, want the digest of the source file", p.IntakeDigest)
	}
	if len(p.Nodes) != 3 {
		t.Errorf("plan.json nodes = %d, want 3", len(p.Nodes))
	}
	if len(p.HumanGates) != 1 || p.HumanGates[0].Step != "s4" {
		t.Errorf("human gates = %+v, want the s4 gate", p.HumanGates)
	}

	// rationale.md carries the because anchors.
	md, err := os.ReadFile("plan/rationale.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(md), "because") {
		t.Error("rationale.md does not carry because anchors")
	}
}

// TestPlanRefusesOverwrite: a second plan into the same directory is
// refused unless the user says --overwrite. Plan history is never replaced
// silently, the same rule intake authoring follows.
func TestPlanRefusesOverwrite(t *testing.T) {
	copyFixtures(t)
	run := func(args ...string) int {
		var code int
		captureOutErr(t, func() { code = run(args) })
		return code
	}
	if code := run("plan", "--file", "plannable.yaml"); code != exitSuccess {
		t.Fatalf("first plan: exit %d", code)
	}
	if code := run("plan", "--file", "plannable.yaml"); code != exitUsage {
		t.Errorf("second plan without --overwrite: exit %d, want %d", code, exitUsage)
	}
	if code := run("plan", "--file", "plannable.yaml", "--overwrite"); code != exitSuccess {
		t.Errorf("second plan with --overwrite: exit %d, want %d", code, exitSuccess)
	}
}

// TestPlanSuggestionsAndOverrides runs the two stage ② inputs end to end: a
// suggestion that violates the permission constraint is rejected with an
// event, a backend override that conflicts with a suggestion warns, and the
// spec takes the override.
func TestPlanSuggestionsAndOverrides(t *testing.T) {
	copyFixtures(t)

	sugg := `{
	  "nodes": [
	    {"node": "s2", "backend": "codex", "responsibilities": "Review each record",
	     "permissions": ["fs:read", "net:smtp"]}
	  ]
	}`
	if err := os.WriteFile("suggestions.json", []byte(sugg), 0o644); err != nil {
		t.Fatal(err)
	}
	ovr := "agents:\n  s2:\n    backend: claude\n"
	if err := os.WriteFile("overrides.yaml", []byte(ovr), 0o644); err != nil {
		t.Fatal(err)
	}

	var code int
	out := captureOutErr(t, func() {
		code = run([]string{"plan", "--file", "plannable.yaml",
			"--suggestions", "suggestions.json", "--overrides", "overrides.yaml"})
	})
	if code != exitSuccess {
		t.Fatalf("exit = %d:\n%s", code, out)
	}

	// The permission violation was rejected with a matching event.
	raw, err := os.ReadFile("plan/plan.json")
	if err != nil {
		t.Fatal(err)
	}
	var p planning.Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range p.Events {
		if e.Type == planning.EventRejected && e.Reason == "permission_not_in_intake" {
			found = true
		}
	}
	if !found {
		t.Errorf("no permission rejection event in plan.json: %+v", p.Events)
	}

	// The override beat the suggestion, with a warning.
	if p.Node("s2") == nil || p.Node("s2").Backend != "claude" {
		t.Errorf("the override did not win: %+v", p.Node("s2"))
	}
	var warned bool
	for _, w := range p.Warnings {
		if w.Code == "override_conflict" {
			warned = true
		}
	}
	if !warned {
		t.Errorf("the backend conflict produced no warning: %+v", p.Warnings)
	}

	// And the spec carries the override.
	specSrc, err := os.ReadFile("plan/workflow.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(specSrc), "adapter: claude") {
		t.Errorf("the override did not reach workflow.yaml:\n%s", specSrc)
	}
	if strings.Contains(string(specSrc), "net:smtp") {
		t.Errorf("the rejected permission leaked into workflow.yaml:\n%s", specSrc)
	}
}

// TestPlanOverrideRefusalExitsOne: an override the constraints refuse is a
// content refusal: exit 1, nothing written.
func TestPlanOverrideRefusalExitsOne(t *testing.T) {
	copyFixtures(t)
	ovr := "graph:\n  - op: drop\n    node: no-such-node\n"
	if err := os.WriteFile("overrides.yaml", []byte(ovr), 0o644); err != nil {
		t.Fatal(err)
	}
	var code int
	out := captureOutErr(t, func() {
		code = run([]string{"plan", "--file", "plannable.yaml", "--overrides", "overrides.yaml"})
	})
	if code != exitSpecInvalid {
		t.Errorf("exit = %d, want %d:\n%s", code, exitSpecInvalid, out)
	}
	if !strings.Contains(out, "no node") {
		t.Errorf("the refusal should name the problem:\n%s", out)
	}
	if _, err := os.Stat("plan/workflow.yaml"); err == nil {
		t.Error("a refused override must not write a spec")
	}
}

// TestPlanJSONOutput: --json emits the machine-readable plan on stdout.
func TestPlanJSONOutput(t *testing.T) {
	copyFixtures(t)
	var code int
	out := captureOutErr(t, func() {
		code = run([]string{"plan", "--file", "plannable.yaml", "--json"})
	})
	if code != exitSuccess {
		t.Fatalf("exit = %d, want %d", code, exitSuccess)
	}
	var p planning.Plan
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("--json output is not the plan document: %v\n%s", err, out)
	}
	if p.IntakeDigest == "" || len(p.Nodes) == 0 {
		t.Errorf("--json output is incomplete: %s", out)
	}
}

// TestPlanSuggestionsUnknownField is BUG-24: a misspelled field in the
// suggestions file is a usage error that names the field, never a silent
// drop. No output directory is created.
func TestPlanSuggestionsUnknownField(t *testing.T) {
	copyFixtures(t)
	bad := `{"nodes": [{"node": "s1", "permisions": ["net"], "responsibilities": "x"}]}`
	if err := os.WriteFile("sug-typo.json", []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	var code int
	out := captureOutErr(t, func() {
		code = run([]string{"plan", "--file", "plannable.yaml", "--out", "out-typo", "--suggestions", "sug-typo.json"})
	})
	if code != exitUsage {
		t.Errorf("exit = %d, want %d (a strict decode is a usage problem):\n%s", code, exitUsage, out)
	}
	if !strings.Contains(out, "permisions") {
		t.Errorf("the error should name the unknown field:\n%s", out)
	}
	if _, err := os.Stat("out-typo"); err == nil {
		t.Error("nothing may be written when the suggestions file is rejected")
	}
}

// TestPlanFlagValueIsFlag is BUG-26 at the command level: --out --force is
// a usage error, not a directory named --force.
func TestPlanFlagValueIsFlag(t *testing.T) {
	copyFixtures(t)
	var code int
	out := captureOutErr(t, func() {
		code = run([]string{"plan", "--file", "plannable.yaml", "--out", "--force"})
	})
	if code != exitUsage {
		t.Errorf("exit = %d, want %d:\n%s", code, exitUsage, out)
	}
	if !strings.Contains(out, "--out needs a value, got the flag --force") {
		t.Errorf("the error should name both tokens:\n%s", out)
	}
	if _, err := os.Stat("--force"); err == nil {
		t.Error("a directory named --force was created")
	}
}
