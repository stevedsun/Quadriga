package main

// Contract tests: the CLI's externally observable promises — exit codes
// (BUG-15, BUG-16), flag parsing (BUG-08), the --json failure shape (BUG-10),
// and duration rendering (BUG-07).

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"
)

// TestFormatDuration pins BUG-07: no rendered duration is shorter than the
// value it represents.
func TestFormatDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{45 * time.Second, "45s"},
		{90 * time.Second, "1m30s"},
		{time.Hour, "1h"},
		{90 * time.Minute, "1h30m"},
		{30 * time.Minute, "30m"},
		{60 * time.Minute, "1h"},
		{time.Hour + 30*time.Minute + 15*time.Second, "1h30m15s"},
		{time.Hour + 15*time.Second, "1h0m15s"},
	}
	for _, tc := range cases {
		if got := formatDuration(tc.d); got != tc.want {
			t.Errorf("formatDuration(%s) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

// TestEmptyFlagValues pins BUG-08: a flag with a missing or empty value is a
// usage error naming the flag, in both the =-joined and space-separated forms.
func TestEmptyFlagValues(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--file="}, "--file needs a value"},
		{[]string{"--run-dir="}, "--run-dir needs a value"},
		{[]string{"--file"}, "--file needs a value"},
		{[]string{"--run-dir"}, "--run-dir needs a value"},
		{[]string{"--file", ""}, "--file needs a value"},
		{[]string{"--run-dir", ""}, "--run-dir needs a value"},
	}
	for _, tc := range cases {
		_, _, err := parseGlobals(tc.args)
		if err == nil {
			t.Errorf("%v: expected an error", tc.args)
			continue
		}
		if err.Error() != tc.want {
			t.Errorf("%v: error = %q, want %q", tc.args, err.Error(), tc.want)
		}
	}

	// The happy paths still parse.
	g, rest, err := parseGlobals([]string{"--file=spec.yaml", "--run-dir=out", "validate"})
	if err != nil || g.file != "spec.yaml" || g.runDir != "out" || len(rest) != 1 || rest[0] != "validate" {
		t.Errorf("parseGlobals = %+v rest=%v err=%v", g, rest, err)
	}
	g, rest, err = parseGlobals([]string{"--file", "spec.yaml", "validate"})
	if err != nil || g.file != "spec.yaml" || !g.fileSet || len(rest) != 1 {
		t.Errorf("parseGlobals = %+v rest=%v err=%v", g, rest, err)
	}
}

// TestUsageExitCodes pins BUG-16: command-line misuse exits 64 (EX_USAGE), so
// a CI job can tell "the user typed the command wrong" from "the workflow they
// wrote is broken" (exit 1).
func TestUsageExitCodes(t *testing.T) {
	t.Chdir(t.TempDir())
	cases := [][]string{
		{},                             // no command at all
		{"bogus"},                      // unknown command
		{"--file"},                     // flag with no value
		{"--file="},                    // flag with empty value
		{"validate", "--bogus-flag"},   // unknown command flag
		{"validate", "--file", "nope"}, // unreadable spec file
		{"explain", "--file", "nope"},  // unreadable spec file
		{"migrate", "--file", "nope"},  // unreadable spec file
		{"intake", "nope"},             // unknown intake subcommand
		{"intake", "diff", "only-one"}, // diff needs two paths
	}
	for _, args := range cases {
		var code int
		out := captureOutErr(t, func() {
			code = run(args)
		})
		if code != exitUsage {
			t.Errorf("run(%v) exit = %d, want %d (EX_USAGE)\noutput:\n%s", args, code, exitUsage, out)
		}
	}
}

// TestUsageVersusSpecInvalid makes the exit-code distinction explicit in one
// place: the same broken spec exits 1, a missing file exits 64.
func TestUsageVersusSpecInvalid(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("quadriga.yaml", []byte("graph: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var code int
	captureOutErr(t, func() {
		code = run([]string{"validate"})
	})
	if code != exitSpecInvalid {
		t.Errorf("invalid spec exit = %d, want %d", code, exitSpecInvalid)
	}
	captureOutErr(t, func() {
		code = run([]string{"validate", "--file", "missing.yaml"})
	})
	if code != exitUsage {
		t.Errorf("missing file exit = %d, want %d", code, exitUsage)
	}
}

// TestStrictEqualsForm pins BUG-16: --strict=true and --strict=false are both
// accepted, and =false means "not strict".
func TestStrictEqualsForm(t *testing.T) {
	t.Chdir(t.TempDir())
	spec := `apiVersion: quadriga/v1
kind: Workflow
metadata:
  name: strict-forms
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
`
	if err := os.WriteFile("quadriga.yaml", []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	var code int
	captureOutErr(t, func() { code = run([]string{"validate"}) })
	if code != exitSuccess {
		t.Errorf("default exit = %d, want %d (the warning must not fail)", code, exitSuccess)
	}
	captureOutErr(t, func() { code = run([]string{"validate", "--strict=true"}) })
	if code != exitSpecInvalid {
		t.Errorf("--strict=true exit = %d, want %d", code, exitSpecInvalid)
	}
	captureOutErr(t, func() { code = run([]string{"validate", "--strict=false"}) })
	if code != exitSuccess {
		t.Errorf("--strict=false exit = %d, want %d (false means not strict)", code, exitSuccess)
	}
}

// failingWriter fails every write, like a closed pipe.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

// TestWriteJSONWriteError pins BUG-10: a failed write is a non-zero exit, not
// a silent success.
func TestWriteJSONWriteError(t *testing.T) {
	code := writeJSON(failingWriter{}, globals{file: "x.yaml"}, nil, true)
	if code == exitSuccess {
		t.Fatal("writeJSON reported success although the write failed")
	}
	code = writeJSON(failingWriter{}, globals{file: "x.yaml"}, nil, false)
	if code == exitSuccess {
		t.Fatal("writeJSON returned success for an invalid spec it could not write")
	}
}

// TestJSONFailureShape pins BUG-10: `--json` writes one valid JSON object to
// stdout even when the spec file cannot be read, with the reason in the error
// field, so `quad validate --json | jq .valid` gets an answer.
func TestJSONFailureShape(t *testing.T) {
	t.Chdir(t.TempDir())
	out := captureOutErr(t, func() {
		if code := run([]string{"validate", "--json", "--file", "missing.yaml"}); code != exitUsage {
			t.Errorf("exit = %d, want %d", code, exitUsage)
		}
	})
	var res validateJSON
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\n%s", err, out)
	}
	if res.Valid {
		t.Errorf("valid = true, want false")
	}
	if res.Error == "" {
		t.Errorf("the error field is empty; the failure reason must be machine-readable:\n%s", out)
	}
	if len(res.Diagnostics) != 0 {
		t.Errorf("diagnostics = %v, want none", res.Diagnostics)
	}

	// The human mode contract is unchanged: a plain message, no JSON.
	out = captureOutErr(t, func() {
		if code := run([]string{"validate", "--file", "missing.yaml"}); code != exitUsage {
			t.Errorf("human mode exit = %d, want %d", code, exitUsage)
		}
	})
	if isJSON(out) {
		t.Errorf("human mode printed JSON:\n%s", out)
	}
}

func isJSON(s string) bool {
	var v any
	return json.Unmarshal([]byte(s), &v) == nil
}

// TestExitCodesDocumented pins BUG-15: every exit code the binary can return
// appears in the F-01 table, and the table names no code the binary does not
// define. The contract is enforced by a test, not by review.
func TestExitCodesDocumented(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "docs", "features", "F-01-spec-and-cli.md"))
	if err != nil {
		t.Fatal(err)
	}
	documented := map[int]bool{}
	re := regexp.MustCompile(`(?m)^\| (\d+) \|`)
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		code, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("bad exit-code row %q: %v", m[1], err)
		}
		documented[code] = true
	}
	defined := map[int]bool{
		exitSuccess:         true,
		exitSpecInvalid:     true,
		exitAdmissionFailed: true,
		exitRunFailed:       true,
		exitBudgetExceeded:  true,
		exitGateFailed:      true,
		exitUsage:           true,
		exitNotImplemented:  true,
	}
	for code := range defined {
		if !documented[code] {
			t.Errorf("exit code %d is returned by the binary but missing from the F-01 table", code)
		}
	}
	for code := range documented {
		if !defined[code] {
			t.Errorf("the F-01 table documents exit code %d, which the binary never returns", code)
		}
	}
}

// TestFlagSwallowsFlag pins BUG-26: a value flag never takes the next flag
// token as its value, in either parser and either form.
func TestFlagSwallowsFlag(t *testing.T) {
	globalCases := []struct {
		args []string
		want string
	}{
		{[]string{"--file", "--json"}, "--file needs a value, got the flag --json"},
		{[]string{"--run-dir", "--no-color"}, "--run-dir needs a value, got the flag --no-color"},
		{[]string{"--file=--json"}, "--file needs a value, got the flag --json"},
	}
	for _, tc := range globalCases {
		_, _, err := parseGlobals(tc.args)
		if err == nil {
			t.Errorf("%v: expected an error", tc.args)
			continue
		}
		if err.Error() != tc.want {
			t.Errorf("%v: error = %q, want %q", tc.args, err.Error(), tc.want)
		}
	}

	planCases := []struct {
		args []string
		want string
	}{
		{[]string{"--out", "--force"}, "--out needs a value, got the flag --force"},
		{[]string{"--suggestions", "--overwrite"}, "--suggestions needs a value, got the flag --overwrite"},
		{[]string{"--out=--force"}, "--out needs a value, got the flag --force"},
	}
	for _, tc := range planCases {
		_, _, err := parsePlanFlags(tc.args)
		if err == nil {
			t.Errorf("%v: expected an error", tc.args)
			continue
		}
		if err.Error() != tc.want {
			t.Errorf("%v: error = %q, want %q", tc.args, err.Error(), tc.want)
		}
	}
}
