package main

// Tests for `quad analyze` (F-03): the command surface — the level gate, the
// analysis.json side effect, the JSON contract, and --explain-score. The
// scoring logic itself lives in core/spec/analysis and is tested there.

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stevedsun/quadriga/core/spec/analysis"
	"github.com/stevedsun/quadriga/core/spec/intake"
)

// copyFixtures brings the shared intake testdata into a scratch directory,
// because analyze writes analysis.json beside the intake file.
func copyFixtures(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(intakeFixture)); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
}

// TestAnalyzeRefusesBelowAnalyzable pins F-03 4.1: the analyzer refuses to run
// on a draft intake instead of inferring, exits 1 (the spec side is not
// ready, not the command line), and says what to fill in.
func TestAnalyzeRefusesBelowAnalyzable(t *testing.T) {
	copyFixtures(t)
	var code int
	out := captureOutErr(t, func() {
		code = run([]string{"analyze", "--file", "draft.yaml"})
	})
	if code != exitSpecInvalid {
		t.Errorf("exit = %d, want %d (below analyzable)", code, exitSpecInvalid)
	}
	if !strings.Contains(out, "level: draft") {
		t.Errorf("output should print the level and its blockers:\n%s", out)
	}
	if !strings.Contains(out, "requires level analyzable") {
		t.Errorf("output should say the analyzer refuses to run:\n%s", out)
	}
}

// TestAnalyzeWritesJSONReport covers the happy path: an analyzable intake
// gets a verdict, analysis.json lands beside it, and its intake_digest ties
// the verdict to the exact input (F-02 4.8 traceability).
func TestAnalyzeWritesJSONReport(t *testing.T) {
	copyFixtures(t)
	var code int
	out := captureOutErr(t, func() {
		code = run([]string{"analyze", "--file", "analyzable.yaml"})
	})
	if code != exitSuccess {
		t.Errorf("exit = %d, want %d (a verdict is an answer, not an error)", code, exitSuccess)
	}
	for _, want := range []string{"verdict:", "dimensions:", "wrote analysis.json"} {
		if !strings.Contains(out, want) {
			t.Errorf("human output misses %q:\n%s", want, out)
		}
	}

	raw, err := os.ReadFile("analysis.json")
	if err != nil {
		t.Fatalf("analysis.json was not written beside the intake: %v", err)
	}
	var res analysis.Report
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("analysis.json is not valid JSON: %v", err)
	}
	src, err := os.ReadFile("analyzable.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if want := intake.Digest(src); res.IntakeDigest != want {
		t.Errorf("intake_digest = %q, want %q", res.IntakeDigest, want)
	}
	if res.Verdict == "" || len(res.Dimensions) != 6 || res.WeightVersion == "" {
		t.Errorf("report is incomplete: verdict=%q dimensions=%d", res.Verdict, len(res.Dimensions))
	}
}

// TestAnalyzeJSONOutput pins the --json contract: one JSON object on stdout
// with the full evidence chain, and the same verdict as analysis.json.
func TestAnalyzeJSONOutput(t *testing.T) {
	copyFixtures(t)
	var code int
	out := captureOutErr(t, func() {
		code = run([]string{"analyze", "--file", "analyzable.yaml", "--json"})
	})
	if code != exitSuccess {
		t.Errorf("exit = %d, want %d", code, exitSuccess)
	}
	var res analysis.Report
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("--json output is not one JSON object: %v\n%s", err, out)
	}
	for _, d := range res.Dimensions {
		if len(d.Evidence) == 0 {
			t.Errorf("%s carries no evidence in JSON mode", d.Key)
		}
	}
	raw, err := os.ReadFile("analysis.json")
	if err != nil {
		t.Fatalf("analysis.json was not written in JSON mode: %v", err)
	}
	var fromFile analysis.Report
	if err := json.Unmarshal(raw, &fromFile); err != nil {
		t.Fatal(err)
	}
	if fromFile.Verdict != res.Verdict || fromFile.Score != res.Score {
		t.Errorf("analysis.json (%s/%.1f) disagrees with stdout (%s/%.1f)",
			fromFile.Verdict, fromFile.Score, res.Verdict, res.Score)
	}
}

// TestAnalyzeExplainScore: --explain-score prints the evidence behind each
// dimension and each boundary, so a user can challenge one rule at a time.
func TestAnalyzeExplainScore(t *testing.T) {
	copyFixtures(t)
	var code int
	plain := captureOutErr(t, func() {
		code = run([]string{"analyze", "--file", "analyzable.yaml"})
	})
	if code != exitSuccess {
		t.Fatalf("exit = %d", code)
	}
	explained := captureOutErr(t, func() {
		code = run([]string{"analyze", "--file", "analyzable.yaml", "--explain-score"})
	})
	if code != exitSuccess {
		t.Fatalf("exit = %d", code)
	}
	if len(explained) <= len(plain) {
		t.Errorf("--explain-score should print more than the summary")
	}
	if !strings.Contains(explained, "·") {
		t.Errorf("--explain-score output carries no evidence lines:\n%s", explained)
	}
}

// TestAnalyzeRejectsUnexpectedArguments: unknown flags and positional
// arguments are usage errors, consistent with the other commands.
func TestAnalyzeRejectsUnexpectedArguments(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"analyze", "extra-positional"},
		{"analyze", "--bogus-flag"},
	} {
		var code int
		captureOutErr(t, func() {
			code = run(args)
		})
		if code != exitUsage {
			t.Errorf("run(%v) exit = %d, want %d", args, code, exitUsage)
		}
	}
}
