package planning

import (
	"time"

	"github.com/stevedsun/quadriga/core/spec"
	"gopkg.in/yaml.v3"
)

// Render turns a plan into the workflow.yaml bytes. The render is a pure
// function of the plan, so the skeleton is byte-identical across runs (F-04
// acceptance criterion 1). Durations render as Go duration strings — the same
// form the loader parses — never as raw nanoseconds.
//
// The render structs mirror the F-01 schema one field for one field. The
// plan keeps its own richer shape (rationale anchors, suggestions, events);
// only contract fields cross this boundary.
func Render(p *Plan) ([]byte, error) {
	doc := workflowDoc{
		APIVersion: spec.APIVersion,
		Kind:       spec.KindWorkflow,
		Metadata: metadataDoc{
			Name:   p.Name,
			Labels: map[string]string{},
		},
	}

	for _, in := range p.Inputs {
		doc.Inputs = append(doc.Inputs, inputDoc{ID: in.ID, Desc: in.Desc, Optional: in.Optional})
	}
	for _, n := range p.Nodes {
		doc.Agents = append(doc.Agents, agentDoc{
			ID:          n.ID,
			Adapter:     backendOf(n),
			Model:       modelOf(n),
			Concurrency: 1,
		})
	}
	for _, n := range p.Nodes {
		nd := nodeDoc{ID: n.ID, Agent: n.ID, Needs: needsOf(n), In: inOf(n)}
		nd.Out = map[string]outputDoc{}
		for _, o := range n.Outputs {
			nd.Out[o.Name] = outputDoc{
				Path:      o.Path,
				Schema:    o.Schema,
				Validator: o.Validator,
				Required:  o.Required,
			}
		}
		nd.Retry = retryDoc{Max: retryMax(n, p), Backoff: "30s"}
		nd.Timeout = timeoutOf(n, p)
		doc.Graph = append(doc.Graph, nd)
	}

	doc.Budget = budgetDoc{Nodes: p.Budget.Nodes, Tokens: p.Budget.Tokens}
	if p.Budget.Wall != "" {
		d, err := time.ParseDuration(p.Budget.Wall)
		if err != nil {
			return nil, errf("budget wall %q is not a duration", p.Budget.Wall)
		}
		if d > 0 {
			doc.Budget.Wall = p.Budget.Wall
		}
	}
	if p.Budget.ToolCalls > 0 {
		doc.Budget.ToolCalls = p.Budget.ToolCalls
	}

	doc.Policies = policiesDoc{
		Permissions: permissionsDoc{Default: p.Permissions.Default, Max: p.Permissions.Max},
		Network:     networkDoc{Allow: []string{}, Deny: []string{"*"}},
		Env:         envDoc{Allow: []string{}},
	}

	return yaml.Marshal(doc)
}

// Check is the deterministic re-check (F-04 4.1 step ④): render the plan and
// run F-01 validation with warnings promoted, exactly like
// `quad validate --strict`. A plan whose spec does not pass is never written
// to disk.
func Check(p *Plan) []spec.Diagnostic {
	src, err := Render(p)
	if err != nil {
		return []spec.Diagnostic{{
			Level:   spec.LevelError,
			Code:    "plan.render",
			Message: err.Error(),
			Field:   "",
			File:    specCheckName,
			Line:    1,
			Col:     1,
		}}
	}
	_, diags := spec.Load(specCheckName, src)
	spec.PromoteWarnings(diags)
	return diags
}

// specCheckName anchors re-check diagnostics to the rendered file name.
const specCheckName = "workflow.yaml"

// backendOf returns the node's adapter: a suggestion or an override first,
// then the neutral placeholder the skeleton starts from.
func backendOf(n Node) string {
	if n.Backend != "" {
		return n.Backend
	}
	return "example"
}

// modelOf returns the node's model the same way.
func modelOf(n Node) string {
	if n.Model != "" {
		return n.Model
	}
	return "default"
}

// needsOf copies the derived needs list, empty list included: the field is
// always present in the rendered node.
func needsOf(n Node) []string {
	needs := append([]string{}, n.Needs...)
	if needs == nil {
		needs = []string{}
	}
	return needs
}

// inOf copies the in references into the render map.
func inOf(n Node) map[string]string {
	m := map[string]string{}
	for _, r := range n.In {
		m[r.Arg] = r.Ref
	}
	return m
}

// retryMax: an agent node (an llm step in the segment) may retry once; a
// deterministic node retries never — running the same command again with the
// same inputs is the runtime's job to decide, not the plan's.
func retryMax(n Node, p *Plan) int {
	for _, step := range n.Steps {
		if p.stepActorLLM(step) {
			return 1
		}
	}
	return 0
}

// timeoutOf: twice the segment's declared durations — generation is not
// faster than the human step it replaces — with the template default when no
// duration was declared.
func timeoutOf(n Node, p *Plan) string {
	var total time.Duration
	for _, step := range n.Steps {
		total += p.stepDuration(step)
	}
	if total <= 0 {
		return "20m"
	}
	return (2 * total).String()
}

// The render structs. Field order fixes the YAML order; yaml.v3 sorts map
// keys, so maps are deterministic too.
type workflowDoc struct {
	APIVersion string       `yaml:"apiVersion"`
	Kind       string       `yaml:"kind"`
	Metadata   metadataDoc   `yaml:"metadata"`
	Inputs     []inputDoc   `yaml:"inputs"`
	Agents     []agentDoc   `yaml:"agents"`
	Graph      []nodeDoc    `yaml:"graph"`
	Budget     budgetDoc    `yaml:"budget"`
	Policies   policiesDoc  `yaml:"policies"`
}

type metadataDoc struct {
	Name   string            `yaml:"name"`
	Labels map[string]string `yaml:"labels"`
}

type inputDoc struct {
	ID       string `yaml:"id"`
	Desc     string `yaml:"desc,omitempty"`
	Optional bool   `yaml:"optional,omitempty"`
}

type agentDoc struct {
	ID          string            `yaml:"id"`
	Adapter     string            `yaml:"adapter"`
	Model       string            `yaml:"model"`
	Concurrency int               `yaml:"concurrency"`
	Config      map[string]string `yaml:"config,omitempty"`
}

type nodeDoc struct {
	ID      string                `yaml:"id"`
	Agent   string                `yaml:"agent"`
	Needs   []string              `yaml:"needs"`
	In      map[string]string     `yaml:"in"`
	Out     map[string]outputDoc  `yaml:"out"`
	Retry   retryDoc              `yaml:"retry"`
	Timeout string                `yaml:"timeout"`
}

type outputDoc struct {
	Path      string `yaml:"path"`
	Schema    string `yaml:"schema,omitempty"`
	Validator string `yaml:"validator,omitempty"`
	Required  bool   `yaml:"required"`
}

type retryDoc struct {
	Max     int    `yaml:"max"`
	Backoff string `yaml:"backoff"`
}

type budgetDoc struct {
	Nodes     int    `yaml:"nodes"`
	Tokens    int    `yaml:"tokens"`
	Wall      string `yaml:"wall,omitempty"`
	ToolCalls int    `yaml:"tool_calls,omitempty"`
}

type policiesDoc struct {
	Permissions permissionsDoc `yaml:"permissions"`
	Network     networkDoc     `yaml:"network"`
	Env         envDoc         `yaml:"env"`
}

type permissionsDoc struct {
	Default []string `yaml:"default"`
	Max     []string `yaml:"max"`
}

type networkDoc struct {
	Allow []string `yaml:"allow"`
	Deny  []string `yaml:"deny"`
}

type envDoc struct {
	Allow []string `yaml:"allow"`
}
