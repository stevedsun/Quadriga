package spec

import "sort"

// Analysis is the static analysis behind `quad explain`. It describes graph
// shape, the critical path, and budget feasibility. Everything here is
// derived from the spec alone; nothing depends on the runtime environment.
type Analysis struct {
	NodeCount    int          `json:"node_count"`
	EdgeCount    int          `json:"edge_count"`
	Roots        []string     `json:"roots"`  // nodes with no needs
	Leaves       []string     `json:"leaves"` // nodes nothing depends on
	Depth        int          `json:"depth"`  // longest chain, counted in edges
	Width        int          `json:"width"`  // most nodes at one topological level
	CriticalPath []string     `json:"critical_path"`
	Budget       BudgetReport `json:"budget"`
	TotalOuts    int          `json:"total_outputs"`
}

// BudgetReport compares the declared budget with what the spec statically
// knows. Token and wall-clock consumption are runtime facts; admission (F-05)
// enforces those limits, so here we only report what is declared. Every
// declared dimension carries its value so a CI check can read the limit from
// the machine output without re-parsing the spec; wall is reported in
// milliseconds (a time.Duration would marshal as nanoseconds, which reads as
// a meaningless large number, and milliseconds are lossless for spec-sized
// values).
type BudgetReport struct {
	NodesDeclared     bool  `json:"nodes_declared"`
	NodesLimit        int   `json:"nodes_limit"`
	NodesUsed         int   `json:"nodes_used"`
	TokensDeclared    bool  `json:"tokens_declared"`
	TokensLimit       int   `json:"tokens_limit"`
	WallDeclared      bool  `json:"wall_declared"`
	WallLimitMS       int64 `json:"wall_limit_ms"`
	ToolCallsDeclared bool  `json:"tool_calls_declared"`
	ToolCallsLimit    int   `json:"tool_calls_limit"`
}

// Analyze computes the static analysis of a validated workflow.
func Analyze(wf *Workflow) Analysis {
	a := Analysis{NodeCount: len(wf.Graph)}
	a.Budget = BudgetReport{
		NodesLimit:     wf.Budget.Nodes,
		NodesUsed:      len(wf.Graph),
		TokensLimit:    wf.Budget.Tokens,
		ToolCallsLimit: wf.Budget.ToolCalls,
	}

	dependents := map[string][]string{}
	indegree := map[string]int{}
	known := map[string]bool{}
	for i := range wf.Graph {
		known[wf.Graph[i].ID] = true
	}
	for _, n := range wf.Graph {
		a.TotalOuts += len(n.Out)
		for _, need := range n.Needs {
			if !known[need] || need == n.ID {
				continue
			}
			a.EdgeCount++
			dependents[need] = append(dependents[need], n.ID)
			indegree[n.ID]++
		}
	}

	var roots, leaves []string
	for _, n := range wf.Graph {
		if indegree[n.ID] == 0 {
			roots = append(roots, n.ID)
		}
		if len(dependents[n.ID]) == 0 {
			leaves = append(leaves, n.ID)
		}
	}
	sort.Strings(roots)
	sort.Strings(leaves)
	a.Roots, a.Leaves = roots, leaves

	// Topological levels by longest incoming chain.
	level := map[string]int{}
	// Deterministic processing order keeps results stable when ties exist.
	order := topoOrder(wf)
	maxLevel := 0
	levelWidth := map[int]int{}
	for _, id := range order {
		l := 0
		for _, n := range wf.Graph {
			if n.ID != id {
				continue
			}
			for _, need := range n.Needs {
				if !known[need] || need == id {
					continue
				}
				if level[need]+1 > l {
					l = level[need] + 1
				}
			}
		}
		level[id] = l
		levelWidth[l]++
		if l > maxLevel {
			maxLevel = l
		}
	}
	a.Depth = maxLevel
	for _, count := range levelWidth {
		if count > a.Width {
			a.Width = count
		}
	}

	// Critical path: longest chain by hop count, ties broken by smallest id.
	chainLen := map[string]int{}
	pred := map[string]string{}
	for _, id := range order {
		best, bestLen := "", -1
		for _, n := range wf.Graph {
			if n.ID != id {
				continue
			}
			for _, need := range n.Needs {
				if !known[need] || need == id {
					continue
				}
				cand := chainLen[need]
				switch {
				case cand > bestLen:
					best, bestLen = need, cand
				case cand == bestLen && need < best:
					best = need
				}
			}
		}
		if bestLen >= 0 {
			chainLen[id] = bestLen + 1
			pred[id] = best
		} else {
			chainLen[id] = 0
		}
	}
	tail := ""
	for _, id := range sortedIDs(wf) {
		if tail == "" || chainLen[id] > chainLen[tail] {
			tail = id
		}
	}
	if tail != "" {
		path := []string{tail}
		for p, ok := pred[tail]; ok; p, ok = pred[tail] {
			path = append([]string{p}, path...)
			tail = p
		}
		a.CriticalPath = path
	}

	a.Budget.NodesDeclared = wf.Budget.Nodes > 0
	a.Budget.TokensDeclared = wf.Budget.Tokens > 0
	a.Budget.WallDeclared = wf.Budget.Wall > 0
	a.Budget.WallLimitMS = wf.Budget.Wall.Milliseconds()
	a.Budget.ToolCallsDeclared = wf.Budget.ToolCalls > 0
	return a
}

// topoOrder returns node ids in a deterministic topological order. The graph
// is already known to be acyclic (L2 ran before Analyze).
func topoOrder(wf *Workflow) []string {
	dependents := map[string][]string{}
	indegree := map[string]int{}
	known := map[string]bool{}
	for _, n := range wf.Graph {
		known[n.ID] = true
	}
	for _, n := range wf.Graph {
		for _, need := range n.Needs {
			if !known[need] || need == n.ID {
				continue
			}
			dependents[need] = append(dependents[need], n.ID)
			indegree[n.ID]++
		}
	}
	var ready []string
	for _, id := range sortedIDs(wf) {
		if indegree[id] == 0 {
			ready = append(ready, id)
		}
	}
	var order []string
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		order = append(order, id)
		next := dependents[id]
		sort.Strings(next)
		for _, d := range next {
			indegree[d]--
			if indegree[d] == 0 {
				ready = insertSorted(ready, d)
			}
		}
	}
	return order
}

func sortedIDs(wf *Workflow) []string {
	ids := make([]string, 0, len(wf.Graph))
	for _, n := range wf.Graph {
		ids = append(ids, n.ID)
	}
	sort.Strings(ids)
	return ids
}

func insertSorted(list []string, s string) []string {
	i := sort.SearchStrings(list, s)
	list = append(list, "")
	copy(list[i+1:], list[i:])
	list[i] = s
	return list
}
