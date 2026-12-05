package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stevedsun/quadriga/core/spec"
)

// TestValidateJSONGoldenValidSpec pins `quad validate --json` byte-for-byte
// for a valid spec. Together with the CI build matrix (Linux, macOS, Windows)
// this is F-01 acceptance criterion 3: one spec validates identically on
// every platform. The golden contains no diagnostic text, so improving error
// wording never breaks this contract.
func TestValidateJSONGoldenValidSpec(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "core", "spec", "testdata", "valid", "full.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, diags := spec.Load("full.yaml", src)
	var buf bytes.Buffer
	writeJSON(&buf, globals{file: "full.yaml"}, diags, !spec.HasErrors(diags))
	want := "{\n  \"valid\": true,\n  \"spec\": \"full.yaml\",\n  \"errors\": 0,\n  \"warnings\": 0,\n  \"diagnostics\": []\n}\n"
	if buf.String() != want {
		t.Fatalf("JSON output drifted from the golden contract:\n got: %q\nwant: %q", buf.String(), want)
	}
}

// TestValidateJSONGoldenInvalidSpec checks the structure of invalid output:
// stable code, line, column, and field path — the fields CI matches on.
func TestValidateJSONGoldenInvalidSpec(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "core", "spec", "testdata", "counterexamples", "ce-06.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, diags := spec.Load("ce-06.yaml", src)
	var buf bytes.Buffer
	code := writeJSON(&buf, globals{file: "ce-06.yaml"}, diags, !spec.HasErrors(diags))
	if code != exitSpecInvalid {
		t.Fatalf("exit code = %d, want %d", code, exitSpecInvalid)
	}
	var out validateJSON
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, buf.String())
	}
	if out.Valid || out.Errors != 1 || len(out.Diagnostics) != 1 {
		t.Fatalf("summary = valid:%v errors:%d diags:%d", out.Valid, out.Errors, len(out.Diagnostics))
	}
	d := out.Diagnostics[0]
	if d.Code != "L2.node.duplicate-id" || d.Line != 20 || d.Col != 9 || d.Field != "graph[1].id" {
		t.Errorf("diagnostic = %+v", d)
	}
}
