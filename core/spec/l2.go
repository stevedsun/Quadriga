package spec

import (
	"fmt"
	"path"
	"sort"
	"strings"
)

// validateSemantic runs L2 checks over the decoded workflow: reference
// resolution, graph acyclicity, id uniqueness, path legality, budget sanity.
// L2 is still a pure function of the file, so it runs in CI alongside L1.
//
// It runs only when L1 produced no errors; an L1-broken document cannot be
// reasoned about semantically.
func (l *loader) validateSemantic() {
	l.checkGraphNotEmpty()
	l.checkUniqueIDs()
	l.checkAgentRefs()
	l.checkAgentAdapters()
	l.checkNeedsAndDAG()
	l.checkReferences()
	l.checkOutputs()
	l.checkArtifactPaths()
	l.checkBudget()
	l.checkRanges()
	l.checkEnvAllowlist()
}

// checkGraphNotEmpty rejects an empty graph. A workflow that does nothing is
// almost certainly an editing mistake, not an intent.
func (l *loader) checkGraphNotEmpty() {
	if len(l.wf.Graph) == 0 {
		l.ferr("L2.graph.empty", "graph", "the graph must declare at least one node")
	}
}

// ferr records an error at the recorded position of a field path.
func (l *loader) ferr(code, field, format string, args ...any) {
	p := l.pos.at(field)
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

// fwarn records a warning at the recorded position of a field path.
func (l *loader) fwarn(code, field, format string, args ...any) {
	p := l.pos.at(field)
	l.diags = append(l.diags, Diagnostic{
		Level:   LevelWarning,
		Code:    code,
		Message: fmt.Sprintf(format, args...),
		Field:   field,
		File:    l.file,
		Line:    p.Line,
		Col:     p.Col,
	})
}

func (l *loader) checkUniqueIDs() {
	seenNodes := map[string]int{}
	for i, n := range l.wf.Graph {
		field := fmt.Sprintf("graph[%d].id", i)
		if n.ID == "" {
			continue
		}
		if first, dup := seenNodes[n.ID]; dup {
			l.ferr("L2.node.duplicate-id", field,
				"node id %q is already used by graph[%d]; ids must be globally unique", n.ID, first)
			continue
		}
		seenNodes[n.ID] = i
	}
	seenAgents := map[string]int{}
	for i, a := range l.wf.Agents {
		field := fmt.Sprintf("agents[%d].id", i)
		if a.ID == "" {
			continue
		}
		if first, dup := seenAgents[a.ID]; dup {
			l.ferr("L2.agent.duplicate-id", field,
				"agent id %q is already used by agents[%d]", a.ID, first)
			continue
		}
		seenAgents[a.ID] = i
	}
	seenInputs := map[string]int{}
	for i, in := range l.wf.Inputs {
		field := fmt.Sprintf("inputs[%d].id", i)
		if in.ID == "" {
			continue
		}
		if first, dup := seenInputs[in.ID]; dup {
			l.ferr("L2.input.duplicate-id", field,
				"input id %q is already used by inputs[%d]", in.ID, first)
			continue
		}
		seenInputs[in.ID] = i
	}
}

func (l *loader) checkAgentRefs() {
	known := map[string]bool{}
	for _, a := range l.wf.Agents {
		known[a.ID] = true
	}
	if len(l.wf.Agents) == 0 {
		// Declaring an agent is how a node says what runs it. An empty agents
		// list with a non-empty graph means every node is broken; say so once
		// instead of per node.
		if len(l.wf.Graph) > 0 {
			l.ferr("L2.agent.empty", "agents",
				"the graph has %d nodes but no agents are declared", len(l.wf.Graph))
		}
		return
	}
	for i, n := range l.wf.Graph {
		if n.Agent != "" && !known[n.Agent] {
			l.ferr("L2.node.agent-unknown", fmt.Sprintf("graph[%d].agent", i),
				"node %q references unknown agent %q", n.ID, n.Agent)
		}
	}
}

// checkAgentAdapters requires every declared agent to name an adapter. F-07
// defines an agent as a (model, harness) pair and the adapter is how the
// harness is reached; without one the agent cannot be dispatched, and the
// failure would otherwise surface only at the first dispatch, after a run has
// already started. This is L2 rather than L1 because a profile or a future
// default in F-07 may supply the adapter; `model` stays optional because some
// adapters choose a default model themselves.
func (l *loader) checkAgentAdapters() {
	for i, a := range l.wf.Agents {
		if a.Adapter == "" {
			l.ferr("L2.agent.no-adapter", fmt.Sprintf("agents[%d]", i),
				"agent %q declares no adapter; an agent is a (model, harness) pair and the adapter is how the harness is reached", a.ID)
		}
	}
}

// checkNeedsAndDAG validates that every needs entry names a declared node,
// that no node needs itself, and that the graph is acyclic.
func (l *loader) checkNeedsAndDAG() {
	known := map[string]bool{}
	for _, n := range l.wf.Graph {
		known[n.ID] = true
	}
	edges := map[string][]string{}
	for i, n := range l.wf.Graph {
		field := fmt.Sprintf("graph[%d]", i)
		seenNeeds := map[string]bool{}
		for j, need := range n.Needs {
			needField := fmt.Sprintf("%s.needs[%d]", field, j)
			if need == n.ID {
				l.ferr("L2.needs.self", needField, "node %q cannot need itself", n.ID)
				continue
			}
			if !known[need] {
				l.ferr("L2.needs.unknown", needField,
					"node %q needs unknown node %q", n.ID, need)
				continue
			}
			if seenNeeds[need] {
				l.ferr("L2.needs.duplicate", needField,
					"node %q lists %q in needs more than once", n.ID, need)
				continue
			}
			seenNeeds[need] = true
			edges[n.ID] = append(edges[n.ID], need)
		}
	}
	if cycle := findCycle(l.wf.Graph, edges); cycle != nil {
		l.ferr("L2.graph.cycle", fmt.Sprintf("graph[%d]", cycle.originIndex),
			"the graph contains a cycle: %s", strings.Join(cycle.path, " -> "))
	}
}

type cycleResult struct {
	path        []string // node ids, first repeated at the end
	originIndex int      // index into wf.Graph of the first cycle node found
}

// findCycle returns one cycle in the needs edges, or nil if the graph is a
// DAG. `edges` maps a node id to the ids it depends on (its `needs`), so a
// cycle in this dependency map is a cycle in the graph. The returned path is
// deterministic: the search visits nodes in file order and edges in
// declaration order.
func findCycle(nodes []Node, edges map[string][]string) *cycleResult {
	const (
		unvisited = 0
		open      = 1
		closed    = 2
	)
	state := map[string]int{}
	var stack []string
	var visit func(id string) []string
	visit = func(id string) []string {
		switch state[id] {
		case open:
			// Found a back edge; slice the stack from the first occurrence.
			for i, s := range stack {
				if s == id {
					return append(append([]string{}, stack[i:]...), id)
				}
			}
			return []string{id, id}
		case closed:
			return nil
		}
		state[id] = open
		stack = append(stack, id)
		for _, next := range edges[id] {
			if c := visit(next); c != nil {
				return c
			}
		}
		stack = stack[:len(stack)-1]
		state[id] = closed
		return nil
	}
	for i, n := range nodes {
		if n.ID == "" {
			continue
		}
		if c := visit(n.ID); c != nil {
			return &cycleResult{path: c, originIndex: i}
		}
	}
	return nil
}

// checkReferences validates every `in` reference and the two direction
// inconsistencies between references and needs edges:
//
//   - referenced but not connected: data flows from a node without a declared
//     edge. The scheduler could reorder the producer away. Error.
//   - connected but not referenced: a declared edge carries no data. Legal for
//     ordering-only dependencies, but usually a leftover. Warning.
func (l *loader) checkReferences() {
	nodeByID := map[string]*Node{}
	for i := range l.wf.Graph {
		nodeByID[l.wf.Graph[i].ID] = &l.wf.Graph[i]
	}
	known := map[string]bool{}
	for _, n := range l.wf.Graph {
		known[n.ID] = true
	}
	inputs := map[string]bool{}
	for _, in := range l.wf.Inputs {
		inputs[in.ID] = true
	}
	envAllowed := map[string]bool{}
	for _, v := range l.wf.Policies.Env.Allow {
		envAllowed[v] = true
	}

	for i, n := range l.wf.Graph {
		field := fmt.Sprintf("graph[%d]", i)
		knownNeeds := map[string]bool{}
		for _, need := range n.Needs {
			if known[need] && need != n.ID {
				knownNeeds[need] = true
			}
		}
		usedNeeds := map[string]bool{}
		for _, kv := range sortedMap(n.In) {
			arg, raw := kv[0], kv[1]
			refField := fmt.Sprintf("%s.in.%s", field, arg)
			ref, err := ParseRef(raw)
			if err != nil {
				l.ferr("L2.ref.syntax", refField, "invalid reference %q: %v", raw, err)
				continue
			}
			switch ref.Kind {
			case RefInput:
				if !inputs[ref.Input] {
					l.ferr("L2.ref.input-unknown", refField,
						"node %q references undeclared input %q (declare it under inputs)", n.ID, ref.Input)
				}
			case RefEnv:
				if !envAllowed[ref.Env] {
					l.ferr("L2.env.not-allowed", refField,
						"node %q references $env.%s, which is not in policies.env.allow", n.ID, ref.Env)
				}
			case RefNode:
				producer, ok := nodeByID[ref.Node]
				if !ok {
					l.ferr("L2.ref.node-unknown", refField,
						"node %q references unknown node %q", n.ID, ref.Node)
					continue
				}
				if ref.Node == n.ID {
					l.ferr("L2.ref.self", refField, "node %q cannot reference its own output", n.ID)
					continue
				}
				if _, ok := producer.Out[ref.Out]; !ok {
					l.ferr("L2.ref.out-unknown", refField,
						"node %q references %q, which node %q does not declare under out", n.ID, ref.Out, ref.Node)
					continue
				}
				if !contains(n.Needs, ref.Node) {
					l.ferr("L2.ref.not-connected", refField,
						"node %q reads $nodes.%s.out.%s but does not list %q in needs; add the edge so the scheduler can order them",
						n.ID, ref.Node, ref.Out, ref.Node)
					continue
				}
				usedNeeds[ref.Node] = true
			}
		}
		for j, need := range n.Needs {
			if usedNeeds[need] || !knownNeeds[need] {
				continue
			}
			l.fwarn("L2.ref.connected-not-referenced", fmt.Sprintf("%s.needs[%d]", field, j),
				"node %q needs %q but does not read any of its outputs (ordering-only edge)", n.ID, need)
		}
	}
}

// checkOutputs enforces the artifact contract: every node declares at least
// one required output, and every declared path stays inside the run directory.
func (l *loader) checkOutputs() {
	for i, n := range l.wf.Graph {
		field := fmt.Sprintf("graph[%d]", i)
		hasRequired := false
		for _, name := range sortedOuts(n.Out) {
			out := n.Out[name]
			if out.Required {
				hasRequired = true
			}
			outField := fmt.Sprintf("%s.out.%s", field, name)
			// A required artifact must say where it lands (F-01 §4.3): with
			// no path the completion condition is unsatisfiable or
			// satisfied by whatever the adapter reports. Optional artifacts
			// stay free to omit it.
			if out.Required && out.Path == "" {
				l.ferr("L2.out.path-required", outField,
					"artifact %q is required but declares no path; a required artifact must say where it lands", name)
			}
			// A declared schema or validator without a path has no object
			// to check, so the declaration silently does nothing.
			if out.Path == "" {
				for _, pf := range []struct{ label, value string }{{"schema", out.Schema}, {"validator", out.Validator}} {
					if pf.value != "" {
						l.fwarn("L2.out.path-missing", fmt.Sprintf("%s.%s", outField, pf.label),
							"artifact %q declares a %s but no path; without a path there is no object for the %s to check", name, pf.label, pf.label)
					}
				}
			}
			for _, pf := range []struct {
				label string
				path  string
			}{
				{"path", out.Path},
				{"schema", out.Schema},
				{"validator", out.Validator},
			} {
				if pf.path == "" {
					continue
				}
				subField := fmt.Sprintf("%s.%s", outField, pf.label)
				switch pathProblem(pf.path) {
				case "":
				case "absolute":
					l.ferr("L2.path.absolute", subField,
						"%s path %q is absolute; paths must be relative to the run directory", pf.label, pf.path)
				case "escape":
					l.ferr("L2.path.escape", subField,
						"%s path %q contains '..'; paths must stay inside the run directory", pf.label, pf.path)
				case "separator":
					l.ferr("L2.path.separator", subField,
						"%s path %q uses backslashes; spec paths always use '/'", pf.label, pf.path)
				case "empty-segment":
					l.ferr("L2.path.empty-segment", subField,
						"%s path %q has an empty path segment", pf.label, pf.path)
				}
			}
		}
		if !hasRequired {
			if len(n.Out) == 0 {
				l.ferr("L2.out.empty", field,
					"node %q declares no outputs; without a required artifact the node cannot be judged complete", n.ID)
			} else {
				l.ferr("L2.out.no-required", field,
					"node %q has no output with required: true; mark the artifact that makes the node complete", n.ID)
			}
		}
	}
}

// checkArtifactPaths enforces the F-01 §4.3 rule that every artifact path is
// unique across the whole graph. Artifacts live in one run directory, so two
// producers for one path would silently overwrite each other and the digest
// recorded for the first producer would stop describing the file on disk.
// Paths are normalized with path.Clean (collapsing `a/./b` spellings) and
// compared case-insensitively, so one spec validates identically on every
// platform; the reported path stays as written.
func (l *loader) checkArtifactPaths() {
	owner := map[string]string{} // normalized path -> "graph[i].out.<name>.path"
	for i, n := range l.wf.Graph {
		for _, name := range sortedOuts(n.Out) {
			p := n.Out[name].Path
			if p == "" {
				continue
			}
			key := strings.ToLower(path.Clean(p))
			where := fmt.Sprintf("graph[%d].out.%s.path", i, name)
			if prev, dup := owner[key]; dup {
				l.ferr("L2.out.duplicate-path", where,
					"artifact path %q is already produced by %s; every artifact needs its own path", p, prev)
				continue
			}
			owner[key] = where
		}
	}
}

// pathProblem classifies an illegal artifact path, or returns "".
// The check is lexical and platform-independent: spec paths always use '/'.
func pathProblem(p string) string {
	if strings.HasPrefix(p, "/") {
		return "absolute"
	}
	if strings.Contains(p, "\\") {
		return "separator"
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "escape"
		}
		if seg == "" {
			return "empty-segment"
		}
	}
	return ""
}

func (l *loader) checkBudget() {
	b := l.wf.Budget
	if b.Nodes < 0 {
		l.ferr("L2.budget.negative", "budget.nodes", "budget.nodes must not be negative")
	}
	if b.Tokens < 0 {
		l.ferr("L2.budget.negative", "budget.tokens", "budget.tokens must not be negative")
	}
	if b.ToolCalls < 0 {
		l.ferr("L2.budget.negative", "budget.tool_calls", "budget.tool_calls must not be negative")
	}
	if b.Wall < 0 {
		l.ferr("L2.budget.negative", "budget.wall", "budget.wall must not be negative")
	}
	if b.Nodes > 0 && len(l.wf.Graph) > b.Nodes {
		l.ferr("L2.budget.nodes-exceeded", "budget.nodes",
			"the graph has %d nodes but the budget allows %d", len(l.wf.Graph), b.Nodes)
	}
}

// checkRanges catches values that parsed correctly but make no sense.
func (l *loader) checkRanges() {
	for i, n := range l.wf.Graph {
		field := fmt.Sprintf("graph[%d]", i)
		if _, ok := l.pos[FieldPath(field, "timeout")]; ok && n.Timeout <= 0 {
			l.ferr("L2.field.range", FieldPath(field, "timeout"),
				"timeout must be positive, got %s", n.Timeout)
		}
		if _, ok := l.pos[FieldPath(field, "retry")]; ok {
			if n.Retry.Max < 0 {
				l.ferr("L2.field.range", FieldPath(field, "retry.max"),
					"retry.max must not be negative, got %d", n.Retry.Max)
			}
			if n.Retry.Backoff < 0 {
				l.ferr("L2.field.range", FieldPath(field, "retry.backoff"),
					"retry.backoff must not be negative, got %s", n.Retry.Backoff)
			}
		}
	}
	for i, a := range l.wf.Agents {
		if _, ok := l.pos[fmt.Sprintf("agents[%d].concurrency", i)]; ok && a.Concurrency < 1 {
			l.ferr("L2.field.range", fmt.Sprintf("agents[%d].concurrency", i),
				"agent %q: concurrency must be at least 1, got %d", a.ID, a.Concurrency)
		}
	}
}

func (l *loader) checkEnvAllowlist() {
	for i, name := range l.wf.Policies.Env.Allow {
		if !ValidEnvName(name) {
			l.ferr("L2.env.name-invalid", fmt.Sprintf("policies.env.allow[%d]", i),
				"invalid environment variable name %q: must match %s", name, EnvNamePattern)
		}
	}
}

// sortedMap iterates a string map in key order so diagnostics are stable.
func sortedMap(m map[string]string) [][2]string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([][2]string, 0, len(m))
	for _, k := range keys {
		pairs = append(pairs, [2]string{k, m[k]})
	}
	return pairs
}

// sortedOuts iterates an output map in name order so diagnostics are stable.
func sortedOuts(m map[string]Output) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
