package spec

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// diamond builds a graph:
//
//	a -> b -> d
//	 \-> c --/
//
// depth 2, width 2 at the middle level, critical path a -> b -> d.
func diamond() *Workflow {
	node := func(id string, needs ...string) Node {
		return Node{ID: id, Needs: needs, In: map[string]string{}, Out: map[string]Output{}}
	}
	return &Workflow{
		Metadata: Metadata{Name: "diamond"},
		Graph: []Node{
			node("a"),
			node("b", "a"),
			node("c", "a"),
			node("d", "b", "c"),
		},
	}
}

func TestAnalyzeDiamond(t *testing.T) {
	a := Analyze(diamond())
	if a.NodeCount != 4 || a.EdgeCount != 4 {
		t.Errorf("counts = %d nodes, %d edges", a.NodeCount, a.EdgeCount)
	}
	if !reflect.DeepEqual(a.Roots, []string{"a"}) {
		t.Errorf("roots = %v", a.Roots)
	}
	if !reflect.DeepEqual(a.Leaves, []string{"d"}) {
		t.Errorf("leaves = %v", a.Leaves)
	}
	if a.Depth != 2 {
		t.Errorf("depth = %d, want 2", a.Depth)
	}
	if a.Width != 2 {
		t.Errorf("width = %d, want 2", a.Width)
	}
	if !reflect.DeepEqual(a.CriticalPath, []string{"a", "b", "d"}) {
		t.Errorf("critical path = %v", a.CriticalPath)
	}
}

// TestAnalyzeTieBreak: when two chains have equal length, the path through the
// lexicographically smaller node wins, and the choice is stable.
func TestAnalyzeTieBreak(t *testing.T) {
	node := func(id string, needs ...string) Node {
		return Node{ID: id, Needs: needs, In: map[string]string{}, Out: map[string]Output{}}
	}
	wf := &Workflow{Graph: []Node{
		node("root"),
		node("zeta", "root"),
		node("alpha", "root"),
		node("sink", "zeta", "alpha"),
	}}
	for i := 0; i < 2; i++ {
		a := Analyze(wf)
		if !reflect.DeepEqual(a.CriticalPath, []string{"root", "alpha", "sink"}) {
			t.Fatalf("run %d: critical path = %v", i, a.CriticalPath)
		}
	}
}

// TestAnalyzeSingleNode: a single node is its own critical path.
func TestAnalyzeSingleNode(t *testing.T) {
	wf := &Workflow{Graph: []Node{{
		ID: "only", In: map[string]string{}, Out: map[string]Output{},
	}}}
	a := Analyze(wf)
	if !reflect.DeepEqual(a.CriticalPath, []string{"only"}) {
		t.Errorf("critical path = %v", a.CriticalPath)
	}
	if a.Depth != 0 || a.Width != 1 {
		t.Errorf("depth = %d, width = %d", a.Depth, a.Width)
	}
}

func TestAnalyzeBudgetReport(t *testing.T) {
	wf := diamond()
	wf.Budget = Budget{Nodes: 2, Tokens: 100, Wall: time.Hour, ToolCalls: 10}
	a := Analyze(wf)
	if !a.Budget.NodesDeclared || a.Budget.NodesLimit != 2 || a.Budget.NodesUsed != 4 {
		t.Errorf("budget report = %+v", a.Budget)
	}
	if !a.Budget.TokensDeclared || !a.Budget.WallDeclared || !a.Budget.ToolCallsDeclared {
		t.Errorf("budget report = %+v", a.Budget)
	}
}

// TestAnalyzeWallLimitMS pins BUG-05: the declared wall limit is readable from
// the machine output, in milliseconds (a time.Duration would marshal as
// nanoseconds, which reads as a meaningless large number).
func TestAnalyzeWallLimitMS(t *testing.T) {
	wf := diamond()
	wf.Budget = Budget{Wall: time.Hour}
	a := Analyze(wf)
	if !a.Budget.WallDeclared || a.Budget.WallLimitMS != 3600000 {
		t.Errorf("wall report = declared:%v limit:%dms, want declared:true limit:3600000ms",
			a.Budget.WallDeclared, a.Budget.WallLimitMS)
	}

	// An undeclared limit reports zero with wall_declared false.
	a = Analyze(diamond())
	if a.Budget.WallDeclared || a.Budget.WallLimitMS != 0 {
		t.Errorf("undeclared wall = declared:%v limit:%dms, want declared:false limit:0",
			a.Budget.WallDeclared, a.Budget.WallLimitMS)
	}

	// The key set is the stable CI contract: budget.wall_limit_ms must appear
	// in the marshaled JSON.
	data, err := json.Marshal(Analyze(wf))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(`"wall_limit_ms":3600000`)) {
		t.Errorf("wall_limit_ms missing from the JSON contract: %s", data)
	}
}
