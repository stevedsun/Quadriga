package spec

import (
	"fmt"
	"regexp"
	"strings"
)

// RefKind classifies a reference by its root sigil.
type RefKind string

const (
	RefInput RefKind = "input" // $inputs.<id>
	RefNode  RefKind = "node"  // $nodes.<id>.out.<name>
	RefEnv   RefKind = "env"   // $env.<NAME>
)

// Ref is a parsed reference from a node's `in` mapping.
type Ref struct {
	Kind  RefKind
	Input string // for RefInput
	Node  string // for RefNode
	Out   string // for RefNode
	Env   string // for RefEnv
}

// EnvNamePattern is the grammar for environment variable names in refs and in
// the policies.env allowlist.
const EnvNamePattern = `[A-Z_][A-Z0-9_]*`

var envNameRe = regexp.MustCompile(`^` + EnvNamePattern + `$`)

// ValidEnvName reports whether s is a legal environment variable name.
func ValidEnvName(s string) bool {
	return envNameRe.MatchString(s)
}

// ParseRef parses one reference string. The three legal forms are:
//
//	$inputs.sheet
//	$nodes.extract.out.rows
//	$env.FOO
//
// Any other form is a syntax error. Names must not contain dots, so the form
// is unambiguous.
func ParseRef(s string) (Ref, error) {
	if !strings.HasPrefix(s, "$") {
		return Ref{}, fmt.Errorf("references must start with '$' (try $inputs.x, $nodes.x.out.y, or $env.NAME)")
	}
	parts := strings.Split(strings.TrimPrefix(s, "$"), ".")
	switch parts[0] {
	case "inputs":
		if len(parts) != 2 || !ValidID(parts[1]) {
			return Ref{}, fmt.Errorf("$inputs takes one id: $inputs.<id>")
		}
		return Ref{Kind: RefInput, Input: parts[1]}, nil
	case "nodes":
		if len(parts) != 4 || parts[2] != "out" || !ValidID(parts[1]) || !ValidID(parts[3]) {
			return Ref{}, fmt.Errorf("$nodes takes the form $nodes.<node-id>.out.<artifact>")
		}
		return Ref{Kind: RefNode, Node: parts[1], Out: parts[3]}, nil
	case "env":
		if len(parts) != 2 || !ValidEnvName(parts[1]) {
			return Ref{}, fmt.Errorf("$env takes one variable name: $env.<NAME> (A-Z, 0-9, _)")
		}
		return Ref{Kind: RefEnv, Env: parts[1]}, nil
	default:
		return Ref{}, fmt.Errorf("unknown reference root %q (use $inputs, $nodes, or $env)", parts[0])
	}
}
