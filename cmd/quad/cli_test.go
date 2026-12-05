package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stevedsun/quadriga/core/spec"
)

// TestInitThenValidate covers the happy path end to end: init generates a
// spec that validate accepts, with the F-01 exit codes.
func TestInitThenValidate(t *testing.T) {
	t.Chdir(t.TempDir())
	if code := run([]string{"init"}); code != exitSuccess {
		t.Fatalf("init exit = %d, want %d", code, exitSuccess)
	}
	if _, err := os.Stat("quadriga.yaml"); err != nil {
		t.Fatalf("init did not write quadriga.yaml: %v", err)
	}
	for _, dir := range []string{"artifacts", "schemas", "checks", "runs"} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("init did not create %s/: %v", dir, err)
		}
	}
	if code := run([]string{"validate"}); code != exitSuccess {
		t.Fatalf("validate exit = %d, want %d", code, exitSuccess)
	}
	// init must not clobber an existing spec; refusing is usage trouble
	// (exit 64), not a spec validation failure (exit 1)
	if code := run([]string{"init"}); code != exitUsage {
		t.Fatalf("second init exit = %d, want %d", code, exitUsage)
	}
}

// TestValidateRejectsInvalidSpec checks the exit code contract: an L1/L2
// failure exits 1, never another code.
func TestValidateRejectsInvalidSpec(t *testing.T) {
	t.Chdir(t.TempDir())
	spec := "apiVersion: quadriga/v1\nkind: Workflow\nmetadata: {name: x}\ngraph: []\n"
	if err := os.WriteFile("quadriga.yaml", []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"validate"}); code != exitSpecInvalid {
		t.Fatalf("validate exit = %d, want %d", code, exitSpecInvalid)
	}
}

// TestValidateStrictPromotesWarning: an ordering-only edge passes by default
// and fails under --strict.
func TestValidateStrictPromotesWarning(t *testing.T) {
	t.Chdir(t.TempDir())
	spec := `apiVersion: quadriga/v1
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
`
	if err := os.WriteFile("quadriga.yaml", []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"validate"}); code != exitSuccess {
		t.Fatalf("validate exit = %d, want %d (warning must not fail)", code, exitSuccess)
	}
	if code := run([]string{"validate", "--strict"}); code != exitSpecInvalid {
		t.Fatalf("validate --strict exit = %d, want %d", code, exitSpecInvalid)
	}
}

// TestJSONOutputStable: `quad validate --json` must be byte-identical across
// invocations for CI use.
func TestJSONOutputStable(t *testing.T) {
	diags := loadFixtureDiags(t)
	g := globals{file: "ce-06.yaml"}
	var a, b bytes.Buffer
	writeJSON(&a, g, diags, false)
	writeJSON(&b, g, diags, false)
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("JSON output is not stable across invocations")
	}
	if !bytes.Contains(a.Bytes(), []byte(`"code": "L2.node.duplicate-id"`)) {
		t.Errorf("JSON output missing the stable error code:\n%s", a.String())
	}
}

// TestExplainValidSpec: explain on a valid spec succeeds; explain on an
// invalid spec reports the diagnostics and exits 1.
func TestExplainValidSpec(t *testing.T) {
	t.Chdir(t.TempDir())
	if code := run([]string{"init"}); code != exitSuccess {
		t.Fatal("init failed")
	}
	if code := run([]string{"explain"}); code != exitSuccess {
		t.Fatalf("explain exit = %d, want %d", code, exitSuccess)
	}
	if err := os.WriteFile("quadriga.yaml", []byte("graph: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"explain"}); code != exitSpecInvalid {
		t.Fatalf("explain on invalid spec exit = %d, want %d", code, exitSpecInvalid)
	}
}

// TestNotImplementedStubs: the commands owned by later features exit 69 and
// name their owning feature. analyze (F-03) landed, so it asserts the
// spec-side failure instead: no intake file is a usage problem, not a stub.
func TestNotImplementedStubs(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, cmd := range []string{"run", "status", "logs", "verify", "memory", "skill"} {
		if code := run([]string{cmd}); code != exitNotImplemented {
			t.Errorf("%s exit = %d, want %d", cmd, code, exitNotImplemented)
		}
	}
	for _, cmd := range []string{"analyze", "plan"} {
		if code := run([]string{cmd}); code != exitSpecInvalid {
			t.Errorf("%s without an intake exit = %d, want %d (implemented; the missing file is a spec problem)", cmd, code, exitSpecInvalid)
		}
	}
}

// TestMigrateOnCurrentVersion: a v1 spec is a no-op; an unknown version is
// rejected with the supported version named.
func TestMigrateOnCurrentVersion(t *testing.T) {
	t.Chdir(t.TempDir())
	if code := run([]string{"init"}); code != exitSuccess {
		t.Fatal("init failed")
	}
	if code := run([]string{"migrate"}); code != exitSuccess {
		t.Fatalf("migrate exit = %d, want %d", code, exitSuccess)
	}
	old := "apiVersion: quadriga/v0\nkind: Workflow\n"
	if err := os.WriteFile("quadriga.yaml", []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"migrate"}); code != exitSpecInvalid {
		t.Fatalf("migrate from unknown version exit = %d, want %d", code, exitSpecInvalid)
	}
}

// loadFixtureDiags loads a counterexample fixture through the real loader so
// the JSON renderer is tested on genuine diagnostics.
func loadFixtureDiags(t *testing.T) []spec.Diagnostic {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "core", "spec", "testdata", "counterexamples", "ce-06.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, diags := spec.Load("ce-06.yaml", src)
	return diags
}
