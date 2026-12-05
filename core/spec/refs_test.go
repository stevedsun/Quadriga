package spec

import "testing"

func TestParseRef(t *testing.T) {
	valid := []struct {
		in   string
		want Ref
	}{
		{"$inputs.sheet", Ref{Kind: RefInput, Input: "sheet"}},
		{"$nodes.extract.out.rows", Ref{Kind: RefNode, Node: "extract", Out: "rows"}},
		{"$env.HOME", Ref{Kind: RefEnv, Env: "HOME"}},
		{"$env._FOO_2", Ref{Kind: RefEnv, Env: "_FOO_2"}},
	}
	for _, v := range valid {
		got, err := ParseRef(v.in)
		if err != nil {
			t.Errorf("ParseRef(%q) unexpected error: %v", v.in, err)
			continue
		}
		if got != v.want {
			t.Errorf("ParseRef(%q) = %+v, want %+v", v.in, got, v.want)
		}
	}

	invalid := []string{
		"inputs.sheet",         // missing sigil
		"$nodes.extract.rows",  // missing out segment
		"$nodes.extract.out",   // missing artifact name
		"$nodes.9bad.out.rows", // bad node id
		"$env.lowercase",       // env names are upper
		"$env.",                // empty name
		"$foo.bar",             // unknown root
		"$inputs",              // missing id
		"$inputs.a.b",          // extra segment
	}
	for _, in := range invalid {
		if _, err := ParseRef(in); err == nil {
			t.Errorf("ParseRef(%q) unexpectedly succeeded", in)
		}
	}
}

func TestValidID(t *testing.T) {
	valid := []string{"a", "check", "extract-2", "a234567890123456789012345678901234567890123456789012345678901234"}
	for _, id := range valid {
		if !ValidID(id) {
			t.Errorf("ValidID(%q) = false, want true", id)
		}
	}
	invalid := []string{
		"", "1abc", "Aabc", "a b", "a_b", "a.b", "-a", "über",
		"a2345678901234567890123456789012345678901234567890123456789012345", // 65 chars
	}
	for _, id := range invalid {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true, want false", id)
		}
	}
}

func TestPathProblem(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"artifacts/report.md", ""},
		{"./checks/report.py", ""},
		{"artifacts/../secrets.txt", "escape"},
		{"/etc/passwd", "absolute"},
		{`artifacts\report.md`, "separator"},
		{"artifacts//rows.json", "empty-segment"},
	}
	for _, c := range cases {
		if got := pathProblem(c.in); got != c.want {
			t.Errorf("pathProblem(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
