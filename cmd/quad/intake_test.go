// Smoke tests for the quad CLI shell. The contract logic lives in
// core/spec; these tests pin the command surface: flags, exit codes, and
// the text and JSON renderings.
package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// capture collects everything fn writes to stdout and stderr.
func capture(t *testing.T, fn func()) string {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = w, w
	colorEnabled = false
	fn()
	_ = w.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const coreFixture = "../../core/spec/testdata/"

func TestInitThenValidate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "intake.yaml")

	out := capture(t, func() {
		if code := runIntake([]string{"init", "--file", path, "--no-color"}); code != exitOK {
			t.Errorf("init exit = %d, want 0", code)
		}
	})
	if !strings.Contains(out, "wrote "+path) {
		t.Errorf("init output: %q", out)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("skeleton not written: %v", err)
	}

	// init never overwrites history.
	out = capture(t, func() {
		if code := runIntake([]string{"init", "--file", path}); code != exitInvalid {
			t.Errorf("second init exit = %d, want 1", code)
		}
	})
	if !strings.Contains(out, "already exists") {
		t.Errorf("second init output: %q", out)
	}

	out = capture(t, func() {
		if code := runIntake([]string{"validate", "--file", path, "--no-color"}); code != exitOK {
			t.Errorf("validate exit = %d, want 0 (a draft is valid)", code)
		}
	})
	if !strings.Contains(out, "level: draft") || !strings.Contains(out, "blockers for analyzable") {
		t.Errorf("validate output: %q", out)
	}
}

func TestValidateInvalidFileExitsOne(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "intake.yaml")
	content := "apiVersion: quadriga/v1\nkind: Intake\nmetadata: {name: t}\nsteps:\n" +
		"  - {id: s1, title: T, actor: robot, action: Do}\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	out := capture(t, func() {
		if code := runIntake([]string{"validate", "--file", path, "--no-color"}); code != exitInvalid {
			t.Errorf("validate exit = %d, want 1", code)
		}
	})
	if !strings.Contains(out, "steps[0].actor") {
		t.Errorf("error should point to steps[0].actor: %q", out)
	}
}

func TestValidateMissingFileExitsOne(t *testing.T) {
	capture(t, func() {
		code := runIntake([]string{"validate", "--file", filepath.Join(t.TempDir(), "nope.yaml")})
		if code != exitInvalid {
			t.Errorf("exit = %d, want 1", code)
		}
	})
}

func TestValidateJSONOutput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "intake.yaml")
	if err := os.WriteFile(path, []byte(strings.TrimSpace(`
apiVersion: quadriga/v1
kind: Intake
metadata: {name: t}
steps:
  - {id: s1, title: T, actor: human, action: Do}
`)), 0o644); err != nil {
		t.Fatal(err)
	}
	out := capture(t, func() {
		if code := runIntake([]string{"validate", "--json", "--file", path}); code != exitOK {
			t.Errorf("exit = %d, want 0", code)
		}
	})
	var rep struct {
		File   string `json:"file"`
		Digest string `json:"intake_digest"`
		Valid  bool   `json:"valid"`
		Level  string `json:"level"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("json output does not parse: %v\n%s", err, out)
	}
	if !rep.Valid || rep.Level != "draft" || rep.Digest == "" {
		t.Errorf("unexpected report: %+v", rep)
	}
}

func TestShowTree(t *testing.T) {
	out := capture(t, func() {
		code := runIntake([]string{"show", "--tree", "--no-color",
			"--file", coreFixture + "plannable.yaml"})
		if code != exitOK {
			t.Errorf("exit = %d, want 0", code)
		}
	})
	for _, want := range []string{
		"level: plannable",
		"inputs.source-sheet -> s1",
		"s1.rows -> s2",
		"s3.findings -> s4",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("show --tree output lacks %q:\n%s", want, out)
		}
	}
}

func TestShowInvalidFileExitsOne(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "intake.yaml")
	if err := os.WriteFile(path, []byte("steps: [unclosed"), 0o644); err != nil {
		t.Fatal(err)
	}
	capture(t, func() {
		if code := runIntake([]string{"show", "--file", path}); code != exitInvalid {
			t.Errorf("exit = %d, want 1", code)
		}
	})
}

func TestDiffCommand(t *testing.T) {
	out := capture(t, func() {
		code := runIntake([]string{"diff", "--no-color",
			coreFixture + "draft.yaml", coreFixture + "plannable.yaml"})
		if code != exitOK {
			t.Errorf("exit = %d, want 0", code)
		}
	})
	if !strings.Contains(out, "level: draft -> plannable") {
		t.Errorf("diff should report the level change:\n%s", out)
	}

	// Usage error: diff needs two paths.
	capture(t, func() {
		if code := runIntake([]string{"diff", coreFixture + "draft.yaml"}); code != exitUsage {
			t.Errorf("exit = %d, want 2", code)
		}
	})
}

func TestUnknownCommandAndHelp(t *testing.T) {
	if code := run([]string{"bogus"}); code != exitUsage {
		t.Errorf("unknown command exit = %d, want 2", code)
	}
	if code := run([]string{"help"}); code != exitOK {
		t.Errorf("help exit = %d, want 0", code)
	}
	if code := runIntake([]string{"--file", "x.yaml", "validate"}); code != exitInvalid {
		// Flags before the subcommand must parse; the file x.yaml does not
		// exist, so the run fails as an invalid document, not a usage error.
		t.Errorf("flags-before-subcommand exit = %d, want 1", code)
	}
}
