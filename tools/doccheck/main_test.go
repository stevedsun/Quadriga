package main

import "testing"

const sample = `---
id: F-99
kind: feature
status: implemented
depends_on: [F-01]
milestone: v9
---
# F-99 Sample

## 6. Acceptance criteria

- [x] A checked item with a command <!-- verify: go test ./x -run TestA -->
- [ ] An unchecked item with no command
- [x] A manual item <!-- verify: none -->
`

func TestParseDoc(t *testing.T) {
	d, err := parseDoc("docs/features/F-99-sample.md", "feature", []byte(sample))
	if err != nil {
		t.Fatalf("parseDoc: %v", err)
	}
	if d.Meta.ID != "F-99" || d.Meta.Status != "implemented" || d.Meta.Milestone != "v9" {
		t.Fatalf("front matter = %+v", d.Meta)
	}
	if len(d.Meta.DependsOn) != 1 || d.Meta.DependsOn[0] != "F-01" {
		t.Fatalf("depends_on = %v", d.Meta.DependsOn)
	}
	if len(d.Criteria) != 3 {
		t.Fatalf("got %d criteria, want 3", len(d.Criteria))
	}
	want := []struct {
		checked bool
		verify  string
	}{
		{true, "go test ./x -run TestA"},
		{false, ""},
		{true, "none"},
	}
	for i, w := range want {
		c := d.Criteria[i]
		if c.Checked != w.checked || c.Verify != w.verify {
			t.Errorf("criterion %d = checked:%v verify:%q, want checked:%v verify:%q",
				i, c.Checked, c.Verify, w.checked, w.verify)
		}
	}
	// Line numbers must point at the file, not at the body.
	if d.Criteria[0].Line != 12 {
		t.Errorf("first criterion line = %d, want 12", d.Criteria[0].Line)
	}
}

func TestParseDocRejectsMissingFrontMatter(t *testing.T) {
	if _, err := parseDoc("docs/bugs/BUG-99-x.md", "bug", []byte("# no front matter\n")); err == nil {
		t.Fatal("expected an error for a document without front matter")
	}
}

func TestParseDocRejectsMismatchedKind(t *testing.T) {
	src := `---
id: BUG-99
kind: feature
status: open
---
# BUG-99
`
	d, err := parseDoc("docs/bugs/BUG-99-x.md", "bug", []byte(src))
	if err != nil {
		t.Fatalf("parseDoc: %v", err)
	}
	if len(d.Errors) == 0 {
		t.Fatal("expected an error for a kind that does not match the directory")
	}
}

func TestParseDocRejectsIDFileNameMismatch(t *testing.T) {
	src := `---
id: BUG-01
kind: bug
status: open
---
# BUG-01
`
	d, err := parseDoc("docs/bugs/BUG-02-other.md", "bug", []byte(src))
	if err != nil {
		t.Fatalf("parseDoc: %v", err)
	}
	if len(d.Errors) == 0 {
		t.Fatal("expected an error for an id that does not match the file name")
	}
}

// CRLF checkouts must parse identically; the repository enforces LF but an
// editor on Windows can reintroduce CRLF without the file looking different.
func TestParseDocAcceptsCRLF(t *testing.T) {
	crlf := []byte("---\r\nid: BUG-99\r\nkind: bug\r\nstatus: open\r\n---\r\n# BUG-99\r\n")
	d, err := parseDoc("docs/bugs/BUG-99-x.md", "bug", crlf)
	if err != nil {
		t.Fatalf("parseDoc with CRLF: %v", err)
	}
	if d.Meta.ID != "BUG-99" || d.Meta.Status != "open" {
		t.Fatalf("front matter = %+v", d.Meta)
	}
}

// TestSelectDocsValidatesBeforeFiltering pins the --only bug: filtering the
// list first made every referenced feature look missing, because the feature
// document was dropped before the cross-reference check ran.
func TestSelectDocsValidatesBeforeFiltering(t *testing.T) {
	docs := []doc{
		{Meta: meta{ID: "F-01", Kind: "feature", Status: "draft"}},
		{Meta: meta{ID: "BUG-99", Kind: "bug", Status: "open", Feature: "F-01"}},
	}
	got := selectDocs(docs, "BUG-99")
	if len(got) != 1 || got[0].Meta.ID != "BUG-99" {
		t.Fatalf("selectDocs returned %d documents", len(got))
	}
	if len(got[0].Errors) != 0 {
		t.Fatalf("a real reference was reported missing: %v", got[0].Errors)
	}

	docs[1].Meta.Feature = "F-99"
	got = selectDocs(docs, "BUG-99")
	if len(got) != 1 || len(got[0].Errors) == 0 {
		t.Fatal("a dangling feature reference must still be reported when filtering")
	}
}
