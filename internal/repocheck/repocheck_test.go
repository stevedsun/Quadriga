// Package repocheck holds tests for claims about the repository itself:
// structure, CI configuration, and documentation statements that no other test
// can reach. Each test exists because the corresponding claim was once false.
package repocheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

// TestValidatorHasNoDeadMaps pins BUG-11. Two maps were built and never read,
// which made the cycle check look like a topological sort. Their reappearance
// would mean the two approaches came back.
func TestValidatorHasNoDeadMaps(t *testing.T) {
	src := read(t, "core/spec/l2.go")
	for _, banned := range []string{"indeg := map[string]int{}", "indexOf := map[string]int{}"} {
		if strings.Contains(src, banned) {
			t.Errorf("core/spec/l2.go contains %q again; remove it or use it", banned)
		}
	}
}

// TestCIRunsRaceAndFormat pins BUG-13. The scheduler in F-05 writes to the
// event stream from several goroutines, so the race detector has to be on
// before that code lands, not after.
func TestCIRunsRaceAndFormat(t *testing.T) {
	src := read(t, ".github/workflows/ci.yml")
	for _, want := range []string{"-race", "gofmt"} {
		if !strings.Contains(src, want) {
			t.Errorf("CI no longer runs %q; the gate from BUG-13 was removed", want)
		}
	}
}

// TestDocsDoNotClaimJSONSchema pins BUG-14. L1 is a hand-written walker; a
// document claiming a JSON Schema would send the next implementer looking for
// a file that does not exist.
func TestDocsDoNotClaimJSONSchema(t *testing.T) {
	src := read(t, "docs/features/F-01-spec-and-cli.md")
	if strings.Contains(src, "JSON Schema") {
		t.Error("F-01 claims a JSON Schema; validation is a hand-written walker")
	}
}

// TestEveryDocHasFrontMatter keeps the status contract machine-readable. The
// index is excluded: it describes conventions, it does not have a status.
func TestEveryDocHasFrontMatter(t *testing.T) {
	for _, dir := range []string{"docs/bugs", "docs/features"} {
		entries, err := os.ReadDir(filepath.Join("..", "..", dir))
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || e.Name() == "README.md" {
				continue
			}
			src := read(t, filepath.Join(dir, e.Name()))
			if !strings.HasPrefix(src, "---\n") || !strings.Contains(src, "status:") {
				t.Errorf("%s/%s has no status front matter", dir, e.Name())
			}
		}
	}
}

// TestMergeVetoClaimRemoved pins BUG-25. The F-03 verdict veto is defined
// on a whole intake; a merge never re-runs it, and the F-04 document must
// not promise a check that does not run.
func TestMergeVetoClaimRemoved(t *testing.T) {
	src := read(t, "docs/features/F-04-harness-planning.md")
	for _, claim := range []string{
		"re-runs the F-03 veto",
		"F-03 hard vetoes",
		"F-03 veto rules",
	} {
		if strings.Contains(src, claim) {
			t.Errorf("F-04 still claims %q: no code re-runs the intake-level veto on a merge", claim)
		}
	}
	// The document states what a merge is actually checked for, so a reader
	// can hold the code to that list.
	for _, must := range []string{"duplicate artifact name", "cycle", "R2/R6"} {
		if !strings.Contains(src, must) {
			t.Errorf("F-04 no longer states the merge check %q", must)
		}
	}
}
