package intake

import (
	"fmt"
	"sort"
	"strings"
)

// Edge is one data dependency between two steps, or from a global input to a
// step. From is "" when the source is a global input.
//
// Intake has no explicit edge syntax: an `in` entry defines a dependency edge
// by name matching (F-02 field reference: "in ... defines dependency edges").
// A step input resolves to the unique `out` artifact (or global input) that
// carries the same name.
type Edge struct {
	From     string // producer step id, "" for a global input
	To       string // consumer step id
	Artifact string // artifact name flowing over the edge
}

// FromGlobal reports whether the edge starts at a global input.
func (e Edge) FromGlobal() bool { return e.From == "" }

// String renders the edge for the tree view: "s1.rows -> s2".
func (e Edge) String() string {
	return fmt.Sprintf("%s -> %s", e.Source(), e.To)
}

// Source renders the edge origin: "inputs.sheet" or "s1.rows".
func (e Edge) Source() string {
	if e.FromGlobal() {
		return "inputs." + e.Artifact
	}
	return e.From + "." + e.Artifact
}

// artifactIndex indexes an intake for name resolution. It answers: which step
// (or global input) produces the artifact with this name?
type artifactIndex struct {
	global   map[string]bool  // global input names
	producer map[string][]int // artifact name -> step indexes
	consumer map[string][]int // artifact name -> step indexes consuming it
}

func buildArtifactIndex(in *Intake) *artifactIndex {
	idx := &artifactIndex{
		global:   map[string]bool{},
		producer: map[string][]int{},
		consumer: map[string][]int{},
	}
	for _, g := range in.Inputs {
		idx.global[g.Name] = true
	}
	for i, s := range in.Steps {
		for _, o := range s.Out {
			idx.producer[o.Name] = append(idx.producer[o.Name], i)
		}
		for _, t := range s.In {
			idx.consumer[t.Name] = append(idx.consumer[t.Name], i)
		}
	}
	return idx
}

// resolve returns the resolved source of one input name:
//
//	producer step index, or -1 for a global input, or -2 when unresolvable.
func (idx *artifactIndex) resolve(name string) (int, bool) {
	producers, hasOut := idx.producer[name]
	_, hasIn := idx.global[name]
	switch {
	case hasOut && hasIn:
		return -2, false // ambiguous: global input and step out share the name
	case len(producers) > 1:
		return -2, false // ambiguous: two steps produce the same name
	case len(producers) == 1:
		return producers[0], true
	case hasIn:
		return -1, true // global input
	}
	return -2, false
}

// Edges lists the dependency edges of an intake in document order. Inputs
// that do not resolve are skipped; validation reports them separately.
func Edges(in *Intake) []Edge {
	idx := buildArtifactIndex(in)
	var out []Edge
	for _, s := range in.Steps {
		for _, t := range s.In {
			p, ok := idx.resolve(t.Name)
			if !ok {
				continue
			}
			from := ""
			if p >= 0 {
				from = in.Steps[p].ID
			}
			out = append(out, Edge{From: from, To: s.ID, Artifact: t.Name})
		}
	}
	return out
}

// Cycle returns one dependency cycle as a node-id path, or nil when the
// graph is acyclic. The path closes on itself: a -> b -> a.
func Cycle(in *Intake) []string {
	adj := map[string][]string{}
	seen := map[string]bool{}
	for _, s := range in.Steps {
		seen[s.ID] = true
	}
	for _, e := range Edges(in) {
		if e.FromGlobal() {
			continue
		}
		adj[e.From] = append(adj[e.From], e.To)
	}

	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := map[string]int{}
	var stack []string
	var cycle []string

	var visit func(id string) bool
	visit = func(id string) bool {
		color[id] = gray
		stack = append(stack, id)
		for _, next := range adj[id] {
			switch color[next] {
			case gray:
				// Found a cycle: slice the stack from the first occurrence
				// of next, then close it.
				for i, n := range stack {
					if n == next {
						cycle = append(append([]string{}, stack[i:]...), next)
						return true
					}
				}
			case white:
				if visit(next) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[id] = black
		return false
	}

	for _, s := range in.Steps {
		if color[s.ID] == white && visit(s.ID) {
			return cycle
		}
	}
	return nil
}

// Needs lists the sources a step consumes, in document order, as rendered
// strings ("inputs.sheet", "s1.rows"). Used by the show --tree output.
func Needs(in *Intake, stepID string) []string {
	var out []string
	for _, e := range Edges(in) {
		if e.To == stepID {
			out = append(out, e.Source())
		}
	}
	sort.Strings(out)
	return out
}

// Consumers lists the step ids that consume the artifact produced by stepID
// with the given name.
func Consumers(in *Intake, stepID, artifact string) []string {
	var out []string
	for _, e := range Edges(in) {
		if e.From == stepID && e.Artifact == artifact {
			out = append(out, e.To)
		}
	}
	sort.Strings(out)
	return out
}

// formatIDList renders a sorted, comma-joined id list.
func formatIDList(ids []string) string {
	sort.Strings(ids)
	return strings.Join(ids, ",")
}
