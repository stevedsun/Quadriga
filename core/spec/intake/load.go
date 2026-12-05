package intake

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"

	"gopkg.in/yaml.v3"
)

// Document is a parsed intake file plus the context needed to locate
// validation errors in the source.
type Document struct {
	Path   string
	Digest string // "sha256:<hex>" over the raw file bytes

	Intake *Intake

	// StepLines[i] is the source line of steps[i], 0 when unknown.
	StepLines []int
	// StepKeys[i] holds the raw mapping keys present on steps[i]. It is
	// independent of how the YAML decoder represents empty values, so
	// "field present" checks stay exact.
	StepKeys []map[string]bool
}

// Has reports whether steps[i] carries the raw key.
func (d *Document) Has(i int, key string) bool {
	if i < 0 || i >= len(d.StepKeys) || d.StepKeys[i] == nil {
		return false
	}
	return d.StepKeys[i][key]
}

// StepLine returns the source line of steps[i], or 0.
func (d *Document) StepLine(i int) int {
	if i < 0 || i >= len(d.StepLines) {
		return 0
	}
	return d.StepLines[i]
}

// Digest returns the content digest of raw file bytes. The analysis result
// records this value in its `intake_digest` field, so a verdict always traces
// back to the exact input that produced it (F-02 section 4.8).
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Load reads and parses an intake file. It never fails on document content:
// every content problem is returned as an L1 issue instead. The document is
// nil only when the file cannot be read at all, is not valid YAML, or is not
// a mapping — in that case the caller passes the issues to Validate and gets
// an invalid report.
func Load(path string) (*Document, []Issue) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []Issue{{
			Check: CheckL1, Path: "<file>",
			Message: "cannot read file: " + err.Error(),
		}}
	}
	return Parse(path, data)
}

// Parse parses intake content. See Load for the error contract.
func Parse(path string, data []byte) (*Document, []Issue) {
	doc := &Document{Path: path, Digest: Digest(data)}
	var issues []Issue

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, append(issues, Issue{
			Check:      CheckL1,
			Path:       "<file>",
			Message:    "YAML syntax error: " + err.Error(),
			Suggestion: "check indentation, quotes, and colons; the parser reports the first broken line",
		})
	}
	if len(root.Content) == 0 {
		return nil, append(issues, Issue{
			Check:      CheckL1,
			Path:       "<file>",
			Message:    "empty file",
			Suggestion: "run `quad intake init` to generate a skeleton",
		})
	}
	top := root.Content[0]
	if top.Kind != yaml.MappingNode {
		return nil, append(issues, Issue{
			Check:      CheckL1,
			Path:       "<file>",
			Message:    fmt.Sprintf("expected a YAML mapping at the top level, got %s", nodeKindName(top.Kind)),
			Suggestion: "an intake file starts with `apiVersion`, `kind`, `metadata`, and `steps`",
		})
	}

	// Decode values. Type mismatches (for example `duration: 5` where a
	// string is expected) surface here with their original lines.
	in := &Intake{}
	if err := top.Decode(in); err != nil {
		issues = append(issues, decodeIssuesAtPath("<file>", err)...)
	}
	if in.Steps == nil {
		in.Steps = nil // keep nil so "steps: missing" logic sees absence
	}
	doc.Intake = in

	// Closed field set: unknown keys anywhere in the schema are L1 errors,
	// attributed to their exact path and original line.
	issues = append(issues, checkUnknownKeys(top)...)

	// Per-step decode: type errors inside one step get a steps[i] path.
	if stepsNode := mappingValue(top, "steps"); stepsNode != nil && stepsNode.Kind == yaml.SequenceNode {
		for i, item := range stepsNode.Content {
			var s Step
			if err := item.Decode(&s); err != nil {
				issues = append(issues, decodeIssuesAtPath(fmt.Sprintf("steps[%d]", i), err)...)
				// Keep whatever the whole-document decode managed to fill.
				if i < len(in.Steps) {
					s = in.Steps[i]
				}
			}
			doc.StepLines = append(doc.StepLines, item.Line)
			doc.StepKeys = append(doc.StepKeys, mappingKeySet(item))
			for len(in.Steps) <= i {
				in.Steps = append(in.Steps, Step{})
			}
			in.Steps[i] = s
		}
	}
	if in.Steps == nil {
		in.Steps = []Step{}
	}

	return doc, issues
}

// The known keys of every mapping type in the intake schema. The field set is
// closed (F-02 failure mode "over-modeling"): a new field must prove which
// decision it affects.
var (
	knownTopKeys = map[string]bool{
		"apiVersion": true, "kind": true, "metadata": true,
		"context": true, "inputs": true, "steps": true,
	}
	knownMetadataKeys = map[string]bool{"name": true, "owner": true, "version": true}
	knownContextKeys  = map[string]bool{"domain": true, "constraints": true, "known_failures": true}
	knownStepKeys     = map[string]bool{
		"id": true, "title": true, "actor": true, "action": true,
		"in": true, "out": true, "verify": true, "human_check": true,
		"permissions": true, "tools": true, "context_cost": true,
		"duration": true, "notes": true,
	}
	knownArtifactKeys = map[string]bool{
		"name": true, "type": true, "format": true, "schema": true, "required": true,
	}
	knownVerifyKeys = map[string]bool{"kind": true, "ref": true}
)

// checkUnknownKeys walks the raw node tree and reports every key that is not
// part of the closed schema, with its original path and line.
func checkUnknownKeys(top *yaml.Node) []Issue {
	var issues []Issue
	w := keyWalker{issues: &issues}

	w.mapping("", top, knownTopKeys, func(key, path string, val *yaml.Node) {
		switch key {
		case "metadata":
			w.mapping("metadata", val, knownMetadataKeys, nil)
		case "context":
			w.mapping("context", val, knownContextKeys, nil)
		case "steps":
			if val == nil || val.Kind != yaml.SequenceNode {
				return
			}
			for i, item := range val.Content {
				stepPath := fmt.Sprintf("steps[%d]", i)
				w.mapping(stepPath, item, knownStepKeys, func(key, path string, val *yaml.Node) {
					switch key {
					case "in", "out":
						w.decls(path+"."+key, val)
					case "verify":
						w.mapping(path+".verify", val, knownVerifyKeys, nil)
					}
				})
			}
		case "inputs":
			w.decls("inputs", val)
		}
	})
	return issues
}

// keyWalker reports unknown mapping keys against a closed key set.
type keyWalker struct{ issues *[]Issue }

// mapping checks one mapping node. nested, when set, receives every known
// key with its value node and the mapping's own path.
func (w keyWalker) mapping(path string, n *yaml.Node, keys map[string]bool, nested func(key, path string, val *yaml.Node)) {
	if n == nil || n.Kind != yaml.MappingNode {
		return
	}
	for _, kv := range mappingPairs(n) {
		if !keys[kv.key] {
			fieldPath := fmt.Sprintf("%s.%s", path, kv.key)
			if path == "" {
				fieldPath = kv.key
			}
			*w.issues = append(*w.issues, Issue{
				Check:      CheckL1,
				Path:       fieldPath,
				Line:       kv.line,
				Message:    fmt.Sprintf("unknown field %q (the intake field set is closed)", kv.key),
				Suggestion: "remove it, or propose the field together with the decision it affects",
			})
			continue
		}
		if nested != nil {
			nested(kv.key, path, mappingValue(n, kv.key))
		}
	}
}

// decls checks a sequence of artifact declarations.
func (w keyWalker) decls(path string, n *yaml.Node) {
	if n == nil || n.Kind != yaml.SequenceNode {
		return
	}
	for i, item := range n.Content {
		w.mapping(fmt.Sprintf("%s[%d]", path, i), item, knownArtifactKeys, nil)
	}
}

// decodeIssuesAtPath converts a decode error into L1 issues under path.
func decodeIssuesAtPath(path string, err error) []Issue {
	var te *yaml.TypeError
	if !errors.As(err, &te) {
		return []Issue{{
			Check:      CheckL1,
			Path:       path,
			Message:    "cannot decode: " + err.Error(),
			Suggestion: "compare the file structure with the annotated skeleton from `quad intake init`",
		}}
	}
	out := make([]Issue, 0, len(te.Errors))
	for _, msg := range te.Errors {
		out = append(out, Issue{
			Check:      CheckL1,
			Path:       path,
			Line:       leadingLine(msg),
			Message:    msg,
			Suggestion: "the field value does not match the intake schema type",
		})
	}
	return out
}

// lineRe extracts a leading line number from a yaml.v3 error message.
var lineRe = regexp.MustCompile(`line (\d+):`)

// leadingLine extracts a "line N:" prefix, returning 0 when absent.
func leadingLine(msg string) int {
	if m := lineRe.FindStringSubmatch(msg); m != nil {
		var n int
		fmt.Sscanf(m[1], "%d", &n)
		return n
	}
	return 0
}

// mappingPairs iterates the key/value pairs of a mapping node.
func mappingPairs(n *yaml.Node) []struct {
	key  string
	line int
} {
	var out []struct {
		key  string
		line int
	}
	if n == nil || n.Kind != yaml.MappingNode {
		return out
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, struct {
			key  string
			line int
		}{n.Content[i].Value, n.Content[i].Line})
	}
	return out
}

// mappingValue returns the value node of a key in a mapping node.
func mappingValue(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// mappingKeySet collects the keys of a mapping node.
func mappingKeySet(n *yaml.Node) map[string]bool {
	set := map[string]bool{}
	for _, kv := range mappingPairs(n) {
		set[kv.key] = true
	}
	return set
}

func nodeKindName(k yaml.Kind) string {
	switch k {
	case yaml.SequenceNode:
		return "a sequence"
	case yaml.ScalarNode:
		return "a scalar"
	case yaml.AliasNode:
		return "an alias"
	}
	return "a document"
}
