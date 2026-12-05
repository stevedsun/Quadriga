// Smoke tests for the intake command group (F-02). The contract logic lives
// in core/spec/intake; these tests pin the command surface: flags, exit
// codes, and the text and JSON renderings, following the F-01 CLI test
// conventions (run + t.Chdir).
package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// captureOutErr collects everything fn writes to stdout and stderr.
func captureOutErr(t *testing.T, fn func()) string {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = w, w
	fn()
	_ = w.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const intakeFixture = "../../core/spec/intake/testdata/"

// TestIntakeInitThenValidate covers the F-02 happy path: init writes a
// skeleton that validates at the draft level, and init never overwrites.
func TestIntakeInitThenValidate(t *testing.T) {
	t.Chdir(t.TempDir())
	if code := run([]string{"intake", "init"}); code != exitSuccess {
		t.Fatalf("intake init exit = %d, want %d", code, exitSuccess)
	}
	if _, err := os.Stat("intake.yaml"); err != nil {
		t.Fatalf("intake init did not write intake.yaml: %v", err)
	}
	out := captureOutErr(t, func() {
		if code := run([]string{"intake", "validate"}); code != exitSuccess {
			t.Errorf("intake validate exit = %d, want %d (a draft is valid)", code, exitSuccess)
		}
	})
	if !strings.Contains(out, "level: draft") || !strings.Contains(out, "blockers for analyzable") {
		t.Errorf("validate output:\n%s", out)
	}
	// init never overwrites history.
	out = captureOutErr(t, func() {
		if code := run([]string{"intake", "init"}); code != exitSpecInvalid {
			t.Errorf("second intake init exit = %d, want %d", code, exitSpecInvalid)
		}
	})
	if !strings.Contains(out, "already exists") {
		t.Errorf("second init output: %q", out)
	}
}

// TestIntakeValidateRejectsInvalidFile pins the exit code contract: an L1/L2
// failure exits 1 and the error points at steps[i].field.
func TestIntakeValidateRejectsInvalidFile(t *testing.T) {
	t.Chdir(t.TempDir())
	content := "apiVersion: quadriga/v1\nkind: Intake\nmetadata: {name: t}\nsteps:\n" +
		"  - {id: s1, title: T, actor: robot, action: Do}\n"
	if err := os.WriteFile("intake.yaml", []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureOutErr(t, func() {
		if code := run([]string{"intake", "validate"}); code != exitSpecInvalid {
			t.Errorf("exit = %d, want %d", code, exitSpecInvalid)
		}
	})
	if !strings.Contains(out, "steps[0].actor") {
		t.Errorf("error should point to steps[0].actor:\n%s", out)
	}
}

func TestIntakeValidateMissingFile(t *testing.T) {
	t.Chdir(t.TempDir())
	captureOutErr(t, func() {
		if code := run([]string{"intake", "validate"}); code != exitSpecInvalid {
			t.Errorf("exit = %d, want %d", code, exitSpecInvalid)
		}
	})
}

// TestIntakeValidateJSON pins the machine-readable contract.
func TestIntakeValidateJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	content := "apiVersion: quadriga/v1\nkind: Intake\nmetadata: {name: t}\nsteps:\n" +
		"  - {id: s1, title: T, actor: human, action: Do}\n"
	if err := os.WriteFile("intake.yaml", []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureOutErr(t, func() {
		if code := run([]string{"--json", "intake", "validate"}); code != exitSuccess {
			t.Errorf("exit = %d, want %d", code, exitSuccess)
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

func TestIntakeShowTree(t *testing.T) {
	out := captureOutErr(t, func() {
		code := run([]string{"intake", "show", "--tree", "--file",
			filepath.Join(intakeFixture, "plannable.yaml")})
		if code != exitSuccess {
			t.Errorf("exit = %d, want %d", code, exitSuccess)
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

func TestIntakeShowInvalidFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("intake.yaml", []byte("steps: [unclosed"), 0o644); err != nil {
		t.Fatal(err)
	}
	captureOutErr(t, func() {
		if code := run([]string{"intake", "show"}); code != exitSpecInvalid {
			t.Errorf("exit = %d, want %d", code, exitSpecInvalid)
		}
	})
}

func TestIntakeDiff(t *testing.T) {
	out := captureOutErr(t, func() {
		code := run([]string{"intake", "diff",
			filepath.Join(intakeFixture, "draft.yaml"),
			filepath.Join(intakeFixture, "plannable.yaml")})
		if code != exitSuccess {
			t.Errorf("exit = %d, want %d", code, exitSuccess)
		}
	})
	if !strings.Contains(out, "level: draft -> plannable") {
		t.Errorf("diff should report the level change:\n%s", out)
	}

	// Usage error: diff needs two paths.
	captureOutErr(t, func() {
		code := run([]string{"intake", "diff", filepath.Join(intakeFixture, "draft.yaml")})
		if code != exitSpecInvalid {
			t.Errorf("diff usage exit = %d, want %d", code, exitSpecInvalid)
		}
	})
}

// TestIntakeDefaultFile: intake commands address intake.yaml, not the spec
// default quadriga.yaml, unless --file says otherwise.
func TestIntakeDefaultFile(t *testing.T) {
	t.Chdir(t.TempDir())
	// No intake.yaml present: validate must fail on intake.yaml, not
	// quadriga.yaml.
	out := captureOutErr(t, func() {
		if code := run([]string{"intake", "validate"}); code != exitSpecInvalid {
			t.Errorf("exit = %d, want %d", code, exitSpecInvalid)
		}
	})
	if !strings.Contains(out, "intake.yaml") {
		t.Errorf("default file should be intake.yaml:\n%s", out)
	}
}
