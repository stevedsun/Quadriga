package spec

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// position is a source location inside the spec file. Lines and columns are
// 1-based, matching the yaml.v3 node coordinates.
type position struct {
	Line int
	Col  int
}

// positions maps a field path to the position of its value node. L2 semantic
// errors use it to point at the exact line that introduced the bad value.
type positions map[string]position

// at returns the recorded position of a field path, or the document start
// when the path was never recorded (which happens only for absent fields).
func (p positions) at(field string) position {
	if v, ok := p[field]; ok {
		return v
	}
	if v, ok := p[""]; ok {
		return v
	}
	return position{Line: 1, Col: 1}
}

type loader struct {
	file  string
	diags []Diagnostic
	pos   positions
	wf    *Workflow
	root  *yaml.Node
}

var yamlLineRe = regexp.MustCompile(`line (\d+)`)

// Load parses and validates a spec file. It runs L1 (syntax) and L2
// (semantics) and returns the workflow plus all diagnostics. If any diagnostic
// is an error, the returned workflow must not be used for scheduling.
//
// When L1 finds errors, L2 does not run (a document whose shape is broken
// cannot be reasoned about semantically) and Load says so with one
// L2.skipped info diagnostic, so the user knows more findings are waiting.
//
// Load is a pure function of (file, src): it reads no environment state, so
// the same file validates identically on every platform.
func Load(file string, src []byte) (*Workflow, []Diagnostic) {
	l := &loader{
		file: file,
		pos:  positions{"": position{Line: 1, Col: 1}},
		wf:   &Workflow{},
	}
	l.parse(src)
	if l.root != nil {
		l.walkDocument()
		if !HasErrors(l.diags) {
			l.validateSemantic()
		} else {
			l.info("L2.skipped", nil, "",
				"semantic checks did not run because L1 found errors; fix the syntax problems and validate again")
		}
	}
	sortDiagnostics(l.diags)
	if HasErrors(l.diags) {
		return nil, l.diags
	}
	return l.wf, l.diags
}

// parse turns bytes into a yaml.Node tree, rejecting files that are not a
// single YAML document.
func (l *loader) parse(src []byte) {
	dec := yaml.NewDecoder(strings.NewReader(string(src)))
	var doc yaml.Node
	if err := dec.Decode(&doc); err == io.EOF {
		l.err("L1.document.empty", nil, "", "the spec file is empty")
		return
	} else if err != nil {
		line, col := 1, 1
		if m := yamlLineRe.FindStringSubmatch(err.Error()); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		l.diags = append(l.diags, Diagnostic{
			Level:   LevelError,
			Code:    "L1.document.syntax",
			Message: "not valid YAML: " + err.Error(),
			Field:   "",
			File:    l.file,
			Line:    line,
			Col:     col,
		})
		return
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		l.err("L1.document.multi", nil, "", "the spec file must contain exactly one YAML document")
		return
	}
	l.root = &doc
}

// err records an error diagnostic. A nil node anchors the error at the
// document start, which happens only for errors about the file as a whole.
func (l *loader) err(code string, n *yaml.Node, field, format string, args ...any) {
	p := position{Line: 1, Col: 1}
	if n != nil {
		p = position{Line: n.Line, Col: n.Column}
	}
	l.diags = append(l.diags, Diagnostic{
		Level:   LevelError,
		Code:    code,
		Message: fmt.Sprintf(format, args...),
		Field:   field,
		File:    l.file,
		Line:    p.Line,
		Col:     p.Col,
	})
}

// info records an informational note. Info is not a validity signal: it is
// never promoted by --strict and counted by neither errors nor warnings.
func (l *loader) info(code string, n *yaml.Node, field, format string, args ...any) {
	p := position{Line: 1, Col: 1}
	if n != nil {
		p = position{Line: n.Line, Col: n.Column}
	}
	l.diags = append(l.diags, Diagnostic{
		Level:   LevelInfo,
		Code:    code,
		Message: fmt.Sprintf(format, args...),
		Field:   field,
		File:    l.file,
		Line:    p.Line,
		Col:     p.Col,
	})
}

// record stores the position of a field's value node.
func (l *loader) record(field string, n *yaml.Node) {
	if field != "" {
		l.pos[field] = position{Line: n.Line, Col: n.Column}
	}
}

// alias checks that a node is not an alias. Anchors and aliases break the
// one-location-per-value rule that diagnostics depend on, so specs reject them.
func (l *loader) alias(n *yaml.Node, field string) bool {
	if n.Kind == yaml.AliasNode {
		l.err("L1.field.alias", n, field, "anchors and aliases are not allowed in specs")
		return true
	}
	return false
}

// mapping validates that a node is a mapping and iterates its key/value pairs
// through visit. It rejects duplicate keys and unknown keys when knownKeys is
// non-nil. It returns false if the node is not a mapping.
func (l *loader) mapping(field string, n *yaml.Node, knownKeys []string, visit func(key string, kn, vn *yaml.Node)) bool {
	if l.alias(n, field) {
		return false
	}
	if n.Kind != yaml.MappingNode {
		l.err("L1.field.type", n, field, "expected a mapping, got %s", nodeKindName(n))
		return false
	}
	known := make(map[string]bool, len(knownKeys))
	for _, k := range knownKeys {
		known[k] = true
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		kn, vn := n.Content[i], n.Content[i+1]
		key := kn.Value
		if seen[key] {
			// FieldPath joins the key so the diagnostic names the duplicated
			// field itself; at the top level (empty parent) the key alone is
			// the path, matching the unknown-field error above.
			l.err("L1.field.duplicate-key", kn, FieldPath(field, key), "duplicate key %q in mapping", key)
			continue
		}
		seen[key] = true
		if len(knownKeys) > 0 && !known[key] {
			l.err("L1.field.unknown", kn, FieldPath(field, key), "unknown field %q", key)
			continue
		}
		visit(key, kn, vn)
	}
	return true
}

// sequence validates that a node is a sequence and iterates its items.
func (l *loader) sequence(field string, n *yaml.Node, visit func(i int, item *yaml.Node)) bool {
	if l.alias(n, field) {
		return false
	}
	if n.Kind != yaml.SequenceNode {
		l.err("L1.field.type", n, field, "expected a list, got %s", nodeKindName(n))
		return false
	}
	for i, item := range n.Content {
		visit(i, item)
	}
	return true
}

// str extracts a string scalar. It returns false after recording a diagnostic
// when the node is not a string.
func (l *loader) str(field string, n *yaml.Node) (string, bool) {
	if l.alias(n, field) {
		return "", false
	}
	if n.Kind != yaml.ScalarNode || n.Tag != "!!str" {
		l.err("L1.field.type", n, field, "expected a string, got %s", nodeKindName(n))
		return "", false
	}
	l.record(field, n)
	return n.Value, true
}

// int extracts an integer scalar.
func (l *loader) int(field string, n *yaml.Node) (int, bool) {
	if l.alias(n, field) {
		return 0, false
	}
	if n.Kind != yaml.ScalarNode || n.Tag != "!!int" {
		l.err("L1.field.type", n, field, "expected an integer, got %s", nodeKindName(n))
		return 0, false
	}
	v, err := strconv.Atoi(n.Value)
	if err != nil {
		l.err("L1.field.type", n, field, "invalid integer %q", n.Value)
		return 0, false
	}
	l.record(field, n)
	return v, true
}

// boolean extracts a boolean scalar. YAML 1.2 core-schema booleans are
// accepted in any capitalization (true/True/TRUE, false/False/FALSE); the
// value is decoded through the same resolver that assigned the !!bool tag, so
// the tag and the decoded value cannot disagree. yes/no/1/0 stay strings or
// integers and are rejected here with a type error.
func (l *loader) boolean(field string, n *yaml.Node) (bool, bool) {
	if l.alias(n, field) {
		return false, false
	}
	if n.Kind != yaml.ScalarNode || n.Tag != "!!bool" {
		l.err("L1.field.type", n, field, "expected a boolean (true/false), got %s", nodeKindName(n))
		return false, false
	}
	var v bool
	if err := n.Decode(&v); err != nil {
		l.err("L1.field.type", n, field, "invalid boolean %q", n.Value)
		return false, false
	}
	l.record(field, n)
	return v, true
}

// duration extracts a duration string such as "30s" or "20m".
func (l *loader) duration(field string, n *yaml.Node) (time.Duration, bool) {
	s, ok := l.str(field, n)
	if !ok {
		return 0, false
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		l.err("L1.field.duration", n, field, "invalid duration %q (use units like 30s, 20m, 1h30m)", s)
		return 0, false
	}
	return d, true
}

// idPattern validates a name against the shared id grammar and records its
// position. Used for node ids, agent ids, input ids, and artifact names.
func (l *loader) idPattern(field string, n *yaml.Node) (string, bool) {
	s, ok := l.str(field, n)
	if !ok {
		return "", false
	}
	if !ValidID(s) {
		l.err("L1.field.pattern", n, field, "invalid id %q: must match %s", s, IDPattern)
		return "", false
	}
	return s, true
}

// strList extracts a list of strings.
func (l *loader) strList(field string, n *yaml.Node) ([]string, bool) {
	var out []string
	ok := l.sequence(field, n, func(i int, item *yaml.Node) {
		itemField := fmt.Sprintf("%s[%d]", field, i)
		s, sok := l.str(itemField, item)
		if sok {
			out = append(out, s)
		}
	})
	return out, ok
}

// strMap extracts a mapping of string keys to string values.
func (l *loader) strMap(field string, n *yaml.Node) map[string]string {
	out := map[string]string{}
	if l.alias(n, field) {
		return out
	}
	if n.Kind != yaml.MappingNode {
		if n.Kind != yaml.ScalarNode || n.Tag != "!!null" {
			l.err("L1.field.type", n, field, "expected a mapping, got %s", nodeKindName(n))
		}
		return out
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		kn, vn := n.Content[i], n.Content[i+1]
		if seen[kn.Value] {
			l.err("L1.field.duplicate-key", kn, FieldPath(field, kn.Value), "duplicate key %q in mapping", kn.Value)
			continue
		}
		seen[kn.Value] = true
		v, ok := l.str(FieldPath(field, kn.Value), vn)
		if ok {
			out[kn.Value] = v
		}
	}
	return out
}

// refMap extracts a mapping of argument names to reference strings, as used by
// a node's `in`. Unlike strMap it validates the keys: an `in` key that does not
// match IDPattern (a dotted name would make every diagnostic field path under
// it ambiguous) is rejected on the key's own line, and duplicate keys are
// rejected the same way.
func (l *loader) refMap(field string, n *yaml.Node) map[string]string {
	out := map[string]string{}
	if l.alias(n, field) {
		return out
	}
	if n.Kind != yaml.MappingNode {
		if n.Kind != yaml.ScalarNode || n.Tag != "!!null" {
			l.err("L1.field.type", n, field, "expected a mapping, got %s", nodeKindName(n))
		}
		return out
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		kn, vn := n.Content[i], n.Content[i+1]
		key := kn.Value
		keyField := FieldPath(field, key)
		if seen[key] {
			l.err("L1.field.duplicate-key", kn, keyField, "duplicate key %q in mapping", key)
			continue
		}
		seen[key] = true
		if !ValidID(key) {
			l.err("L1.field.pattern", kn, keyField, "invalid argument name %q: must match %s", key, IDPattern)
			continue
		}
		v, ok := l.str(keyField, vn)
		if ok {
			out[key] = v
		}
	}
	return out
}

// nodeKindName describes a yaml node kind in error messages.
func nodeKindName(n *yaml.Node) string {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!null" {
			return "null"
		}
		return fmt.Sprintf("a %s value", strings.TrimPrefix(n.Tag, "!!"))
	case yaml.MappingNode:
		return "a mapping"
	case yaml.SequenceNode:
		return "a list"
	case yaml.AliasNode:
		return "an alias"
	case yaml.DocumentNode:
		return "a document"
	default:
		return "an unknown node"
	}
}

// ValidID reports whether s matches the shared id grammar.
func ValidID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	if s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}
