package planning

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/stevedsun/quadriga/core/spec/analysis"
	"github.com/stevedsun/quadriga/core/spec/intake"
)

// Skeleton is stage ① (F-04 4.1): a pure function of the intake and its
// analysis report. No file reads, no clock, no randomness — the same input
// yields byte-identical output. The mapping rules, each traceable to a
// source step:
//
//	boundary (R1-R7)   → node cut; a segment of steps becomes one node
//	actor human /      → human gate: excluded from the graph; its consumed
//	human_check: true     outputs enter as required workflow inputs
//	step out            → node out artifact; verify kind schema becomes the
//	                      schema ref, kind test the validator ref
//	artifact flow       → needs edge plus a $nodes reference
//	global input        → workflow input, referenced as $inputs.<id>
//	permissions         → policies: default is the intersection, max the union
//	context_cost,       → budget floor: twice the declared context (prompt
//	duration, tools        plus re-reading), the durations, the tool count
//
// The skeleton chooses no harness: every agent carries the neutral
// placeholder adapter until stage ② or an override names one.
func Skeleton(doc *intake.Document, rep *analysis.Report) (*Plan, error) {
	if doc == nil || doc.Intake == nil {
		return nil, errf("no intake document")
	}
	if rep == nil {
		return nil, errf("no analysis report; run the analyzer first")
	}
	in := doc.Intake

	name := sanitizeID(in.Metadata.Name, "workflow")
	p := &Plan{
		Name:          name,
		IntakeDigest:  doc.Digest,
		WeightVersion: rep.WeightVersion,
		Verdict:       rep.Verdict,
		Inputs:        []Input{},
		HumanGates:    []HumanGate{},
		Nodes:         []Node{},
		Events:        []Event{},
		Warnings:      []Warning{},
		Audit:         []Event{},
		Renames:       []Rename{},
		Boundaries:    rep.Boundaries,
		stepHuman:     map[string]bool{},
		steps:         in.Steps,
	}
	p.rename("workflow", in.Metadata.Name, name)

	// Boundaries by the step after which they fall.
	cutAfter := map[string]bool{}
	for _, b := range rep.Boundaries {
		cutAfter[b.After] = true
	}

	// Machine vs human steps, and the step order index.
	machine := make([]bool, len(in.Steps))
	p.stepOrder = make([]string, len(in.Steps))
	for i, s := range in.Steps {
		p.stepOrder[i] = s.ID
		human := s.Actor == intake.ActorHuman || s.HumanChecked()
		machine[i] = !human
		p.stepHuman[s.ID] = human
	}

	// Segments: runs of machine steps with no boundary and no human gate
	// between them. A boundary after step i cuts i from i+1 only when both
	// are machine steps; a human step cuts unconditionally.
	var segs [][]int
	var cur []int
	for i := range in.Steps {
		if !machine[i] {
			if len(cur) > 0 {
				segs = append(segs, cur)
				cur = nil
			}
			continue
		}
		if len(cur) > 0 && i == cur[len(cur)-1]+1 && cutAfter[in.Steps[cur[len(cur)-1]].ID] {
			segs = append(segs, cur)
			cur = nil
		}
		cur = append(cur, i)
	}
	if len(cur) > 0 {
		segs = append(segs, cur)
	}
	if len(segs) == 0 {
		return nil, errf("nothing to plan: every step is human-executed; automate at least one step first (the F-03 verdict says %q)", rep.Verdict)
	}

	// Node ids from each segment's first step. The id grammar is shared
	// with the intake, so a valid intake never renames; the guard stays for
	// direct API use.
	usedIDs := map[string]bool{}
	stepNode := map[string]string{} // machine step id -> node id
	for _, seg := range segs {
		id := sanitizeID(in.Steps[seg[0]].ID, "node")
		for usedIDs[id] {
			id = id + "-x"
		}
		usedIDs[id] = true
		p.rename("node", in.Steps[seg[0]].ID, id)
		n := Node{ID: id}
		for _, i := range seg {
			n.Steps = append(n.Steps, in.Steps[i].ID)
			stepNode[in.Steps[i].ID] = id
		}
		p.Nodes = append(p.Nodes, n)
	}

	// Outputs, in document order per node. An intake artifact name may use
	// underscores; the spec grammar does not, so names are adapted and every
	// adaptation is recorded.
	for ni := range p.Nodes {
		n := &p.Nodes[ni]
		for _, si := range segs[ni] {
			s := in.Steps[si]
			for _, decl := range s.Out {
				o := outputOf(s, decl)
				p.rename("output", decl.Name, o.Name)
				n.Outputs = append(n.Outputs, o)
			}
		}
		if len(n.Outputs) == 0 {
			return nil, errf("node %q has no outputs; step %q declares none — fill the intake to the plannable level first", n.ID, n.Steps[0])
		}
		// A node needs one required artifact to be judgeable (F-01). The
		// intake default is required: an author who marks everything
		// optional still needs a completion condition, so the first
		// declared artifact is promoted and the promotion is a note.
		hasRequired := false
		for _, o := range n.Outputs {
			if o.Required {
				hasRequired = true
				break
			}
		}
		if !hasRequired {
			n.Outputs[0].Required = true
			n.note(fmt.Sprintf("no artifact of %s was required; promoted %q so the node has a completion condition", n.Steps[0], n.Outputs[0].Name))
		}
	}
	p.dedupeOutputPaths()

	// Inputs: every declared global input, and every human-gate artifact a
	// machine step consumes. The returned map carries the artifact name as
	// written to the workflow input id it became.
	inputID := p.addInputs(in, stepNode)

	// Edges from artifact flow: a consumer's in reference to another node's
	// output is both the needs entry and the handoff.
	for _, e := range intake.Edges(in) {
		consumer, ok := stepNode[e.To]
		if !ok {
			continue // a human step consumes it; no edge to build
		}
		cn := p.Node(consumer)
		if e.From == "" || p.stepHuman[e.From] {
			// A global input or a human-gate artifact: the reference is
			// $inputs.<id>, and the human-gate case is a required input —
			// the run waits for the person.
			id := inputID[e.Artifact]
			if id == "" {
				continue // unresolvable names never reach here; the guard stays
			}
			arg := dedupeArg(cn, sanitizeID(e.Artifact, "input"))
			p.rename("input", e.Artifact, arg)
			cn.In = append(cn.In, InRef{Arg: arg, Ref: "$inputs." + id, Kind: "input"})
			continue
		}
		producer, ok := stepNode[e.From]
		if !ok {
			continue
		}
		if producer == consumer {
			continue // intra-node handoff; no edge
		}
		outName := p.producerOutputName(e.From, e.Artifact)
		arg := dedupeArg(cn, sanitizeID(e.Artifact, "input"))
		p.rename("input", e.Artifact, arg)
		cn.In = append(cn.In, InRef{
			Arg:      arg,
			Ref:      fmt.Sprintf("$nodes.%s.out.%s", producer, outName),
			Kind:     "node",
			FromStep: e.From,
			Artifact: e.Artifact,
		})
	}
	for i := range p.Nodes {
		p.Nodes[i].recomputeNeeds()
	}

	p.addPermissions(in, machine)
	p.warnIneffectivePermissions(in, machine)
	p.addBudget(in, machine)

	return p, nil
}

// outputOf maps one intake out declaration to a planned output. The caller
// records any rename against the plan.
func outputOf(s intake.Step, decl intake.ArtifactDecl) Output {
	name := sanitizeID(decl.Name, "artifact")
	required := true
	if decl.Required != nil {
		required = *decl.Required
	}
	ext := decl.Format
	if ext == "" {
		ext = decl.Type
	}
	if ext == "" {
		ext = "bin" // L3 guarantees a type; the guard covers direct API use
	}
	o := Output{
		Name:     name,
		Path:     "artifacts/" + name + "." + ext,
		Required: required,
		FromStep: s.ID,
	}
	o.Schema = decl.Schema
	if o.Schema == "" && s.Verify != nil && s.Verify.Kind == intake.VerifySchema {
		o.Schema = s.Verify.Ref
	}
	if s.Verify != nil && s.Verify.Kind == intake.VerifyTest {
		o.Validator = s.Verify.Ref
	}
	return o
}

// dedupeOutputPaths moves every artifact name that two nodes produce into a
// per-node directory, because the spec rejects duplicate artifact paths
// (L2.out.duplicate-path). The normal shape, artifacts/<name>.<ext>, stays
// untouched when the name has exactly one producer.
func (p *Plan) dedupeOutputPaths() {
	producers := map[string]int{}
	for i := range p.Nodes {
		for _, o := range p.Nodes[i].Outputs {
			producers[o.Name]++
		}
	}
	for i := range p.Nodes {
		for j := range p.Nodes[i].Outputs {
			o := &p.Nodes[i].Outputs[j]
			if producers[o.Name] > 1 {
				o.Path = "artifacts/" + p.Nodes[i].ID + "/" + o.Name + ext(o.Path)
				p.Nodes[i].note(fmt.Sprintf("artifact %q is produced by more than one node; stored under %s", o.Name, p.Nodes[i].ID))
			}
		}
	}
}

// ext returns the extension part of an artifacts/<name>.<ext> path.
func ext(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '.' {
			return path[i:]
		}
	}
	return ".bin"
}

// producerOutputName finds the planned name of the artifact a step produced,
// accounting for renames.
func (p *Plan) producerOutputName(stepID, artifact string) string {
	want := sanitizeID(artifact, "artifact")
	for _, n := range p.Nodes {
		if !contains(n.Steps, stepID) {
			continue
		}
		for _, o := range n.Outputs {
			if o.Name == want {
				return want
			}
		}
	}
	return want
}

// addInputs declares the workflow inputs: global inputs as written, and
// human-gate artifacts that a machine step consumes as required inputs — the
// run cannot pass the human checkpoint for the user (R6). It returns the
// artifact-name → input-id map the edge builder reads.
func (p *Plan) addInputs(in *intake.Intake, stepNode map[string]string) map[string]string {
	inputID := map[string]string{}
	used := map[string]bool{}
	// Global inputs, in declaration order.
	for _, g := range in.Inputs {
		id := sanitizeID(g.Name, "input")
		for used[id] {
			id = id + "-x"
		}
		used[id] = true
		inputID[g.Name] = id
		p.rename("input", g.Name, id)
		optional := g.Required != nil && !*g.Required
		p.Inputs = append(p.Inputs, Input{
			ID:       id,
			Desc:     fmt.Sprintf("declared process input %q", g.Name),
			Optional: optional,
			Source:   "global:" + g.Name,
		})
	}

	// Human gates, in step order, with their consumed artifacts.
	consumedAt := map[string][]string{} // human step id -> consuming node ids
	for _, e := range intake.Edges(in) {
		if e.From == "" || !p.stepHuman[e.From] {
			continue
		}
		if cn, ok := stepNode[e.To]; ok {
			consumedAt[e.From] = appendUniqueStr(consumedAt[e.From], cn)
		}
	}
	for _, s := range in.Steps {
		if !p.stepHuman[s.ID] {
			continue
		}
		gate := HumanGate{Step: s.ID, Title: s.Title, ConsumedBy: consumedAt[s.ID]}
		for _, o := range s.Out {
			gate.Produces = append(gate.Produces, o.Name)
		}
		p.HumanGates = append(p.HumanGates, gate)
	}
	// Consumed human-gate artifacts become required workflow inputs — one
	// input per artifact, however many consumers read it. The loop walks
	// edges, so a second consumer of the same artifact must not allocate
	// a second input (BUG-22): the first consumer's declaration stands.
	for _, e := range intake.Edges(in) {
		if e.From == "" || !p.stepHuman[e.From] {
			continue
		}
		if _, ok := stepNode[e.To]; !ok {
			continue
		}
		if _, ok := inputID[e.Artifact]; ok {
			continue // already declared by the first consumer
		}
		id := sanitizeID(e.Artifact, "input")
		for used[id] {
			id = id + "-x"
		}
		used[id] = true
		inputID[e.Artifact] = id
		p.rename("input", e.Artifact, id)
		p.Inputs = append(p.Inputs, Input{
			ID:     id,
			Desc:   fmt.Sprintf("produced at the human gate %q; the run waits for it", e.From),
			Source: "human-gate:" + e.From,
		})
	}
	return inputID
}

// addPermissions derives the policy envelope from the machine steps' own
// declarations: default is what every node needs (the intersection), max is
// what any node may get (the union). Both stay inside what the intake
// declared — the skeleton invents no permissions.
func (p *Plan) addPermissions(in *intake.Intake, machine []bool) {
	union := map[string]bool{}
	inter := map[string]bool{}
	first := true
	for i, s := range in.Steps {
		if !machine[i] {
			continue
		}
		set := map[string]bool{}
		for _, perm := range s.Permissions {
			if perm == "" {
				continue
			}
			set[perm] = true
			union[perm] = true
		}
		if first {
			for k := range set {
				inter[k] = true
			}
			first = false
		} else {
			for k := range inter {
				if !set[k] {
					delete(inter, k)
				}
			}
		}
	}
	p.Permissions.Default = sortedKeys(inter)
	p.Permissions.Max = sortedKeys(union)
}

// warnIneffectivePermissions names every declared permission that cannot
// take effect in the generated spec. The envelope mirrors the intake
// exactly — that stays — but the skeleton's network policy denies all
// egress, so a net:* grant is fiction until the policy vocabulary lands
// (F-11). The plan says so instead of pretending the grant works. One
// warning per distinct permission, not per step.
func (p *Plan) warnIneffectivePermissions(in *intake.Intake, machine []bool) {
	seen := map[string]bool{}
	for i, s := range in.Steps {
		if !machine[i] {
			continue
		}
		for _, perm := range s.Permissions {
			if perm == "" || seen[perm] {
				continue
			}
			if domain := permDomain(perm); domain == "net" {
				seen[perm] = true
				p.warn("ineffective_permission",
					fmt.Sprintf("step %q declares %q, but the spec's network policy denies all egress; the permission cannot take effect until the policy vocabulary lands (F-11)", s.ID, perm))
			}
		}
	}
}

// permDomain is the part before the colon (fs in fs:read); a permission
// without a colon is its own domain.
func permDomain(perm string) string {
	if i := strings.IndexByte(perm, ':'); i >= 0 {
		return perm[:i]
	}
	return perm
}

// addBudget sets the skeleton floor (the estimate) and the initial draft at
// exactly the floor. The floor is documented so a user can challenge one
// number at a time:
//
//	nodes      one per planned node, no slack: the graph is what it is
//	tokens     max(one window, twice the declared context): the run reads
//	           the process context and writes it back at least once
//	wall       the sum of the machine steps' durations, when declared
//	tool_calls the total tool references, when declared
func (p *Plan) addBudget(in *intake.Intake, machine []bool) {
	var context float64
	var wall time.Duration
	var calls int
	for i, s := range in.Steps {
		if !machine[i] {
			continue
		}
		context += analysis.ParseCost(s.ContextCost)
		if d, err := time.ParseDuration(s.Duration); err == nil {
			wall += d
		}
		calls += len(s.Tools)
	}
	tokens := int(math.Ceil(2*context/1000) * 1000)
	if tokens < analysis.WindowBudget {
		tokens = analysis.WindowBudget
	}
	p.BudgetEstimate = Budget{Nodes: len(p.Nodes), Tokens: tokens}
	if wall > 0 {
		p.BudgetEstimate.Wall = wall.String()
	}
	if calls > 0 {
		p.BudgetEstimate.ToolCalls = calls
	}
	p.Budget = p.BudgetEstimate // the draft starts at the floor
}

// sortedKeys renders a set as a sorted slice, never nil.
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sortStrings(out)
	return out
}

// sanitizeID adapts any name to the shared id grammar ([a-z][a-z0-9-]{0,63}).
// Underscores become dashes, upper case folds to lower, anything else becomes
// a dash run collapsed to one, and a leading digit gains a prefix. A valid
// intake id passes through unchanged.
func sanitizeID(s, fallbackKind string) string {
	var b []byte
	lastDash := false
	for _, c := range []byte(s) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b = append(b, c)
			lastDash = false
		case c >= 'A' && c <= 'Z':
			b = append(b, c+'a'-'A')
			lastDash = false
		case c == '-', c == '_':
			if !lastDash && len(b) > 0 {
				b = append(b, '-')
				lastDash = true
			}
		}
	}
	out := string(b)
	if out == "" {
		return fallbackKind
	}
	if out[0] >= '0' && out[0] <= '9' {
		out = "n-" + out
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

// contains reports whether the list holds v.
func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// appendUniqueStr appends v when absent, keeping order.
func appendUniqueStr(list []string, v string) []string {
	if contains(list, v) {
		return list
	}
	return append(list, v)
}

// dedupeArg makes an in-argument name unique inside a node: two producers'
// artifacts may adapt to the same id.
func dedupeArg(n *Node, want string) string {
	seen := map[string]bool{}
	for _, r := range n.In {
		seen[r.Arg] = true
	}
	arg := want
	for i := 2; seen[arg]; i++ {
		arg = fmt.Sprintf("%s-%d", want, i)
	}
	return arg
}
