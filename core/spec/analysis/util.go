package analysis

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/stevedsun/quadriga/core/spec/intake"
)

// parseCost reads a context_cost value ("12k", "1.5k", "40000", "2m").
// A missing or malformed value is 0: the analyzer does not guess, and the
// evidence says what was declared.
func parseCost(s string) float64 {
	if s == "" {
		return 0
	}
	mult := 1.0
	body := s
	switch body[len(body)-1] {
	case 'k', 'K':
		mult, body = 1_000, body[:len(body)-1]
	case 'm', 'M':
		mult, body = 1_000_000, body[:len(body)-1]
	}
	v, err := strconv.ParseFloat(body, 64)
	if err != nil {
		return 0
	}
	return v * mult
}

// tokens renders a token count compactly: "140k", "1.2m", "400".
func tokens(v float64) string {
	switch {
	case v >= 1_000_000:
		return trimFloat(strconv.FormatFloat(v/1_000_000, 'f', 1, 64)) + "m"
	case v >= 1_000:
		return trimFloat(strconv.FormatFloat(v/1_000, 'f', 1, 64)) + "k"
	default:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
}

// ParseCost is the exported form of parseCost, for the planning stage (F-04),
// which derives the budget floor from the same context_cost values the
// analyzer scored. One reading rule, shared, so the two stages cannot
// disagree about what "12k" means.
func ParseCost(s string) float64 { return parseCost(s) }

func trimFloat(s string) string {
	return strings.TrimSuffix(strings.TrimSuffix(s, "0"), ".")
}

// formatSeconds renders a parallelism estimate in Go duration form.
func formatSeconds(sec float64) string {
	d := time.Duration(sec * float64(time.Second))
	return d.String()
}

// stepEdges lists the dependency edges between steps, skipping global-input
// edges: a global input is not a handoff between agents.
func stepEdges(in *intake.Intake) []intake.Edge {
	var out []intake.Edge
	for _, e := range intake.Edges(in) {
		if !e.FromGlobal() {
			out = append(out, e)
		}
	}
	return out
}

// indexOf finds a step's index by id, or -1.
func indexOf(in *intake.Intake, id string) int {
	for i, s := range in.Steps {
		if s.ID == id {
			return i
		}
	}
	return -1
}

// outDecl finds the artifact declaration a step produces under a name.
func outDecl(in *intake.Intake, stepID, artifact string) *intake.ArtifactDecl {
	for i, s := range in.Steps {
		if s.ID != stepID {
			continue
		}
		for j := range in.Steps[i].Out {
			if in.Steps[i].Out[j].Name == artifact {
				return &in.Steps[i].Out[j]
			}
		}
	}
	return nil
}

// longestPath computes the critical path over the dependency DAG, weighting
// each step with weight(i). The caller guarantees the graph is acyclic.
func longestPath(in *intake.Intake, weight func(int) float64) float64 {
	succ := map[int][]int{}
	for _, e := range stepEdges(in) {
		from, to := indexOf(in, e.From), indexOf(in, e.To)
		if from < 0 || to < 0 {
			continue
		}
		succ[from] = appendUnique(succ[from], to)
	}
	memo := map[int]float64{}
	var longest func(i int) float64
	longest = func(i int) float64 {
		if v, ok := memo[i]; ok {
			return v
		}
		var best float64
		for _, j := range succ[i] {
			if v := weight(j) + longest(j); v > best {
				best = v
			}
		}
		memo[i] = best
		return best
	}
	var crit float64
	for i := range in.Steps {
		if v := weight(i) + longest(i); v > crit {
			crit = v
		}
	}
	return crit
}

// Set helpers. Sets are small; sorted rendering keeps the evidence stable.

func setOf(items []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range items {
		m[s] = true
	}
	return m
}

func sameSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func disjoint(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return false
		}
	}
	return true
}

// disjointNonEmpty: both sets non-empty and sharing nothing.
func disjointNonEmpty(a, b map[string]bool) bool {
	return len(a) > 0 && len(b) > 0 && disjoint(a, b)
}

// superset reports whether a contains every key of b.
func superset(a, b map[string]bool) bool {
	for k := range b {
		if !a[k] {
			return false
		}
	}
	return true
}

func setStr(m map[string]bool) string {
	if len(m) == 0 {
		return "none"
	}
	items := make([]string, 0, len(m))
	for k := range m {
		items = append(items, k)
	}
	sort.Strings(items)
	return "{" + strings.Join(items, ", ") + "}"
}

func join(items []string) string {
	return strings.Join(items, ", ")
}

func appendUnique(list []int, v int) []int {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}
