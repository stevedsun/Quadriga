package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/stevedsun/quadriga/core/spec"
)

// cmdExplain implements `quad explain`: static analysis of a valid spec —
// graph shape, critical path, and budget feasibility.
func cmdExplain(g globals, args []string) int {
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "quad explain: unexpected argument %q\n", args[0])
		return exitUsage
	}
	wf, diags, code := loadSpec(g)
	if code != exitSuccess {
		if diags == nil {
			// The file itself was unreadable; loadSpec already said so.
			return code
		}
		return out(os.Stdout, g, diags, false)
	}
	a := spec.Analyze(wf)
	if g.json {
		if err := encodeJSON(os.Stdout, a); err != nil {
			fmt.Fprintf(os.Stderr, "quad: cannot write JSON output: %v\n", err)
			return exitUsage
		}
		return exitSuccess
	}
	writeExplain(os.Stdout, g, wf, a)
	return exitSuccess
}

func writeExplain(w *os.File, g globals, wf *spec.Workflow, a spec.Analysis) {
	fmt.Fprintf(w, "%s  workflow %q\n\n", g.file, wf.Metadata.Name)

	fmt.Fprintf(w, "graph shape\n")
	fmt.Fprintf(w, "  nodes:          %d\n", a.NodeCount)
	fmt.Fprintf(w, "  edges:          %d\n", a.EdgeCount)
	fmt.Fprintf(w, "  outputs:        %d\n", a.TotalOuts)
	fmt.Fprintf(w, "  depth:          %d (longest chain in edges)\n", a.Depth)
	fmt.Fprintf(w, "  width:          %d (most nodes at one level)\n", a.Width)
	fmt.Fprintf(w, "  roots:          %s\n", joinOrNone(a.Roots))
	fmt.Fprintf(w, "  leaves:         %s\n", joinOrNone(a.Leaves))
	fmt.Fprintf(w, "  critical path:  %s\n", strings.Join(a.CriticalPath, " -> "))

	fmt.Fprintf(w, "\nbudget feasibility\n")
	b := a.Budget
	if b.NodesDeclared {
		state := "ok"
		if b.NodesUsed > b.NodesLimit {
			state = "EXCEEDED"
		}
		fmt.Fprintf(w, "  nodes:      %d / %d  %s\n", b.NodesUsed, b.NodesLimit, state)
	} else {
		fmt.Fprintf(w, "  nodes:      %d / not declared (runtime default 32 applies, F-05)\n", b.NodesUsed)
	}
	if b.TokensDeclared {
		fmt.Fprintf(w, "  tokens:     limit %d, enforced at admission (F-05)\n", b.TokensLimit)
	} else {
		fmt.Fprintf(w, "  tokens:     not declared (runtime default 2000000 applies, F-05)\n")
	}
	if b.WallDeclared {
		fmt.Fprintf(w, "  wall:       limit %s, enforced at admission (F-05)\n", formatDuration(wf.Budget.Wall))
	} else {
		fmt.Fprintf(w, "  wall:       not declared (runtime default 60m applies, F-05)\n")
	}
	if b.ToolCallsDeclared {
		fmt.Fprintf(w, "  tool calls: limit %d, enforced at admission (F-05)\n", b.ToolCallsLimit)
	} else {
		fmt.Fprintf(w, "  tool calls: not declared (runtime default 2000 applies, F-05)\n")
	}
}

func joinOrNone(ids []string) string {
	if len(ids) == 0 {
		return "(none)"
	}
	return strings.Join(ids, ", ")
}

// formatDuration renders a duration in the largest units that divide evenly,
// keeping any non-zero remainder (60m -> 1h, 90s -> 1m30s, 1h30m15s ->
// 1h30m15s). No rendered value is shorter than the duration it represents: a
// truncated wall limit would read as a smaller budget than declared.
func formatDuration(d time.Duration) string {
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	switch {
	case h > 0 && m > 0 && s > 0:
		return fmt.Sprintf("%dh%dm%ds", h, m, s)
	case h > 0 && m > 0:
		return fmt.Sprintf("%dh%dm", h, m)
	case h > 0 && s > 0:
		return fmt.Sprintf("%dh0m%ds", h, s)
	case h > 0:
		return fmt.Sprintf("%dh", h)
	case m > 0 && s > 0:
		return fmt.Sprintf("%dm%ds", m, s)
	case m > 0:
		return fmt.Sprintf("%dm", m)
	default:
		return fmt.Sprintf("%ds", s)
	}
}
